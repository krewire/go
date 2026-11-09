package sso_test

import (
	"crypto"
	"crypto/rand"
	"crypto/rsa"
	"crypto/sha1"
	"encoding/base64"
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/krewire/auth/pkg/sso"
)

const (
	testSPEntityID  = "https://auth.example.test/saml/metadata"
	testACSURL      = "https://auth.example.test/saml/acs"
	testIdPEntityID = "https://idp.example.test/metadata"
	testRequestID   = "_req-1234"
)

// samlFixture describes one response; zero values take valid defaults.
type samlFixture struct {
	NameID       string
	AssertionID  string
	Issuer       string
	Destination  string
	Audience     string
	Recipient    string
	InResponseTo string
	NoInResponse bool // omit InResponseTo entirely (unsolicited)
	NotOnOrAfter time.Time
	Attributes   string
}

func (f samlFixture) xml() string {
	now := time.Now().UTC()
	def := func(v, d string) string {
		if v == "" {
			return d
		}
		return v
	}
	if f.NotOnOrAfter.IsZero() {
		f.NotOnOrAfter = now.Add(10 * time.Minute)
	}
	irt := def(f.InResponseTo, testRequestID)
	respIRT, scdIRT := fmt.Sprintf(` InResponseTo="%s"`, irt), fmt.Sprintf(` InResponseTo="%s"`, irt)
	if f.NoInResponse {
		respIRT, scdIRT = "", ""
	}
	return fmt.Sprintf(`<Response xmlns="urn:oasis:names:tc:SAML:2.0:protocol" ID="_resp-1" Destination="%s"%s><Issuer xmlns="urn:oasis:names:tc:SAML:2.0:assertion">%s</Issuer><Status><StatusCode Value="urn:oasis:names:tc:SAML:2.0:status:Success"/></Status><Assertion xmlns="urn:oasis:names:tc:SAML:2.0:assertion" ID="%s"><Issuer>%s</Issuer><Subject><NameID>%s</NameID><SubjectConfirmation Method="urn:oasis:names:tc:SAML:2.0:cm:bearer"><SubjectConfirmationData Recipient="%s" NotOnOrAfter="%s"%s/></SubjectConfirmation></Subject><Conditions NotBefore="%s" NotOnOrAfter="%s"><AudienceRestriction><Audience>%s</Audience></AudienceRestriction></Conditions>%s</Assertion></Response>`,
		def(f.Destination, testACSURL), respIRT,
		def(f.Issuer, testIdPEntityID),
		def(f.AssertionID, "_assert-"+randomID()),
		def(f.Issuer, testIdPEntityID),
		def(f.NameID, "user@example.test"),
		def(f.Recipient, testACSURL), f.NotOnOrAfter.Format(time.RFC3339), scdIRT,
		now.Add(-time.Minute).Format(time.RFC3339), f.NotOnOrAfter.Format(time.RFC3339),
		def(f.Audience, testSPEntityID),
		f.Attributes)
}

func randomID() string {
	b := make([]byte, 8)
	_, _ = rand.Read(b)
	return fmt.Sprintf("%x", b)
}

func testSAMLConfig(certPEM string) sso.SAMLConfig {
	return sso.SAMLConfig{
		EntityID:       testSPEntityID,
		ACSURL:         testACSURL,
		IdPEntityID:    testIdPEntityID,
		IdPCertificate: certPEM,
		ReplayCache:    sso.NewSAMLReplayCache(),
	}
}

func signFixture(t *testing.T, key *rsa.PrivateKey, certPEM string, f samlFixture) string {
	t.Helper()
	signed, err := sso.SignSAMLResponse(f.xml(), key, certPEM)
	if err != nil {
		t.Fatalf("SignSAMLResponse: %v", err)
	}
	return base64.StdEncoding.EncodeToString([]byte(signed))
}

func TestSAML_ValidSolicitedResponse(t *testing.T) {
	key, cert := generateTestIdPKeyPair(t)
	cfg := testSAMLConfig(cert)
	user, err := sso.ParseSAMLResponseForRequest(signFixture(t, key, cert, samlFixture{}), cfg, testRequestID)
	if err != nil {
		t.Fatalf("valid response rejected: %v", err)
	}
	if user.NameID != "user@example.test" {
		t.Fatalf("unexpected user %+v", user)
	}
}

func TestSAML_RejectsProtocolViolations(t *testing.T) {
	key, cert := generateTestIdPKeyPair(t)
	cases := map[string]samlFixture{
		"wrong issuer":         {Issuer: "https://evil-idp.example.test"},
		"wrong destination":    {Destination: "https://other-sp.example.test/acs"},
		"wrong recipient":      {Recipient: "https://other-sp.example.test/acs"},
		"wrong audience":       {Audience: "https://other-sp.example.test/metadata"},
		"wrong InResponseTo":   {InResponseTo: "_someone-elses-request"},
		"unsolicited response": {NoInResponse: true},
		"expired":              {NotOnOrAfter: time.Now().Add(-10 * time.Minute)},
	}
	for name, f := range cases {
		if _, err := sso.ParseSAMLResponseForRequest(signFixture(t, key, cert, f), testSAMLConfig(cert), testRequestID); err == nil {
			t.Errorf("%s: expected rejection", name)
		}
	}

	// Missing audience restriction entirely.
	raw := strings.Replace(samlFixture{}.xml(), "<AudienceRestriction><Audience>"+testSPEntityID+"</Audience></AudienceRestriction>", "", 1)
	signed, _ := sso.SignSAMLResponse(raw, key, cert)
	if _, err := sso.ParseSAMLResponseForRequest(base64.StdEncoding.EncodeToString([]byte(signed)), testSAMLConfig(cert), testRequestID); err == nil {
		t.Error("assertion without Audience accepted")
	}

	// Required configuration.
	cfg := testSAMLConfig(cert)
	cfg.IdPEntityID = ""
	if _, err := sso.ParseSAMLResponseForRequest(signFixture(t, key, cert, samlFixture{}), cfg, testRequestID); err == nil {
		t.Error("expected error without IdPEntityID")
	}
}

func TestSAML_UnsolicitedOnlyWhenAllowed(t *testing.T) {
	key, cert := generateTestIdPKeyPair(t)
	cfg := testSAMLConfig(cert)
	resp := signFixture(t, key, cert, samlFixture{NoInResponse: true})
	if _, err := sso.ParseSAMLResponse(resp, cfg); err == nil {
		t.Fatal("unsolicited response accepted without AllowIdPInitiated")
	}
	cfg.AllowIdPInitiated = true
	if _, err := sso.ParseSAMLResponse(resp, cfg); err != nil {
		t.Fatalf("unsolicited response rejected with AllowIdPInitiated: %v", err)
	}
	// A response answering some request is never accepted as unsolicited.
	if _, err := sso.ParseSAMLResponse(signFixture(t, key, cert, samlFixture{}), cfg); err == nil {
		t.Fatal("solicited response accepted without a request ID")
	}
}

func TestSAML_RejectsReplay(t *testing.T) {
	key, cert := generateTestIdPKeyPair(t)
	cfg := testSAMLConfig(cert)
	resp := signFixture(t, key, cert, samlFixture{AssertionID: "_assert-replay"})
	if _, err := sso.ParseSAMLResponseForRequest(resp, cfg, testRequestID); err != nil {
		t.Fatalf("first use rejected: %v", err)
	}
	if _, err := sso.ParseSAMLResponseForRequest(resp, cfg, testRequestID); err == nil {
		t.Fatal("replayed assertion accepted")
	}
}

func TestSAML_RejectsReferenceToOtherElement(t *testing.T) {
	key, cert := generateTestIdPKeyPair(t)
	signed, _ := sso.SignSAMLResponse(samlFixture{AssertionID: "_a1"}.xml(), key, cert)
	// Renaming the assertion breaks the URI binding (and the digest).
	forged := strings.Replace(signed, `ID="_a1"`, `ID="_a2"`, 1)
	if _, err := sso.ParseSAMLResponseForRequest(base64.StdEncoding.EncodeToString([]byte(forged)), testSAMLConfig(cert), testRequestID); err == nil {
		t.Fatal("assertion whose ID differs from the signed reference accepted")
	}
}

// resignSHA1 rewrites a signed response to use RSA-SHA1 and a SHA-1 digest.
func resignSHA1(t *testing.T, signed string, key *rsa.PrivateKey) string {
	t.Helper()
	si := reSignedInfo.FindString(signed)
	payload := signed[strings.Index(signed, "<Assertion"):]
	payload = payload[:strings.Index(payload, "</Assertion>")+len("</Assertion>")]
	payload = payload[:strings.Index(payload, "<Signature")] + payload[strings.Index(payload, "</Signature>")+len("</Signature>"):]
	digest := sha1.Sum([]byte(strings.TrimSpace(payload)))

	newSI := strings.Replace(si, "http://www.w3.org/2001/04/xmldsig-more#rsa-sha256", "http://www.w3.org/2000/09/xmldsig#rsa-sha1", 1)
	newSI = strings.Replace(newSI, "http://www.w3.org/2001/04/xmlenc#sha256", "http://www.w3.org/2000/09/xmldsig#sha1", 1)
	start := strings.Index(newSI, "<DigestValue>") + len("<DigestValue>")
	end := strings.Index(newSI, "</DigestValue>")
	newSI = newSI[:start] + base64.StdEncoding.EncodeToString(digest[:]) + newSI[end:]

	h := sha1.Sum([]byte(newSI))
	sig, err := rsa.SignPKCS1v15(rand.Reader, key, crypto.SHA1, h[:])
	if err != nil {
		t.Fatal(err)
	}
	out := strings.Replace(signed, si, newSI, 1)
	oldSig := reSignatureValue.FindStringSubmatch(out)[1]
	return strings.Replace(out, oldSig, base64.StdEncoding.EncodeToString(sig), 1)
}

func TestSAML_SHA1RejectedByDefault(t *testing.T) {
	key, cert := generateTestIdPKeyPair(t)
	signed, _ := sso.SignSAMLResponse(samlFixture{}.xml(), key, cert)
	sha1Resp := base64.StdEncoding.EncodeToString([]byte(resignSHA1(t, signed, key)))

	cfg := testSAMLConfig(cert)
	if _, err := sso.ParseSAMLResponseForRequest(sha1Resp, cfg, testRequestID); err == nil {
		t.Fatal("SHA-1 signed response accepted by default")
	}
	cfg.AllowSHA1 = true
	if _, err := sso.ParseSAMLResponseForRequest(sha1Resp, cfg, testRequestID); err != nil {
		t.Fatalf("SHA-1 response rejected with AllowSHA1: %v", err)
	}
}
