package sso

import (
	"context"
	"crypto/rsa"
	"crypto/x509"
	"encoding/base64"
	"encoding/pem"
	"encoding/xml"
	"errors"
	"fmt"
	"strings"
	"time"

	"pkg.krewire.com/go/core/errors"
)

func ParseSAMLResponse(rawBase64 string, cfg SAMLConfig) (*SAMLUser, error) {
	return ParseSAMLResponseForRequest(rawBase64, cfg, "")
}

// ParseSAMLResponseForRequest decodes a Base64 SAMLResponse and returns its
// claims after enforcing:
//
//   - XML-DSig: every ds:Signature in the document (allowed only as a child
//     of the Response or of the Assertion, at most one each, at least one in
//     total) must be an enveloped signature over its parent, referenced as
//     "#<ID>", with exclusive C14N (with or without comments, honouring
//     InclusiveNamespaces PrefixList), RSA-SHA256/384/512 and a SHA-256/
//     384/512 digest (SHA-1 only with AllowSHA1), verified with the
//     configured IdP certificate. A signed Response covers its assertion.
//   - Shape: exactly one Assertion, a direct child of the Response; no
//     comments, CDATA, DTDs, processing instructions, duplicate IDs or
//     markup in attribute values (signature-wrapping hardening).
//   - Protocol: a Success status; Issuer == cfg.IdPEntityID; Destination
//     (when present) == cfg.ACSURL; an Audience equal to cfg.EntityID in
//     every AudienceRestriction; Conditions NotBefore/NotOnOrAfter; a bearer
//     SubjectConfirmation whose Recipient == cfg.ACSURL and whose
//     NotOnOrAfter has not passed; InResponseTo == requestID (or, with
//     requestID empty and AllowIdPInitiated set, no InResponseTo at all);
//     and a one-time assertion ID (ReplayStore, else ReplayCache).
func ParseSAMLResponseForRequest(rawBase64 string, cfg SAMLConfig, requestID string) (*SAMLUser, error) {
	if cfg.EntityID == "" || cfg.ACSURL == "" || cfg.IdPEntityID == "" {
		return nil, errs.UsageError("sso: SAMLConfig requires EntityID, ACSURL and IdPEntityID")
	}
	xmlBytes, err := base64.StdEncoding.DecodeString(strings.Join(strings.Fields(rawBase64), ""))
	if err != nil {
		return nil, errs.UsageError("sso: invalid base64 saml response")
	}

	idpCert, err := getIDPCertificate(cfg)
	if err != nil {
		return nil, err
	}
	rsaPubKey, ok := idpCert.PublicKey.(*rsa.PublicKey)
	if !ok {
		return nil, errs.FailureError("sso: IdP public key is not RSA")
	}

	// 1. Structure and XML signatures. Claims are read only afterwards.
	verified, err := verifySAMLDocument(xmlBytes, rsaPubKey, cfg.AllowSHA1)
	if err != nil {
		return nil, err
	}

	var resp samlResponseXML
	if err := xml.Unmarshal(xmlBytes, &resp); err != nil {
		return nil, errs.FailureError(fmt.Sprintf("sso: parse saml xml: %v", err))
	}
	assertion := resp.Assertion
	if assertion.ID == "" || assertion.ID != verified.assertionID {
		return nil, errs.FailureError("sso: saml assertion has no ID or is not the verified assertion")
	}

	// 2. Protocol-level checks: status, issuer, destination.
	if code := resp.Status.StatusCode.Value; code != "" && code != samlStatusSuccess {
		return nil, errs.FailureError(fmt.Sprintf("sso: saml response status %q", code))
	}
	if strings.TrimSpace(assertion.Issuer) != cfg.IdPEntityID {
		return nil, errs.FailureError(fmt.Sprintf("sso: assertion issuer %q does not match %q", strings.TrimSpace(assertion.Issuer), cfg.IdPEntityID))
	}
	if iss := strings.TrimSpace(resp.Issuer); iss != "" && iss != cfg.IdPEntityID {
		return nil, errs.FailureError(fmt.Sprintf("sso: response issuer %q does not match %q", iss, cfg.IdPEntityID))
	}
	if resp.Destination != "" && resp.Destination != cfg.ACSURL {
		return nil, errs.FailureError(fmt.Sprintf("sso: response destination %q does not match %q", resp.Destination, cfg.ACSURL))
	}
	if requestID != "" {
		if resp.InResponseTo != "" && resp.InResponseTo != requestID {
			return nil, errs.FailureError("sso: response InResponseTo does not match the request")
		}
	} else {
		if !cfg.AllowIdPInitiated {
			return nil, errs.FailureError("sso: unsolicited saml response (no request ID) rejected")
		}
		if resp.InResponseTo != "" {
			return nil, errs.FailureError("sso: response answers a request this SP did not track")
		}
	}

	// 3. Validate Assertion Timing Conditions
	clockSkew := cfg.ClockSkew
	if clockSkew <= 0 {
		clockSkew = 2 * time.Minute
	}
	now := time.Now().UTC()
	if cfg.Now != nil {
		now = cfg.Now().UTC()
	}

	conditions := assertion.Conditions
	if conditions.NotBefore != "" {
		nb, err := parseSAMLTime(conditions.NotBefore)
		if err != nil {
			return nil, errs.FailureError(fmt.Sprintf("sso: invalid NotBefore timestamp: %v", err))
		}
		if now.Add(clockSkew).Before(nb) {
			return nil, errs.FailureError(fmt.Sprintf("sso: saml assertion not yet valid (NotBefore: %s)", conditions.NotBefore))
		}
	}
	if conditions.NotOnOrAfter != "" {
		na, err := parseSAMLTime(conditions.NotOnOrAfter)
		if err != nil {
			return nil, errs.FailureError(fmt.Sprintf("sso: invalid NotOnOrAfter timestamp: %v", err))
		}
		if now.Add(-clockSkew).After(na) {
			return nil, errs.FailureError(fmt.Sprintf("sso: saml assertion expired (NotOnOrAfter: %s)", conditions.NotOnOrAfter))
		}
	}

	// 4. Validate AudienceRestriction: at least one, and each must list us.
	if len(conditions.AudienceRestrictions) == 0 {
		return nil, errs.FailureError("sso: saml assertion has no AudienceRestriction")
	}
	for _, restriction := range conditions.AudienceRestrictions {
		found := false
		for _, aud := range restriction.Audiences {
			if strings.TrimSpace(aud) == cfg.EntityID {
				found = true
			}
		}
		if !found {
			return nil, errs.FailureError(fmt.Sprintf("sso: audience mismatch: expected %q, got %q", cfg.EntityID, restriction.Audiences))
		}
	}

	// 5. Bearer subject confirmation bound to this ACS and request.
	var confirmedUntil time.Time
	for _, sc := range assertion.Subject.SubjectConfirmations {
		data := sc.Data
		if sc.Method != samlBearer || data.Recipient != cfg.ACSURL || data.NotOnOrAfter == "" {
			continue
		}
		if data.InResponseTo != requestID {
			continue
		}
		na, err := parseSAMLTime(data.NotOnOrAfter)
		if err != nil || now.Add(-clockSkew).After(na) {
			continue
		}
		if data.NotBefore != "" {
			nb, err := parseSAMLTime(data.NotBefore)
			if err != nil || now.Add(clockSkew).Before(nb) {
				continue
			}
		}
		confirmedUntil = na
		break
	}
	if confirmedUntil.IsZero() {
		return nil, errs.FailureError("sso: no valid bearer SubjectConfirmation for this ACS URL and request")
	}

	// 6. One-time use: remember the assertion ID until it expires.
	// Follow the strictest expiry between SubjectConfirmation and Conditions.
	expiry := confirmedUntil
	if conditions.NotOnOrAfter != "" {
		if na, err := parseSAMLTime(conditions.NotOnOrAfter); err == nil && !na.IsZero() && na.Before(expiry) {
			expiry = na
		}
	}

	spID := cfg.EntityID
	if spID == "" {
		spID = cfg.ACSURL
	}
	replayKey := cfg.IdPEntityID + "|" + spID + "|" + assertion.ID

	if cfg.RequireSharedReplayStore && cfg.ReplayStore == nil {
		return nil, errs.UsageError("sso: saml replay protection requires a shared ReplayStore when RequireSharedReplayStore is enabled (process-local cache refused)")
	}

	ttl := expiry.Add(clockSkew).Sub(now)
	if ttl < time.Second {
		ttl = time.Second
	}

	if cfg.ReplayStore != nil {
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		fresh, err := cfg.ReplayStore.ClaimOnce(ctx, "saml-replay:"+replayKey, ttl)
		cancel()
		if err != nil {
			return nil, errs.FailureError(fmt.Sprintf("sso: saml replay store unavailable: %v", err))
		}
		if !fresh {
			return nil, errs.FailureError("sso: saml assertion has already been used")
		}
	} else {
		cache := cfg.ReplayCache
		if cache == nil {
			cache = defaultSAMLReplayCache
		}
		fresh, err := cache.claim(replayKey, expiry.Add(clockSkew), now)
		if err != nil {
			return nil, errs.FailureError(fmt.Sprintf("sso: saml replay cache failure: %v", err))
		}
		if !fresh {
			return nil, errs.FailureError("sso: saml assertion has already been used")
		}
	}

	// 7. Extract Claims
	if strings.TrimSpace(assertion.Subject.NameID) == "" {
		return nil, errs.FailureError("sso: saml assertion has no subject NameID")
	}
	user := &SAMLUser{
		NameID:     strings.TrimSpace(assertion.Subject.NameID),
		Email:      strings.TrimSpace(assertion.Subject.NameID),
		Attributes: make(map[string][]string),
	}

	for _, attr := range assertion.AttributeStatement.Attributes {
		user.Attributes[attr.Name] = attr.Values
		nameLower := strings.ToLower(attr.Name)
		if len(attr.Values) > 0 {
			val := attr.Values[0]
			if strings.Contains(nameLower, "email") || strings.Contains(nameLower, "mail") {
				user.Email = val
			} else if strings.Contains(nameLower, "firstname") || strings.Contains(nameLower, "givenname") {
				user.FirstName = val
			} else if strings.Contains(nameLower, "lastname") || strings.Contains(nameLower, "surname") {
				user.LastName = val
			}
		}
	}

	return user, nil
}

// samlVerified describes a document whose signatures verified.
type samlVerified struct {
	assertionID     string
	responseSigned  bool
	assertionSigned bool
}

// verifySAMLDocument enforces the document shape that keeps the signature
// view and the claim view on the same elements, then verifies every
// signature. Comments, CDATA and DTDs are refused outright: they enable
// text-node truncation and entity tricks against SAML consumers, and real
// IdPs do not emit them.
func verifySAMLDocument(doc []byte, pub *rsa.PublicKey, allowSHA1 bool) (*samlVerified, error) {
	if strings.Contains(string(doc), "<!") {
		return nil, errs.FailureError("sso: saml response must not contain comments, CDATA or DTDs")
	}
	root, err := parseXMLTree(doc)
	if err != nil {
		return nil, errs.FailureError(fmt.Sprintf("sso: parse saml xml: %v", err))
	}
	if !root.is(nsSAMLP, "Response") {
		return nil, errs.FailureError("sso: document element is not a samlp:Response")
	}

	var (
		assertions, signatures []*xmlNode
		responses, signedInfos int
		ids                    = map[string]int{}
		shapeErr               error
	)
	root.walkElements(func(n *xmlNode) {
		switch n.local {
		case "Assertion", "EncryptedAssertion":
			assertions = append(assertions, n)
		case "Signature":
			signatures = append(signatures, n)
		case "SignedInfo":
			signedInfos++
		case "Response":
			responses++
		}
		for _, a := range n.attrs {
			if strings.ContainsAny(a.value, "<>") {
				shapeErr = errors.New("sso: saml attribute values must not contain markup")
			}
			if a.prefix == "" && (a.local == "ID" || a.local == "Id" || a.local == "id") {
				ids[a.value]++
			}
		}
		for _, c := range n.children {
			if c.kind == xmlProcInst || c.kind == xmlComment {
				shapeErr = errors.New("sso: saml response must not contain comments or processing instructions")
			}
		}
	})
	if shapeErr != nil {
		return nil, errs.FailureError(shapeErr.Error())
	}
	if responses != 1 {
		return nil, errs.FailureError("sso: saml response must contain exactly one Response element")
	}
	if len(assertions) != 1 {
		return nil, errs.FailureError(fmt.Sprintf("sso: saml response must contain exactly one Assertion element (found %d)", len(assertions)))
	}
	assertion := assertions[0]
	if !assertion.is(nsSAML, "Assertion") {
		return nil, errs.FailureError("sso: encrypted or foreign assertions are not supported")
	}
	if assertion.parent != root {
		return nil, errs.FailureError("sso: the assertion must be a direct child of the Response")
	}
	for id, n := range ids {
		if n > 1 {
			return nil, errs.FailureError(fmt.Sprintf("sso: duplicate ID %q in saml response", id))
		}
	}
	if len(signatures) == 0 {
		return nil, errs.FailureError("sso: saml response or assertion is unsigned")
	}
	if signedInfos != len(signatures) {
		return nil, errs.FailureError("sso: every SignedInfo must belong to its own Signature")
	}

	out := &samlVerified{}
	out.assertionID, _ = assertion.attr("ID")
	for _, sig := range signatures {
		if !sig.is(nsDSig, "Signature") {
			return nil, errs.FailureError("sso: Signature element outside the XML-DSig namespace")
		}
		switch sig.parent {
		case root:
			if out.responseSigned {
				return nil, errs.FailureError("sso: the Response carries more than one Signature")
			}
			out.responseSigned = true
		case assertion:
			if out.assertionSigned {
				return nil, errs.FailureError("sso: the Assertion carries more than one Signature")
			}
			out.assertionSigned = true
		default:
			return nil, errs.FailureError("sso: a Signature may only sign the Response or the Assertion")
		}
	}
	// Every signature present must verify; at least one covers the
	// assertion, since either it or its Response is signed.
	for _, sig := range signatures {
		if err := verifyEnvelopedSignature(sig, pub, allowSHA1); err != nil {
			return nil, errs.FailureError(fmt.Sprintf("sso: %s signature: %v", sig.parent.local, err))
		}
	}
	return out, nil
}

func getIDPCertificate(cfg SAMLConfig) (*x509.Certificate, error) {
	if cfg.IdPCertificate != "" {
		return parseX509Cert(cfg.IdPCertificate)
	}
	if cfg.IdPMetadata != "" {
		return extractCertFromMetadata(cfg.IdPMetadata)
	}
	return nil, errs.FailureError("sso: IdP certificate must be configured for signature verification")
}

func parseX509Cert(certStr string) (*x509.Certificate, error) {
	certStr = strings.TrimSpace(certStr)
	var der []byte
	if strings.Contains(certStr, "-----BEGIN") {
		block, _ := pem.Decode([]byte(certStr))
		if block == nil {
			return nil, errs.UsageError("sso: invalid PEM certificate block")
		}
		der = block.Bytes
	} else {
		clean := strings.Join(strings.Fields(certStr), "")
		b, err := base64.StdEncoding.DecodeString(clean)
		if err != nil {
			return nil, errs.UsageError(fmt.Sprintf("sso: invalid base64 certificate: %v", err))
		}
		der = b
	}
	cert, err := x509.ParseCertificate(der)
	if err != nil {
		return nil, errs.UsageError(fmt.Sprintf("sso: parse x509 certificate: %v", err))
	}
	return cert, nil
}

func extractCertFromMetadata(metadataXML string) (*x509.Certificate, error) {
	for _, tag := range []string{"X509Certificate", "ds:X509Certificate"} {
		startTag := "<" + tag + ">"
		endTag := "</" + tag + ">"
		start := strings.Index(metadataXML, startTag)
		if start != -1 {
			end := strings.Index(metadataXML[start:], endTag)
			if end != -1 {
				certContent := metadataXML[start+len(startTag) : start+end]
				return parseX509Cert(certContent)
			}
		}
	}
	return nil, errs.UsageError("sso: no X509Certificate found in IdP metadata")
}

func removeSignatureElement(xmlStr string) string {
	for _, tag := range []string{"Signature", "ds:Signature"} {
		startTag := "<" + tag
		endTag := "</" + tag + ">"
		for {
			start := strings.Index(xmlStr, startTag)
			if start == -1 {
				break
			}
			end := strings.Index(xmlStr[start:], endTag)
			if end == -1 {
				break
			}
			xmlStr = xmlStr[:start] + xmlStr[start+end+len(endTag):]
		}
	}
	return xmlStr
}

func parseSAMLTime(s string) (time.Time, error) {
	formats := []string{
		time.RFC3339Nano,
		time.RFC3339,
		"2006-01-02T15:04:05Z",
		"2006-01-02T15:04:05",
	}
	for _, f := range formats {
		if t, err := time.Parse(f, s); err == nil {
			return t.UTC(), nil
		}
	}
	return time.Time{}, fmt.Errorf("unable to parse SAML timestamp %q", s)
}
