package sso_test

import (
	"context"
	"crypto/rand"
	"crypto/rsa"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/base64"
	"encoding/json"
	"encoding/pem"
	"fmt"
	"math/big"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/krewire/services/auth/sso"
)

func generateTestIdPKeyPair(t *testing.T) (*rsa.PrivateKey, string) {
	t.Helper()
	privKey, err := rsa.GenerateKey(rand.Reader, 2048)
	if err != nil {
		t.Fatalf("generate RSA key: %v", err)
	}

	tmpl := x509.Certificate{
		SerialNumber: big.NewInt(1001),
		Subject:      pkix.Name{CommonName: "Test IdP"},
		NotBefore:    time.Now().Add(-1 * time.Hour),
		NotAfter:     time.Now().Add(24 * time.Hour),
	}
	certDER, err := x509.CreateCertificate(rand.Reader, &tmpl, &tmpl, &privKey.PublicKey, privKey)
	if err != nil {
		t.Fatalf("create test certificate: %v", err)
	}
	certPEM := string(pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: certDER}))
	return privKey, certPEM
}

func TestPKCE_Generation(t *testing.T) {
	verifier, challenge, err := sso.GeneratePKCE()
	if err != nil {
		t.Fatalf("GeneratePKCE failed: %v", err)
	}

	if len(verifier) < 43 || len(challenge) < 43 {
		t.Errorf("invalid verifier or challenge length: verifier=%d, challenge=%d", len(verifier), len(challenge))
	}
}

func TestOIDCProvider_FlowWithMockServer(t *testing.T) {
	ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")

		if r.URL.Path == "/token" {
			_ = json.NewEncoder(w).Encode(map[string]interface{}{
				"access_token": "mock_jwt_access_token_123",
				"token_type":   "Bearer",
				"expires_in":   3600,
			})
			return
		}

		if r.URL.Path == "/userinfo" {
			auth := r.Header.Get("Authorization")
			if auth != "Bearer mock_jwt_access_token_123" {
				w.WriteHeader(http.StatusUnauthorized)
				return
			}

			_ = json.NewEncoder(w).Encode(map[string]interface{}{
				"sub":     "google-oauth2|109283746",
				"email":   "user@krewire.com",
				"name":    "Krewire Tester",
				"picture": "https://avatar.krewire.com/109283746.png",
			})
			return
		}

		w.WriteHeader(http.StatusNotFound)
	}))
	defer ts.Close()

	provider, err := sso.NewOIDCProvider(sso.OIDCConfig{
		Name:        "mock-oidc",
		ClientID:    "client_id_xyz",
		AuthURL:     "https://auth.example.com/oauth/authorize",
		TokenURL:    ts.URL + "/token",
		UserInfoURL: ts.URL + "/userinfo",
		RedirectURL: "https://my-app.com/callback",
		HTTPClient:  ts.Client(),
	})
	if err != nil {
		t.Fatalf("NewOIDCProvider failed: %v", err)
	}

	// 1. AuthCodeURL with PKCE
	authURL := provider.AuthCodeURL("random_state_123", sso.WithPKCE("challenge_code", "S256"))
	if !strings.Contains(authURL, "client_id=client_id_xyz") || !strings.Contains(authURL, "code_challenge=challenge_code") {
		t.Errorf("malformed auth URL: %s", authURL)
	}

	ctx := context.Background()

	// 2. Token Exchange
	token, err := provider.Exchange(ctx, "auth_code_from_idp")
	if err != nil {
		t.Fatalf("Exchange failed: %v", err)
	}
	if token.AccessToken != "mock_jwt_access_token_123" {
		t.Errorf("unexpected access token: %s", token.AccessToken)
	}

	// 3. UserInfo
	userInfo, err := provider.UserInfo(ctx, token.AccessToken)
	if err != nil {
		t.Fatalf("UserInfo failed: %v", err)
	}

	if userInfo.Email != "user@krewire.com" || userInfo.Name != "Krewire Tester" {
		t.Errorf("unexpected userInfo: %+v", userInfo)
	}
}

func TestSAML_MetadataAndAssertionParsing(t *testing.T) {
	meta := sso.GenerateSPMetadata(sso.SAMLConfig{
		EntityID: "https://auth.krewire.com/saml/metadata",
		ACSURL:   "https://auth.krewire.com/saml/acs",
	})

	if !strings.Contains(meta, `entityID="https://auth.krewire.com/saml/metadata"`) {
		t.Errorf("metadata missing entityID: %s", meta)
	}
	if !strings.Contains(meta, `Location="https://auth.krewire.com/saml/acs"`) {
		t.Errorf("metadata missing ACSURL: %s", meta)
	}

	privKey, certPEM := generateTestIdPKeyPair(t)
	cfg := testSAMLConfig(certPEM)
	parse := func(b64 string, cfg sso.SAMLConfig) (*sso.SAMLUser, error) {
		return sso.ParseSAMLResponseForRequest(b64, cfg, testRequestID)
	}

	sample := samlFixture{
		NameID: "budi@perusahaan.co.id",
		Attributes: `<AttributeStatement>
      <Attribute Name="email"><AttributeValue>budi@perusahaan.co.id</AttributeValue></Attribute>
      <Attribute Name="givenName"><AttributeValue>Budi</AttributeValue></Attribute>
      <Attribute Name="surname"><AttributeValue>Pratama</AttributeValue></Attribute>
    </AttributeStatement>`,
	}
	sampleXML := sample.xml()

	// 1. Signed response parses correctly
	signedXML, err := sso.SignSAMLResponse(sampleXML, privKey, certPEM)
	if err != nil {
		t.Fatalf("SignSAMLResponse failed: %v", err)
	}

	b64 := base64.StdEncoding.EncodeToString([]byte(signedXML))
	samlUser, err := parse(b64, cfg)
	if err != nil {
		t.Fatalf("ParseSAMLResponse failed: %v", err)
	}

	if samlUser.Email != "budi@perusahaan.co.id" || samlUser.FirstName != "Budi" || samlUser.LastName != "Pratama" {
		t.Errorf("unexpected parsed SAML user: %+v", samlUser)
	}

	// 2. Unsigned SAML assertion MUST be rejected
	unsignedB64 := base64.StdEncoding.EncodeToString([]byte(sampleXML))
	if _, err = parse(unsignedB64, testSAMLConfig(certPEM)); err == nil {
		t.Fatal("expected error for unsigned SAML response, got nil")
	}

	// 3. Forged / tampered assertion MUST be rejected
	tamperedXML := strings.Replace(signedXML, "budi@perusahaan.co.id", "attacker@evil.com", 1)
	if _, err = parse(base64.StdEncoding.EncodeToString([]byte(tamperedXML)), testSAMLConfig(certPEM)); err == nil {
		t.Fatal("expected error for tampered SAML payload, got nil")
	}

	// 4. Invalid signature (signed with rogue key) MUST be rejected
	rogueKey, rogueCert := generateTestIdPKeyPair(t)
	rogueSigned, _ := sso.SignSAMLResponse(sampleXML, rogueKey, rogueCert)
	if _, err = parse(base64.StdEncoding.EncodeToString([]byte(rogueSigned)), testSAMLConfig(certPEM)); err == nil {
		t.Fatal("expected error for assertion signed by untrusted key, got nil")
	}

	// 5. Expired assertion MUST be rejected
	signedExpired, _ := sso.SignSAMLResponse(samlFixture{NotOnOrAfter: time.Now().Add(-10 * time.Minute)}.xml(), privKey, certPEM)
	if _, err = parse(base64.StdEncoding.EncodeToString([]byte(signedExpired)), testSAMLConfig(certPEM)); err == nil {
		t.Fatal("expected error for expired SAML assertion, got nil")
	}

	// 6. Audience mismatch MUST be rejected
	signedMismatch, _ := sso.SignSAMLResponse(samlFixture{Audience: "https://wrong-sp.com/metadata"}.xml(), privKey, certPEM)
	if _, err = parse(base64.StdEncoding.EncodeToString([]byte(signedMismatch)), testSAMLConfig(certPEM)); err == nil {
		t.Fatal("expected error for audience mismatch, got nil")
	}

	// 7. Verify IdPMetadata configuration path (fresh replay cache)
	idpMetaXML := fmt.Sprintf(`<EntityDescriptor entityID="https://idp.example.com"><IDPSSODescriptor><KeyDescriptor use="signing"><KeyInfo xmlns="http://www.w3.org/2000/09/xmldsig#"><X509Data><X509Certificate>%s</X509Certificate></X509Data></KeyInfo></KeyDescriptor></IDPSSODescriptor></EntityDescriptor>`, certPEM)
	cfgMeta := testSAMLConfig("")
	cfgMeta.IdPMetadata = idpMetaXML
	userFromMeta, err := parse(b64, cfgMeta)
	if err != nil {
		t.Fatalf("ParseSAMLResponse with IdPMetadata failed: %v", err)
	}
	if userFromMeta.Email != "budi@perusahaan.co.id" {
		t.Errorf("unexpected user from IdPMetadata: %+v", userFromMeta)
	}
}
