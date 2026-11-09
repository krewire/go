package sso

import (
	"crypto"
	"crypto/hmac"
	"crypto/rand"
	"crypto/rsa"
	_ "crypto/sha1" // registers crypto.SHA1 for the opt-in AllowSHA1 path
	"crypto/sha256"
	_ "crypto/sha512" // registers crypto.SHA512
	"crypto/x509"
	"encoding/base64"
	"encoding/pem"
	"encoding/xml"
	"errors"
	"fmt"
	"io"
	"regexp"
	"strings"
	"sync"
	"time"

	"github.com/krewire/krewire/pkg/errs"
)

// SAMLConfig defines Service Provider and Identity Provider metadata for SAML 2.0.
//
// ParseSAMLResponse requires EntityID (the expected Audience), ACSURL (the
// expected Destination and Recipient) and IdPEntityID (the expected Issuer).
type SAMLConfig struct {
	EntityID       string        // e.g. "https://auth.krewire.com/saml/metadata"
	ACSURL         string        // Assertion Consumer Service URL: "https://auth.krewire.com/saml/acs"
	Certificate    string        // SP X.509 Certificate (PEM or base64)
	IdPMetadata    string        // Identity Provider metadata XML or URL
	IdPCertificate string        // IdP X.509 Certificate (PEM or base64) for signature verification
	ClockSkew      time.Duration // Allowed clock skew tolerance (defaults to 2 minutes)
	// IdPEntityID is the identity provider's entity ID; the assertion (and
	// the response, when it names one) must carry it as Issuer.
	IdPEntityID string
	// AllowSHA1 accepts RSA-SHA1 signatures and SHA-1 digests. SHA-1 is
	// rejected by default.
	AllowSHA1 bool
	// AllowIdPInitiated accepts unsolicited responses (no InResponseTo) when
	// the caller passes no request ID. Unsolicited SSO is easier to replay
	// and to use for login CSRF; leave it off unless the IdP requires it.
	AllowIdPInitiated bool
	// ReplayCache records consumed assertion IDs until they expire. When nil
	// a process-wide cache is used; share one cache per SP across replicas'
	// worth of traffic only if all traffic reaches this process.
	ReplayCache *SAMLReplayCache
}

// SAMLReplayCache remembers consumed assertion IDs until their validity ends,
// so a captured response cannot be posted twice.
type SAMLReplayCache struct {
	mu   sync.Mutex
	seen map[string]time.Time
}

// NewSAMLReplayCache returns an empty in-memory replay cache.
func NewSAMLReplayCache() *SAMLReplayCache {
	return &SAMLReplayCache{seen: make(map[string]time.Time)}
}

// claim records id as used until expiry. It reports false when id was
// already used and has not yet expired.
func (c *SAMLReplayCache) claim(id string, expiry, now time.Time) bool {
	c.mu.Lock()
	defer c.mu.Unlock()
	if until, ok := c.seen[id]; ok && now.Before(until) {
		return false
	}
	if len(c.seen) >= 1024 {
		for k, until := range c.seen {
			if !now.Before(until) {
				delete(c.seen, k)
			}
		}
	}
	c.seen[id] = expiry
	return true
}

var defaultSAMLReplayCache = NewSAMLReplayCache()

// XML-DSig algorithm identifiers accepted by ParseSAMLResponse.
const (
	algRSASHA1   = "http://www.w3.org/2000/09/xmldsig#rsa-sha1"
	algRSASHA256 = "http://www.w3.org/2001/04/xmldsig-more#rsa-sha256"
	algRSASHA512 = "http://www.w3.org/2001/04/xmldsig-more#rsa-sha512"
	algSHA1      = "http://www.w3.org/2000/09/xmldsig#sha1"
	algSHA256    = "http://www.w3.org/2001/04/xmlenc#sha256"
	algSHA512    = "http://www.w3.org/2001/04/xmlenc#sha512"

	samlStatusSuccess = "urn:oasis:names:tc:SAML:2.0:status:Success"
	samlBearer        = "urn:oasis:names:tc:SAML:2.0:cm:bearer"
)

// samlHash maps an accepted signature or digest algorithm URI to its hash.
func samlHash(uri string, allowSHA1 bool) (crypto.Hash, bool) {
	switch strings.TrimSpace(uri) {
	case algRSASHA256, algSHA256:
		return crypto.SHA256, true
	case algRSASHA512, algSHA512:
		return crypto.SHA512, true
	case algRSASHA1, algSHA1:
		return crypto.SHA1, allowSHA1
	}
	return 0, false
}

// GenerateSPMetadata produces standard SAML 2.0 XML metadata for identity provider configuration.
func GenerateSPMetadata(cfg SAMLConfig) string {
	var certXML string
	if cfg.Certificate != "" {
		cleanCert := strings.ReplaceAll(cfg.Certificate, "-----BEGIN CERTIFICATE-----", "")
		cleanCert = strings.ReplaceAll(cleanCert, "-----END CERTIFICATE-----", "")
		cleanCert = strings.TrimSpace(cleanCert)
		certXML = fmt.Sprintf(`
    <md:KeyDescriptor use="signing">
      <ds:KeyInfo xmlns:ds="http://www.w3.org/2000/09/xmldsig#">
        <ds:X509Data>
          <ds:X509Certificate>%s</ds:X509Certificate>
        </ds:X509Data>
      </ds:KeyInfo>
    </md:KeyDescriptor>`, cleanCert)
	}

	return fmt.Sprintf(`<?xml version="1.0" encoding="UTF-8"?>
<md:EntityDescriptor xmlns:md="urn:oasis:names:tc:SAML:2.0:metadata" entityID="%s">
  <md:SPSSODescriptor AuthnRequestsSigned="false" WantAssertionsSigned="true" protocolSupportEnumeration="urn:oasis:names:tc:SAML:2.0:protocol">%s
    <md:NameIDFormat>urn:oasis:names:tc:SAML:1.1:nameid-format:emailAddress</md:NameIDFormat>
    <md:AssertionConsumerService Binding="urn:oasis:names:tc:SAML:2.0:bindings:HTTP-POST" Location="%s" index="0" isDefault="true"/>
  </md:SPSSODescriptor>
</md:EntityDescriptor>`, cfg.EntityID, certXML, cfg.ACSURL)
}

// SAMLUser represents claims parsed from a valid SAML assertion.
type SAMLUser struct {
	NameID     string
	Email      string
	FirstName  string
	LastName   string
	Attributes map[string][]string
}

type samlSignatureXML struct {
	XMLName    xml.Name `xml:"Signature"`
	SignedInfo struct {
		CanonicalizationMethod struct {
			Algorithm string `xml:"Algorithm,attr"`
		} `xml:"CanonicalizationMethod"`
		SignatureMethod struct {
			Algorithm string `xml:"Algorithm,attr"`
		} `xml:"SignatureMethod"`
		Reference struct {
			URI          string `xml:"URI,attr"`
			DigestMethod struct {
				Algorithm string `xml:"Algorithm,attr"`
			} `xml:"DigestMethod"`
			DigestValue string `xml:"DigestValue"`
		} `xml:"Reference"`
	} `xml:"SignedInfo"`
	SignatureValue string `xml:"SignatureValue"`
	KeyInfo        struct {
		X509Data struct {
			X509Certificate string `xml:"X509Certificate"`
		} `xml:"X509Data"`
	} `xml:"KeyInfo"`
}

type samlResponseXML struct {
	XMLName      xml.Name          `xml:"Response"`
	Destination  string            `xml:"Destination,attr"`
	InResponseTo string            `xml:"InResponseTo,attr"`
	Issuer       string            `xml:"Issuer"`
	Signature    *samlSignatureXML `xml:"Signature"`
	Status       struct {
		StatusCode struct {
			Value string `xml:"Value,attr"`
		} `xml:"StatusCode"`
	} `xml:"Status"`
	Assertion struct {
		XMLName   xml.Name          `xml:"Assertion"`
		ID        string            `xml:"ID,attr"`
		Issuer    string            `xml:"Issuer"`
		Signature *samlSignatureXML `xml:"Signature"`
		Subject   struct {
			NameID               string `xml:"NameID"`
			SubjectConfirmations []struct {
				Method string `xml:"Method,attr"`
				Data   struct {
					Recipient    string `xml:"Recipient,attr"`
					NotBefore    string `xml:"NotBefore,attr"`
					NotOnOrAfter string `xml:"NotOnOrAfter,attr"`
					InResponseTo string `xml:"InResponseTo,attr"`
				} `xml:"SubjectConfirmationData"`
			} `xml:"SubjectConfirmation"`
		} `xml:"Subject"`
		Conditions struct {
			NotBefore            string `xml:"NotBefore,attr"`
			NotOnOrAfter         string `xml:"NotOnOrAfter,attr"`
			AudienceRestrictions []struct {
				Audiences []string `xml:"Audience"`
			} `xml:"AudienceRestriction"`
		} `xml:"Conditions"`
		AttributeStatement struct {
			Attributes []struct {
				Name   string   `xml:"Name,attr"`
				Values []string `xml:"AttributeValue"`
			} `xml:"Attribute"`
		} `xml:"AttributeStatement"`
	} `xml:"Assertion"`
}

var reAssertionID = regexp.MustCompile(`<(?:\w+:)?Assertion\b[^>]*\sID="([^"]+)"`)

// SignSAMLResponse produces a digitally signed SAML 2.0 response XML string.
// It exists for tests and IdP simulators: the signature covers the
// assertion (Reference URI "#<Assertion ID>") using RSA-SHA256.
func SignSAMLResponse(rawXML string, privKey *rsa.PrivateKey, certPEM string) (string, error) {
	cleanCert := strings.ReplaceAll(certPEM, "-----BEGIN CERTIFICATE-----", "")
	cleanCert = strings.ReplaceAll(cleanCert, "-----END CERTIFICATE-----", "")
	cleanCert = strings.TrimSpace(cleanCert)
	cleanCert = strings.Join(strings.Fields(cleanCert), "")

	cleanXML := removeSignatureElement(rawXML)
	payloadToSign, err := extractSignedPayload(rawXML)
	if err != nil {
		payloadToSign = cleanXML
	}
	digest := sha256.Sum256([]byte(strings.TrimSpace(payloadToSign)))
	digestB64 := base64.StdEncoding.EncodeToString(digest[:])

	refURI := ""
	if m := reAssertionID.FindStringSubmatch(cleanXML); m != nil {
		refURI = "#" + m[1]
	}
	signedInfoXML := fmt.Sprintf(`<SignedInfo xmlns="http://www.w3.org/2000/09/xmldsig#"><CanonicalizationMethod Algorithm="http://www.w3.org/2001/10/xml-exc-c14n#"/><SignatureMethod Algorithm="http://www.w3.org/2001/04/xmldsig-more#rsa-sha256"/><Reference URI="%s"><Transforms><Transform Algorithm="http://www.w3.org/2000/09/xmldsig#enveloped-signature"/><Transform Algorithm="http://www.w3.org/2001/10/xml-exc-c14n#"/></Transforms><DigestMethod Algorithm="http://www.w3.org/2001/04/xmlenc#sha256"/><DigestValue>%s</DigestValue></Reference></SignedInfo>`, refURI, digestB64)

	siHash := sha256.Sum256([]byte(signedInfoXML))
	sig, err := rsa.SignPKCS1v15(rand.Reader, privKey, crypto.SHA256, siHash[:])
	if err != nil {
		return "", errs.FailureError(fmt.Sprintf("sso: sign saml payload: %v", err))
	}
	sigB64 := base64.StdEncoding.EncodeToString(sig)

	sigXML := fmt.Sprintf(`<Signature xmlns="http://www.w3.org/2000/09/xmldsig#">%s<SignatureValue>%s</SignatureValue><KeyInfo><X509Data><X509Certificate>%s</X509Certificate></X509Data></KeyInfo></Signature>`, signedInfoXML, sigB64, cleanCert)

	if idx := strings.Index(cleanXML, "</Subject>"); idx != -1 {
		idx += len("</Subject>")
		return cleanXML[:idx] + sigXML + cleanXML[idx:], nil
	}
	if idx := strings.Index(cleanXML, "<Assertion"); idx != -1 {
		endIdx := strings.Index(cleanXML[idx:], ">")
		if endIdx != -1 {
			insertAt := idx + endIdx + 1
			return cleanXML[:insertAt] + sigXML + cleanXML[insertAt:], nil
		}
	}
	if idx := strings.Index(cleanXML, "<Response"); idx != -1 {
		endIdx := strings.Index(cleanXML[idx:], ">")
		if endIdx != -1 {
			insertAt := idx + endIdx + 1
			return cleanXML[:insertAt] + sigXML + cleanXML[insertAt:], nil
		}
	}
	return cleanXML + sigXML, nil
}

// ParseSAMLResponse validates an unsolicited (IdP-initiated) response; it is
// ParseSAMLResponseForRequest with no request ID and therefore fails unless
// cfg.AllowIdPInitiated is set.
func ParseSAMLResponse(rawBase64 string, cfg SAMLConfig) (*SAMLUser, error) {
	return ParseSAMLResponseForRequest(rawBase64, cfg, "")
}

// ParseSAMLResponseForRequest decodes a Base64 SAMLResponse and returns its
// claims after enforcing: the XML signature over the single assertion
// (Reference URI "#<Assertion ID>", RSA-SHA256/512, SHA-1 only with
// AllowSHA1); a Success status; Issuer == cfg.IdPEntityID; Destination (when
// present) == cfg.ACSURL; an Audience equal to cfg.EntityID in every
// AudienceRestriction; Conditions NotBefore/NotOnOrAfter; a bearer
// SubjectConfirmation whose Recipient == cfg.ACSURL and whose NotOnOrAfter
// has not passed; InResponseTo == requestID (or, with requestID empty and
// AllowIdPInitiated set, no InResponseTo at all); and a one-time assertion ID
// (replay cache).
//
// Canonicalization remains byte-level rather than exclusive C14N, so
// responses from real IdPs that re-serialise XML may fail verification.
func ParseSAMLResponseForRequest(rawBase64 string, cfg SAMLConfig, requestID string) (*SAMLUser, error) {
	if cfg.EntityID == "" || cfg.ACSURL == "" || cfg.IdPEntityID == "" {
		return nil, errs.UsageError("sso: SAMLConfig requires EntityID, ACSURL and IdPEntityID")
	}
	xmlBytes, err := base64.StdEncoding.DecodeString(rawBase64)
	if err != nil {
		return nil, errs.UsageError("sso: invalid base64 saml response")
	}

	// 0. Structural guard. Signature verification below locates SignedInfo
	// and the signed payload by byte search, while claims are read through
	// the struct decoder. Both views must refer to the same single elements,
	// otherwise signed bytes can be replayed next to forged claims (XML
	// signature wrapping).
	if err := checkSAMLStructure(xmlBytes); err != nil {
		return nil, err
	}

	var resp samlResponseXML
	if err := xml.Unmarshal(xmlBytes, &resp); err != nil {
		return nil, errs.FailureError(fmt.Sprintf("sso: parse saml xml: %v", err))
	}

	// 1. Enforce presence of digital signature
	sig := resp.Assertion.Signature
	if sig == nil {
		sig = resp.Signature
	}
	if sig == nil {
		return nil, errs.FailureError("sso: saml response or assertion is unsigned")
	}

	// 2. Resolve IdP certificate for signature verification
	idpCert, err := getIDPCertificate(cfg)
	if err != nil {
		return nil, err
	}
	rsaPubKey, ok := idpCert.PublicKey.(*rsa.PublicKey)
	if !ok {
		return nil, errs.FailureError("sso: IdP public key is not RSA")
	}

	// 3. Verify XMLDSig over SignedInfo
	rawSignedInfo, err := extractSignedInfo(string(xmlBytes))
	if err != nil {
		return nil, errs.FailureError(fmt.Sprintf("sso: extract SignedInfo: %v", err))
	}
	// Algorithms and the expected digest are taken from the exact bytes whose
	// signature is verified, never from a separately decoded element.
	signedInfo, err := decodeSignedInfo(rawSignedInfo)
	if err != nil {
		return nil, err
	}
	sigBytes, err := base64.StdEncoding.DecodeString(strings.Join(strings.Fields(sig.SignatureValue), ""))
	if err != nil {
		return nil, errs.FailureError(fmt.Sprintf("sso: decode signature value: %v", err))
	}

	sigHash, ok := samlHash(signedInfo.SignatureMethod.Algorithm, cfg.AllowSHA1)
	if !ok || !strings.Contains(signedInfo.SignatureMethod.Algorithm, "rsa-") {
		return nil, errs.FailureError(fmt.Sprintf("sso: signature algorithm %q not accepted", signedInfo.SignatureMethod.Algorithm))
	}
	h := sigHash.New()
	h.Write([]byte(rawSignedInfo))
	if err := rsa.VerifyPKCS1v15(rsaPubKey, sigHash, h.Sum(nil), sigBytes); err != nil {
		return nil, errs.FailureError(fmt.Sprintf("sso: invalid cryptographic signature: %v", err))
	}

	// 4. Verify Payload Digest
	signedPayload, err := extractSignedPayload(string(xmlBytes))
	if err != nil {
		return nil, errs.FailureError(fmt.Sprintf("sso: extract payload for digest verification: %v", err))
	}
	if root, err := rootLocalName(signedPayload); err != nil || root != "Assertion" {
		return nil, errs.FailureError("sso: signed payload is not the assertion")
	}
	expectedDigest, err := base64.StdEncoding.DecodeString(strings.Join(strings.Fields(signedInfo.Reference.DigestValue), ""))
	if err != nil {
		return nil, errs.FailureError(fmt.Sprintf("sso: decode digest value: %v", err))
	}

	digestHash, ok := samlHash(signedInfo.Reference.DigestMethod.Algorithm, cfg.AllowSHA1)
	if !ok || strings.Contains(signedInfo.Reference.DigestMethod.Algorithm, "rsa-") {
		return nil, errs.FailureError(fmt.Sprintf("sso: digest algorithm %q not accepted", signedInfo.Reference.DigestMethod.Algorithm))
	}
	d := digestHash.New()
	d.Write([]byte(strings.TrimSpace(signedPayload)))
	if !hmac.Equal(d.Sum(nil), expectedDigest) {
		return nil, errs.FailureError("sso: saml assertion digest mismatch: payload has been tampered")
	}

	// The signature must reference the assertion that claims are read from.
	assertion := resp.Assertion
	if assertion.ID == "" {
		return nil, errs.FailureError("sso: saml assertion has no ID")
	}
	if signedInfo.Reference.URI != "#"+assertion.ID {
		return nil, errs.FailureError(fmt.Sprintf("sso: signature reference %q does not name assertion %q", signedInfo.Reference.URI, assertion.ID))
	}

	// Protocol-level checks: status, issuer, destination.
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

	// 5. Validate Assertion Timing Conditions
	clockSkew := cfg.ClockSkew
	if clockSkew <= 0 {
		clockSkew = 2 * time.Minute
	}
	now := time.Now().UTC()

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

	// 6. Validate AudienceRestriction: at least one, and each must list us.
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

	// 6b. Bearer subject confirmation bound to this ACS and request.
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

	// 6c. One-time use: remember the assertion ID until it expires.
	expiry := confirmedUntil
	if conditions.NotOnOrAfter != "" {
		if na, err := parseSAMLTime(conditions.NotOnOrAfter); err == nil && na.After(expiry) {
			expiry = na
		}
	}
	cache := cfg.ReplayCache
	if cache == nil {
		cache = defaultSAMLReplayCache
	}
	if !cache.claim(cfg.IdPEntityID+"|"+assertion.ID, expiry.Add(clockSkew), now) {
		return nil, errs.FailureError("sso: saml assertion has already been used")
	}

	// 7. Extract Claims
	if strings.TrimSpace(resp.Assertion.Subject.NameID) == "" {
		return nil, errs.FailureError("sso: saml assertion has no subject NameID")
	}
	user := &SAMLUser{
		NameID:     resp.Assertion.Subject.NameID,
		Email:      resp.Assertion.Subject.NameID,
		Attributes: make(map[string][]string),
	}

	for _, attr := range resp.Assertion.AttributeStatement.Attributes {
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

// samlSignedInfoXML is the subset of ds:SignedInfo the verifier relies on.
type samlSignedInfoXML struct {
	XMLName         xml.Name `xml:"SignedInfo"`
	SignatureMethod struct {
		Algorithm string `xml:"Algorithm,attr"`
	} `xml:"SignatureMethod"`
	Reference struct {
		URI          string `xml:"URI,attr"`
		DigestMethod struct {
			Algorithm string `xml:"Algorithm,attr"`
		} `xml:"DigestMethod"`
		DigestValue string `xml:"DigestValue"`
	} `xml:"Reference"`
}

// decodeSignedInfo parses the verified SignedInfo bytes.
func decodeSignedInfo(raw string) (*samlSignedInfoXML, error) {
	var si samlSignedInfoXML
	if err := xml.Unmarshal([]byte(raw), &si); err != nil {
		return nil, errs.FailureError(fmt.Sprintf("sso: parse SignedInfo: %v", err))
	}
	if strings.TrimSpace(si.Reference.DigestValue) == "" {
		return nil, errs.FailureError("sso: SignedInfo has no digest value")
	}
	return &si, nil
}

// rootLocalName returns the local name of the first element in fragment.
func rootLocalName(fragment string) (string, error) {
	dec := xml.NewDecoder(strings.NewReader(fragment))
	for {
		tok, err := dec.Token()
		if err != nil {
			return "", err
		}
		if se, ok := tok.(xml.StartElement); ok {
			return se.Name.Local, nil
		}
	}
}

// checkSAMLStructure rejects documents whose shape would let the byte-level
// signature checks and the struct decoder disagree about which elements are
// signed: comments, CDATA, DTDs and processing instructions (which hide
// markup from the decoder but not from byte search), markup inside attribute
// values, and anything other than exactly one Assertion, Signature and
// SignedInfo element.
func checkSAMLStructure(doc []byte) error {
	if strings.Contains(string(doc), "<!") {
		return errs.FailureError("sso: saml response must not contain comments, CDATA or DTDs")
	}

	counts := map[string]int{}
	dec := xml.NewDecoder(strings.NewReader(string(doc)))
	first := true
	for {
		tok, err := dec.Token()
		if errors.Is(err, io.EOF) {
			break
		}
		if err != nil {
			return errs.FailureError(fmt.Sprintf("sso: parse saml xml: %v", err))
		}
		switch t := tok.(type) {
		case xml.StartElement:
			counts[t.Name.Local]++
			for _, attr := range t.Attr {
				if strings.ContainsAny(attr.Value, "<>") {
					return errs.FailureError("sso: saml attribute values must not contain markup")
				}
			}
		case xml.ProcInst:
			if !first || t.Target != "xml" {
				return errs.FailureError("sso: saml response must not contain processing instructions")
			}
		case xml.Comment, xml.Directive:
			return errs.FailureError("sso: saml response must not contain comments or directives")
		}
		if _, isSpace := tok.(xml.CharData); !isSpace {
			first = false
		}
	}

	for _, name := range []string{"Assertion", "Signature", "SignedInfo"} {
		if counts[name] != 1 {
			return errs.FailureError(fmt.Sprintf("sso: saml response must contain exactly one %s element (found %d)", name, counts[name]))
		}
	}
	if counts["Response"] > 1 {
		return errs.FailureError("sso: saml response must contain at most one Response element")
	}
	return nil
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

func extractSignedInfo(xmlStr string) (string, error) {
	for _, tag := range []string{"SignedInfo", "ds:SignedInfo"} {
		startTag := "<" + tag
		endTag := "</" + tag + ">"
		start := strings.Index(xmlStr, startTag)
		if start != -1 {
			end := strings.Index(xmlStr[start:], endTag)
			if end != -1 {
				raw := xmlStr[start : start+end+len(endTag)]
				return canonicalizeSignedInfo(raw), nil
			}
		}
	}
	return "", fmt.Errorf("SignedInfo element not found")
}

func canonicalizeSignedInfo(si string) string {
	si = strings.TrimSpace(si)
	if !strings.Contains(si, `xmlns=`) && !strings.Contains(si, `xmlns:ds=`) {
		if strings.HasPrefix(si, "<ds:SignedInfo") {
			si = strings.Replace(si, "<ds:SignedInfo", `<ds:SignedInfo xmlns:ds="http://www.w3.org/2000/09/xmldsig#"`, 1)
		} else {
			si = strings.Replace(si, "<SignedInfo", `<SignedInfo xmlns="http://www.w3.org/2000/09/xmldsig#"`, 1)
		}
	}
	return si
}

func extractSignedPayload(xmlStr string) (string, error) {
	for _, tag := range []string{"Assertion", "saml:Assertion", "saml2:Assertion"} {
		startTag := "<" + tag
		endTag := "</" + tag + ">"
		start := strings.Index(xmlStr, startTag)
		if start != -1 {
			end := strings.Index(xmlStr[start:], endTag)
			if end != -1 {
				payload := xmlStr[start : start+end+len(endTag)]
				return removeSignatureElement(payload), nil
			}
		}
	}
	for _, tag := range []string{"Response", "samlp:Response", "saml2p:Response"} {
		startTag := "<" + tag
		endTag := "</" + tag + ">"
		start := strings.Index(xmlStr, startTag)
		if start != -1 {
			end := strings.Index(xmlStr[start:], endTag)
			if end != -1 {
				payload := xmlStr[start : start+end+len(endTag)]
				return removeSignatureElement(payload), nil
			}
		}
	}
	return "", fmt.Errorf("signed payload not found")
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
