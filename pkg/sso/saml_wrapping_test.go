package sso_test

import (
	"crypto/sha256"
	"encoding/base64"
	"fmt"
	"regexp"
	"strings"
	"testing"
	"time"

	"github.com/krewire/auth/pkg/sso"
)

// signedAssertionFor returns a legitimately signed response for nameID, as an
// IdP would issue it to an ordinary (attacker-controlled) account.
func signedAssertionFor(t *testing.T, nameID string) (signed string, cfg sso.SAMLConfig) {
	t.Helper()
	privKey, certPEM := generateTestIdPKeyPair(t)
	cfg = sso.SAMLConfig{
		EntityID:       "https://auth.example.test/saml/metadata",
		IdPCertificate: certPEM,
	}
	now := time.Now().UTC()
	raw := fmt.Sprintf(`<Response xmlns="urn:oasis:names:tc:SAML:2.0:protocol"><Assertion xmlns="urn:oasis:names:tc:SAML:2.0:assertion"><Subject><NameID>%s</NameID></Subject><Conditions NotBefore="%s" NotOnOrAfter="%s"><AudienceRestriction><Audience>%s</Audience></AudienceRestriction></Conditions></Assertion></Response>`,
		nameID, now.Add(-time.Minute).Format(time.RFC3339), now.Add(10*time.Minute).Format(time.RFC3339), cfg.EntityID)
	signed, err := sso.SignSAMLResponse(raw, privKey, certPEM)
	if err != nil {
		t.Fatalf("SignSAMLResponse: %v", err)
	}
	return signed, cfg
}

var (
	reSignedInfo     = regexp.MustCompile(`(?s)<SignedInfo.*?</SignedInfo>`)
	reSignatureValue = regexp.MustCompile(`(?s)<SignatureValue>(.*?)</SignatureValue>`)
)

// TestParseSAMLResponse_RejectsSignedInfoSwap reproduces a signature forgery:
// the attacker replays the IdP-signed SignedInfo of their own assertion (placed
// first in the document, inside an element the parser ignores) and pairs the
// valid SignatureValue with a second, attacker-written SignedInfo whose digest
// covers a forged assertion for another user.
func TestParseSAMLResponse_RejectsSignedInfoSwap(t *testing.T) {
	legit, cfg := signedAssertionFor(t, "attacker@example.test")

	legitSignedInfo := reSignedInfo.FindString(legit)
	sigValue := reSignatureValue.FindStringSubmatch(legit)
	if legitSignedInfo == "" || len(sigValue) != 2 {
		t.Fatal("test setup: could not extract signature parts")
	}

	now := time.Now().UTC()
	forgedAssertion := fmt.Sprintf(`<Assertion xmlns="urn:oasis:names:tc:SAML:2.0:assertion"><Subject><NameID>admin@example.test</NameID></Subject><Conditions NotBefore="%s" NotOnOrAfter="%s"><AudienceRestriction><Audience>%s</Audience></AudienceRestriction></Conditions></Assertion>`,
		now.Add(-time.Minute).Format(time.RFC3339), now.Add(10*time.Minute).Format(time.RFC3339), cfg.EntityID)
	digest := sha256.Sum256([]byte(forgedAssertion))
	forgedSignedInfo := strings.Replace(legitSignedInfo,
		legitSignedInfo[strings.Index(legitSignedInfo, "<DigestValue>"):strings.Index(legitSignedInfo, "</DigestValue>")],
		"<DigestValue>"+base64.StdEncoding.EncodeToString(digest[:]), 1)

	forgedSig := `<Signature xmlns="http://www.w3.org/2000/09/xmldsig#">` + forgedSignedInfo +
		`<SignatureValue>` + sigValue[1] + `</SignatureValue></Signature>`
	withSig := strings.Replace(forgedAssertion, "</Subject>", "</Subject>"+forgedSig, 1)

	forged := `<Response xmlns="urn:oasis:names:tc:SAML:2.0:protocol"><Extensions>` + legitSignedInfo + `</Extensions>` + withSig + `</Response>`

	user, err := sso.ParseSAMLResponse(base64.StdEncoding.EncodeToString([]byte(forged)), cfg)
	if err == nil {
		t.Fatalf("forged response accepted for NameID %q", user.NameID)
	}
}

// TestParseSAMLResponse_RejectsDuplicateAssertion covers classic signature
// wrapping: a valid signed assertion followed by an unsigned forged one that
// the struct decoder would otherwise read claims from.
func TestParseSAMLResponse_RejectsDuplicateAssertion(t *testing.T) {
	legit, cfg := signedAssertionFor(t, "attacker@example.test")
	evil := `<Assertion xmlns="urn:oasis:names:tc:SAML:2.0:assertion"><Subject><NameID>admin@example.test</NameID></Subject></Assertion>`
	forged := strings.Replace(legit, "</Response>", evil+"</Response>", 1)

	user, err := sso.ParseSAMLResponse(base64.StdEncoding.EncodeToString([]byte(forged)), cfg)
	if err == nil {
		t.Fatalf("wrapped response accepted for NameID %q", user.NameID)
	}
}

// TestParseSAMLResponse_RejectsCommentedPayload ensures signed bytes cannot be
// hidden from the struct decoder inside comments.
func TestParseSAMLResponse_RejectsCommentedPayload(t *testing.T) {
	legit, cfg := signedAssertionFor(t, "attacker@example.test")
	forged := strings.Replace(legit, "<Response xmlns=\"urn:oasis:names:tc:SAML:2.0:protocol\">",
		"<Response xmlns=\"urn:oasis:names:tc:SAML:2.0:protocol\"><!-- note -->", 1)

	if _, err := sso.ParseSAMLResponse(base64.StdEncoding.EncodeToString([]byte(forged)), cfg); err == nil {
		t.Fatal("response containing an XML comment was accepted")
	}
}
