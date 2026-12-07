package sso_test

import (
	"crypto/sha256"
	"encoding/base64"
	"regexp"
	"strings"
	"testing"

	"github.com/krewire/services/auth/sso"
)

// signedAssertionFor returns a legitimately signed response for nameID, as an
// IdP would issue it to an ordinary (attacker-controlled) account.
func signedAssertionFor(t *testing.T, nameID string) (signed string, cfg sso.SAMLConfig) {
	t.Helper()
	privKey, certPEM := generateTestIdPKeyPair(t)
	cfg = testSAMLConfig(certPEM)
	cfg.AllowIdPInitiated = true
	signed, err := sso.SignSAMLResponse(samlFixture{NameID: nameID, NoInResponse: true}.xml(), privKey, certPEM)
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

	// An otherwise valid assertion for another user.
	full := samlFixture{NameID: "admin@example.test", NoInResponse: true}.xml()
	forgedAssertion := full[strings.Index(full, "<Assertion") : strings.Index(full, "</Assertion>")+len("</Assertion>")]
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
	full := samlFixture{NameID: "admin@example.test", NoInResponse: true}.xml()
	evil := full[strings.Index(full, "<Assertion") : strings.Index(full, "</Assertion>")+len("</Assertion>")]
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
	forged := strings.Replace(legit, "<Status>", "<!-- note --><Status>", 1)
	if forged == legit {
		t.Fatal("test setup: comment not injected")
	}

	if _, err := sso.ParseSAMLResponse(base64.StdEncoding.EncodeToString([]byte(forged)), cfg); err == nil {
		t.Fatal("response containing an XML comment was accepted")
	}
}
