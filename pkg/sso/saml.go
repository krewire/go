package sso

import (
	"crypto"
	"crypto/hmac"
	"crypto/rand"
	"crypto/rsa"
	"crypto/sha1"
	"crypto/sha256"
	"crypto/x509"
	"encoding/base64"
	"encoding/pem"
	"encoding/xml"
	"errors"
	"fmt"
	"io"
	"strings"
	"time"

	"github.com/krewire/krewire/pkg/errs"
)

// SAMLConfig defines Service Provider and Identity Provider metadata for SAML 2.0.
type SAMLConfig struct {
	EntityID       string        // e.g. "https://auth.krewire.com/saml/metadata"
	ACSURL         string        // Assertion Consumer Service URL: "https://auth.krewire.com/saml/acs"
	Certificate    string        // SP X.509 Certificate (PEM or base64)
	IdPMetadata    string        // Identity Provider metadata XML or URL
	IdPCertificate string        // IdP X.509 Certificate (PEM or base64) for signature verification
	ClockSkew      time.Duration // Allowed clock skew tolerance (defaults to 2 minutes)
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
	XMLName   xml.Name          `xml:"Response"`
	Signature *samlSignatureXML `xml:"Signature"`
	Assertion struct {
		XMLName   xml.Name          `xml:"Assertion"`
		Signature *samlSignatureXML `xml:"Signature"`
		Subject   struct {
			NameID string `xml:"NameID"`
		} `xml:"Subject"`
		Conditions struct {
			NotBefore           string `xml:"NotBefore,attr"`
			NotOnOrAfter        string `xml:"NotOnOrAfter,attr"`
			AudienceRestriction struct {
				Audience string `xml:"Audience"`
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

// SignSAMLResponse produces a digitally signed SAML 2.0 response XML string.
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

	signedInfoXML := fmt.Sprintf(`<SignedInfo xmlns="http://www.w3.org/2000/09/xmldsig#"><CanonicalizationMethod Algorithm="http://www.w3.org/2001/10/xml-exc-c14n#"/><SignatureMethod Algorithm="http://www.w3.org/2001/04/xmldsig-more#rsa-sha256"/><Reference URI=""><Transforms><Transform Algorithm="http://www.w3.org/2000/09/xmldsig#enveloped-signature"/><Transform Algorithm="http://www.w3.org/2001/10/xml-exc-c14n#"/></Transforms><DigestMethod Algorithm="http://www.w3.org/2001/04/xmlenc#sha256"/><DigestValue>%s</DigestValue></Reference></SignedInfo>`, digestB64)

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

// ParseSAMLResponse decodes and extracts user claims from an incoming Base64-encoded SAMLResponse,
// enforcing XML digital signature verification and assertion conditions against SAMLConfig.
func ParseSAMLResponse(rawBase64 string, cfg SAMLConfig) (*SAMLUser, error) {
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

	var hashAlgo crypto.Hash
	sigMethod := strings.ToLower(signedInfo.SignatureMethod.Algorithm)
	if strings.Contains(sigMethod, "rsa-sha1") || strings.Contains(sigMethod, "sha1") {
		hashAlgo = crypto.SHA1
		h := sha1.Sum([]byte(rawSignedInfo))
		if err := rsa.VerifyPKCS1v15(rsaPubKey, hashAlgo, h[:], sigBytes); err != nil {
			return nil, errs.FailureError(fmt.Sprintf("sso: invalid cryptographic signature: %v", err))
		}
	} else {
		hashAlgo = crypto.SHA256
		h := sha256.Sum256([]byte(rawSignedInfo))
		if err := rsa.VerifyPKCS1v15(rsaPubKey, hashAlgo, h[:], sigBytes); err != nil {
			return nil, errs.FailureError(fmt.Sprintf("sso: invalid cryptographic signature: %v", err))
		}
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

	digestAlgo := strings.ToLower(signedInfo.Reference.DigestMethod.Algorithm)
	var actualDigest []byte
	if strings.Contains(digestAlgo, "sha1") {
		d := sha1.Sum([]byte(strings.TrimSpace(signedPayload)))
		actualDigest = d[:]
	} else {
		d := sha256.Sum256([]byte(strings.TrimSpace(signedPayload)))
		actualDigest = d[:]
	}

	if !hmac.Equal(actualDigest, expectedDigest) {
		return nil, errs.FailureError("sso: saml assertion digest mismatch: payload has been tampered")
	}

	// 5. Validate Assertion Timing Conditions
	clockSkew := cfg.ClockSkew
	if clockSkew <= 0 {
		clockSkew = 2 * time.Minute
	}
	now := time.Now().UTC()

	conditions := resp.Assertion.Conditions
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

	// 6. Validate AudienceRestriction
	if cfg.EntityID != "" && conditions.AudienceRestriction.Audience != "" {
		if conditions.AudienceRestriction.Audience != cfg.EntityID {
			return nil, errs.FailureError(fmt.Sprintf("sso: audience mismatch: expected %q, got %q", cfg.EntityID, conditions.AudienceRestriction.Audience))
		}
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
