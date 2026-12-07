package sso_test

import (
	"encoding/base64"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
	"time"

	"github.com/krewire/services/auth/sso"
)

// Fixtures in testdata/saml were signed by xmlsec1 (libxmlsec1/libxml2), an
// implementation independent of this package; see testdata/saml/gen.sh.
const (
	fixtureSP        = "https://sp.fixture.test/metadata"
	fixtureACS       = "https://sp.fixture.test/acs"
	fixtureIdP       = "https://idp.fixture.test/metadata"
	fixtureRequestID = "_req-fixture"
)

var fixtureNow = time.Date(2026, 1, 1, 0, 1, 0, 0, time.UTC)

func fixtureConfig(t *testing.T) sso.SAMLConfig {
	t.Helper()
	cert, err := os.ReadFile("testdata/saml/idp-cert.pem")
	if err != nil {
		t.Fatal(err)
	}
	return sso.SAMLConfig{
		EntityID:       fixtureSP,
		ACSURL:         fixtureACS,
		IdPEntityID:    fixtureIdP,
		IdPCertificate: string(cert),
		ReplayCache:    sso.NewSAMLReplayCache(),
		Now:            func() time.Time { return fixtureNow },
	}
}

func readFixture(t *testing.T, name string) string {
	t.Helper()
	b, err := os.ReadFile(filepath.Join("testdata/saml", name))
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

func parseFixtureXML(doc string, cfg sso.SAMLConfig) (*sso.SAMLUser, error) {
	return sso.ParseSAMLResponseForRequest(base64.StdEncoding.EncodeToString([]byte(doc)), cfg, fixtureRequestID)
}

type samlFixtureCase struct {
	file      string
	nameID    string
	firstName string
	lastName  string
	sha1      bool
}

var xmlsecFixtures = []samlFixtureCase{
	// Okta/Shibboleth style: saml2p/saml2 prefixes, ds: signature in the
	// assertion, pretty-printed, PrefixList="xs" for xsi:type="xs:string",
	// escaped text, an unused namespace on the Response.
	{file: "prefixed-assertion-signed.xml", nameID: "alice@fixture.test", firstName: `Alice & <Co> "Ltd"`},
	// Default namespaces only, signed Response (no assertion signature),
	// RSA-SHA512 / SHA-512, exc-c14n#WithComments for SignedInfo.
	{file: "default-ns-response-signed.xml", nameID: "bob@fixture.test", firstName: "Bob"},
	// AD FS style: both Response and Assertion signed, assertion in a
	// default namespace under a samlp: response, non-ASCII text, fractional
	// seconds.
	{file: "adfs-both-signed.xml", nameID: "carol@fixture.test", lastName: "Ölçer – 日本"},
	// PrefixList on both CanonicalizationMethod and the Reference transform,
	// including "#default" and prefixes that are not in scope.
	{file: "inclusive-prefixes-assertion-signed.xml", nameID: "alice@fixture.test", firstName: `Alice & <Co> "Ltd"`},
	// "#default" in PrefixList with a default namespace in scope but unused
	// by the prefixed assertion, plus the WithComments transform variant.
	{file: "default-inclusive-assertion-signed.xml", nameID: "dave@fixture.test"},
	// CRLF line ends and literal tab/newline inside an attribute value.
	{file: "crlf-assertion-signed.xml", nameID: "alice@fixture.test", firstName: `Alice & <Co> "Ltd"`},
	// RSA-SHA1 / SHA-1: only with AllowSHA1.
	{file: "sha1-assertion-signed.xml", nameID: "alice@fixture.test", firstName: `Alice & <Co> "Ltd"`, sha1: true},
}

func TestSAMLFixtures_XmlsecSignedResponsesVerify(t *testing.T) {
	for _, fx := range xmlsecFixtures {
		t.Run(fx.file, func(t *testing.T) {
			doc := readFixture(t, fx.file)
			cfg := fixtureConfig(t)
			if fx.sha1 {
				if _, err := parseFixtureXML(doc, cfg); err == nil || !strings.Contains(err.Error(), "not accepted") {
					t.Fatalf("SHA-1 fixture accepted without AllowSHA1: %v", err)
				}
				cfg.AllowSHA1 = true
			}
			user, err := parseFixtureXML(doc, cfg)
			if err != nil {
				t.Fatalf("rejected: %v", err)
			}
			if user.NameID != fx.nameID {
				t.Errorf("NameID = %q, want %q", user.NameID, fx.nameID)
			}
			if fx.firstName != "" && user.FirstName != fx.firstName {
				t.Errorf("FirstName = %q, want %q", user.FirstName, fx.firstName)
			}
			if fx.lastName != "" && user.LastName != fx.lastName {
				t.Errorf("LastName = %q, want %q", user.LastName, fx.lastName)
			}
			// Second use of the same assertion is a replay.
			if _, err := parseFixtureXML(doc, cfg); err == nil {
				t.Error("replayed fixture accepted")
			}
		})
	}
}

// TestSAMLFixtures_TamperingFailsClosed alters signed content of every
// fixture in ways that keep the XML well formed.
func TestSAMLFixtures_TamperingFailsClosed(t *testing.T) {
	reNameID := regexp.MustCompile(`(<(?:\w+:)?NameID[^>]*>)([^<]+)(<)`)
	reDigest := regexp.MustCompile(`(<(?:\w+:)?DigestValue>)([A-Za-z0-9+/])`)
	for _, fx := range xmlsecFixtures {
		doc := readFixture(t, fx.file)
		cfg := fixtureConfig(t)
		cfg.AllowSHA1 = true
		tampered := map[string]string{
			"NameID changed":     reNameID.ReplaceAllString(doc, "${1}admin@fixture.test${3}"),
			"audience changed":   strings.Replace(doc, ">https://sp.fixture.test/metadata<", ">https://sp.fixture.test/metadata/<", 1),
			"digest changed":     reDigest.ReplaceAllStringFunc(doc, func(m string) string { return m[:len(m)-1] + flipB64(m[len(m)-1:]) }),
			"assertion ID moved": strings.Replace(doc, `ID="_assert-`, `ID="_moved-`, 1),
			"signature dropped":  regexp.MustCompile(`(?s)<(\w+:)?Signature\b.*?</(\w+:)?Signature>`).ReplaceAllString(doc, ""),
			"prefix renamed":     renameSAMLPrefix(doc),
		}
		for name, forged := range tampered {
			if forged == doc {
				if name == "prefix renamed" {
					continue // fixture uses default namespaces only
				}
				t.Fatalf("%s/%s: tampering did not change the document", fx.file, name)
			}
			if user, err := parseFixtureXML(forged, cfg); err == nil {
				t.Errorf("%s/%s: accepted (NameID %q)", fx.file, name, user.NameID)
			}
		}
	}
}

func flipB64(c string) string {
	if c == "A" {
		return "B"
	}
	return "A"
}

// renameSAMLPrefix rebinds the assertion prefix to another name. The
// expanded names stay the same, but exclusive C14N output (and therefore
// the digest) changes, so a verifier that ignored prefixes would accept it.
func renameSAMLPrefix(doc string) string {
	for _, p := range []string{"saml2", "saml"} {
		if strings.Contains(doc, "xmlns:"+p+`="urn:oasis:names:tc:SAML:2.0:assertion"`) {
			doc = strings.ReplaceAll(doc, "<"+p+":", "<evil:")
			doc = strings.ReplaceAll(doc, "</"+p+":", "</evil:")
			return strings.ReplaceAll(doc, "xmlns:"+p+"=", "xmlns:evil=")
		}
	}
	return doc
}

// TestSAMLFixtures_WrappingWithRealSignatures replays xmlsec1-signed
// assertions inside classic signature-wrapping layouts.
func TestSAMLFixtures_WrappingWithRealSignatures(t *testing.T) {
	doc := readFixture(t, "prefixed-assertion-signed.xml")
	assertion := regexp.MustCompile(`(?s)<saml2:Assertion\b.*</saml2:Assertion>`).FindString(doc)
	if assertion == "" {
		t.Fatal("test setup: assertion not found")
	}
	evil := regexp.MustCompile(`(?s)<ds:Signature\b.*</ds:Signature>`).ReplaceAllString(assertion, "")
	evil = strings.Replace(evil, "alice@fixture.test", "admin@fixture.test", -1)
	evil = strings.Replace(evil, `ID="_assert-prefixed"`, `ID="_evil"`, 1)
	dupID := strings.Replace(evil, `ID="_evil"`, `ID="_assert-prefixed"`, 1)

	cases := map[string]string{
		// Signed assertion moved into Extensions, forged one in its place.
		"signed assertion in Extensions": strings.Replace(doc, assertion,
			`<saml2p:Extensions>`+assertion+`</saml2p:Extensions>`+evil, 1),
		// Forged assertion placed before the signed one.
		"forged assertion first": strings.Replace(doc, assertion, evil+assertion, 1),
		// Forged assertion reusing the signed assertion's ID.
		"duplicate ID": strings.Replace(doc, assertion, dupID+assertion, 1),
		// Signed assertion nested inside the forged one.
		"signed assertion nested": strings.Replace(doc, assertion,
			strings.Replace(evil, "</saml2:Assertion>", assertion+"</saml2:Assertion>", 1), 1),
		// Comment splitting the NameID (CVE-2017-11427 class).
		"comment in NameID": strings.Replace(doc, "alice@fixture.test</saml2:NameID>", "admin@fixture.test<!---->.alice@fixture.test</saml2:NameID>", 1),
	}
	for name, forged := range cases {
		if forged == doc {
			t.Fatalf("%s: setup did not change the document", name)
		}
		if user, err := parseFixtureXML(forged, fixtureConfig(t)); err == nil {
			t.Errorf("%s: accepted (NameID %q)", name, user.NameID)
		}
	}
}

// TestSignSAMLResponse_VerifiedByXmlsec1 checks the signer's output with
// xmlsec1 when it is installed.
func TestSignSAMLResponse_VerifiedByXmlsec1(t *testing.T) {
	bin, err := exec.LookPath("xmlsec1")
	if err != nil {
		t.Skip("xmlsec1 not installed (brew install libxmlsec1); skipping cross-check")
	}
	key, certPEM := generateTestIdPKeyPair(t)
	signed, err := sso.SignSAMLResponse(samlFixture{Attributes: `<AttributeStatement>
  <Attribute Name="email"><AttributeValue>x&amp;y@example.test</AttributeValue></Attribute>
</AttributeStatement>`}.xml(), key, certPEM)
	if err != nil {
		t.Fatal(err)
	}
	dir := t.TempDir()
	docPath, certPath := filepath.Join(dir, "signed.xml"), filepath.Join(dir, "cert.pem")
	if err := os.WriteFile(docPath, []byte(signed), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(certPath, []byte(certPEM), 0o600); err != nil {
		t.Fatal(err)
	}
	out, err := exec.Command(bin, "--verify", "--lax-key-search",
		"--id-attr:ID", "urn:oasis:names:tc:SAML:2.0:assertion:Assertion",
		"--pubkey-cert-pem", certPath, "--enabled-reference-uris", "same-doc", docPath).CombinedOutput()
	if err != nil {
		t.Fatalf("xmlsec1 rejected SignSAMLResponse output: %v\n%s", err, out)
	}
}

// TestSAMLFixtures_PublishedSimpleSAMLphpResponses verifies responses issued
// by a real SimpleSAMLphp IdP and published with the python3-saml test suite
// (testdata/saml/external/python3-saml/README). They use RSA-SHA1, so they
// need AllowSHA1, and are checked at their issue time.
func TestSAMLFixtures_PublishedSimpleSAMLphpResponses(t *testing.T) {
	dir := "testdata/saml/external/python3-saml"
	cert, err := os.ReadFile(filepath.Join(dir, "idp-cert.pem"))
	if err != nil {
		t.Fatal(err)
	}
	cases := []struct {
		file, issuer, audience, requestID, nameID string
		issued                                    time.Time
		signed                                    string
	}{
		{"signed_message_response.xml", "https://pitbulk.no-ip.org/simplesaml/saml2/idp/metadata.php",
			"https://pitbulk.no-ip.org/newonelogin/demo1/metadata.php", "ONELOGIN_5d9e319c1b8a67da48227964c28d280e7860f804",
			"_b98f98bb1ab512ced653b58baaff543448daed535d", time.Date(2014, 3, 21, 13, 41, 9, 0, time.UTC), "Response"},
		{"signed_assertion_response.xml", "https://pitbulk.no-ip.org/simplesaml/saml2/idp/metadata.php",
			"https://pitbulk.no-ip.org/newonelogin/demo1/metadata.php", "ONELOGIN_612bbf9b1645294aa0b4637b1bc5f39de8b79ceb",
			"_3af62f1d03513bdd61dd5bf04d3deb7aa617480e22", time.Date(2014, 3, 31, 0, 37, 16, 0, time.UTC), "Assertion"},
		{"valid_response.xml", "http://idp.example.com/", "http://stuff.com/endpoints/metadata.php",
			"ONELOGIN_5fe9d6e499b2f0913206aab3f7191729049bb807",
			"492882615acf31c8096b627245d76ae53036c090", time.Date(2014, 2, 19, 1, 37, 1, 0, time.UTC), "Response and Assertion"},
	}
	for _, c := range cases {
		t.Run(c.file, func(t *testing.T) {
			raw, err := os.ReadFile(filepath.Join(dir, c.file))
			if err != nil {
				t.Fatal(err)
			}
			issued := c.issued
			cfg := sso.SAMLConfig{
				EntityID:       c.audience,
				ACSURL:         "https://pitbulk.no-ip.org/newonelogin/demo1/index.php?acs",
				IdPEntityID:    c.issuer,
				IdPCertificate: string(cert),
				AllowSHA1:      true,
				ReplayCache:    sso.NewSAMLReplayCache(),
				Now:            func() time.Time { return issued.Add(30 * time.Second) },
			}
			b64 := base64.StdEncoding.EncodeToString(raw)
			user, err := sso.ParseSAMLResponseForRequest(b64, cfg, c.requestID)
			if err != nil {
				t.Fatalf("published %s-signed response rejected: %v", c.signed, err)
			}
			if user.NameID != c.nameID {
				t.Errorf("NameID = %q, want %q", user.NameID, c.nameID)
			}
			// Tampering with the subject breaks the real signature.
			forged := strings.Replace(string(raw), c.nameID, "_admin", 1)
			cfg.ReplayCache = sso.NewSAMLReplayCache()
			if _, err := sso.ParseSAMLResponseForRequest(base64.StdEncoding.EncodeToString([]byte(forged)), cfg, c.requestID); err == nil {
				t.Error("tampered published response accepted")
			}
			// Without AllowSHA1 the published responses are refused.
			cfg.AllowSHA1 = false
			cfg.ReplayCache = sso.NewSAMLReplayCache()
			if _, err := sso.ParseSAMLResponseForRequest(b64, cfg, c.requestID); err == nil {
				t.Error("SHA-1 response accepted without AllowSHA1")
			}
		})
	}
}
