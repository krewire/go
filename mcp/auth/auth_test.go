package auth_test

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
	"net/url"
	"strings"
	"testing"
	"time"

	mcpauth "pkg.krewire.com/go/mcp/auth"
	secauth "pkg.krewire.com/go/security/auth"
	"pkg.krewire.com/go/security/auth/identity"
	"pkg.krewire.com/go/security/auth/sso"
	"pkg.krewire.com/go/security/license"
)

var testJWTSecret = []byte("0123456789abcdef0123456789abcdef")

func TestJWTAuthenticatorAndTierResolver(t *testing.T) {
	claims := secauth.DefaultClaims("user_1", time.Hour)
	claims["iss"] = "https://auth.krewire.com"
	claims["aud"] = "krewire-mcp"
	claims["tenant_id"] = "tenant_acme"
	claims["roles"] = []string{"developer"}
	claims["tier"] = license.TierFree

	tok, err := secauth.SignJWT(testJWTSecret, claims)
	if err != nil {
		t.Fatalf("SignJWT: %v", err)
	}

	appKey, privKey, err := license.GenerateKeyPair()
	if err != nil {
		t.Fatalf("GenerateKeyPair: %v", err)
	}
	licKey, err := license.SignWithOptions(license.SignOptions{
		Subject:  "tenant_acme",
		Tier:     license.TierEnterprise,
		Features: []string{"sso_audit", "multi_tenant"},
	}, privKey)
	if err != nil {
		t.Fatalf("license.SignWithOptions: %v", err)
	}
	posture := license.Evaluate("tenant_acme", appKey, licKey)

	comp := &mcpauth.CompositeAuthenticator{
		Authenticators: []mcpauth.Authenticator{
			&mcpauth.JWTAuthenticator{
				Secret:   testJWTSecret,
				Issuer:   "https://auth.krewire.com",
				Audience: "krewire-mcp",
			},
		},
		TierResolver: mcpauth.StaticLicenseTierResolver{Posture: posture},
	}

	p, err := comp.Authenticate(context.Background(), mcpauth.Credential{BearerToken: tok})
	if err != nil {
		t.Fatalf("Authenticate: %v", err)
	}
	if p.UserID != "user_1" || p.TenantID != "tenant_acme" {
		t.Fatalf("unexpected principal identity: %+v", p)
	}
	if p.EffectiveTier() != license.TierEnterprise {
		t.Fatalf("expected enterprise tier from license, got %q", p.EffectiveTier())
	}
	if !p.EffectivePosture().HasFeature("sso_audit") {
		t.Fatalf("expected sso_audit feature on posture")
	}

	// Wrong issuer must fail.
	badAuth := &mcpauth.JWTAuthenticator{Secret: testJWTSecret, Issuer: "https://other.example"}
	if _, err := badAuth.Authenticate(context.Background(), mcpauth.Credential{BearerToken: tok}); err == nil {
		t.Fatal("expected error for unexpected issuer")
	}
}

func TestPATAuthenticator(t *testing.T) {
	ctx := context.Background()
	store := identity.NewMemoryTokenStore()
	svc := identity.NewTokenService(store, nil)

	plain, pat, err := svc.Generate(ctx, "svc_bot", "tenant_beta", []string{"developer"}, time.Hour)
	if err != nil {
		t.Fatalf("Generate PAT: %v", err)
	}

	auth := &mcpauth.PATAuthenticator{
		Service: svc,
		TierLookup: func(_ context.Context, got *identity.PersonalAccessToken) (string, []string) {
			if got.TenantID == "tenant_beta" {
				return license.TierPro, []string{"fast_tools"}
			}
			return license.TierFree, nil
		},
	}

	// Via X-API-Key header
	req := httptest.NewRequest(http.MethodPost, "/mcp", nil)
	req.Header.Set("X-API-Key", plain)
	p, err := auth.Authenticate(ctx, mcpauth.ExtractCredential(req))
	if err != nil {
		t.Fatalf("PAT Authenticate: %v", err)
	}
	if p.Method != mcpauth.MethodPAT || p.TenantID != "tenant_beta" || p.EffectiveTier() != license.TierPro {
		t.Fatalf("unexpected PAT principal: %+v", p)
	}

	// Revoked PAT must fail.
	if err := svc.Revoke(ctx, pat.ID); err != nil {
		t.Fatalf("Revoke: %v", err)
	}
	if _, err := auth.Authenticate(ctx, mcpauth.Credential{BearerToken: plain}); err == nil {
		t.Fatal("expected revoked PAT to fail authentication")
	}
}

type mockOIDCProvider struct {
	authURL string
}

func (m *mockOIDCProvider) Name() string { return "mock-oidc" }

func (m *mockOIDCProvider) AuthCodeURL(state string, opts ...sso.AuthCodeOption) string {
	params := map[string]string{"state": state}
	for _, opt := range opts {
		opt(params)
	}
	q := url.Values{}
	for k, v := range params {
		q.Set(k, v)
	}
	return m.authURL + "?" + q.Encode()
}

func (m *mockOIDCProvider) Exchange(_ context.Context, code string) (*sso.TokenResponse, error) {
	if code != "good-code" {
		return nil, fmt.Errorf("bad code")
	}
	return &sso.TokenResponse{AccessToken: "oidc-access-123", TokenType: "Bearer"}, nil
}

func (m *mockOIDCProvider) UserInfo(_ context.Context, accessToken string) (*sso.SSOUser, error) {
	if accessToken != "oidc-access-123" {
		return nil, fmt.Errorf("bad token")
	}
	return &sso.SSOUser{
		ID:       "oidc_u42",
		Email:    "alice@acme.io",
		Name:     "Alice",
		Provider: "mock-oidc",
		RawClaims: map[string]any{
			"tenant_id": "tenant_acme",
			"roles":     []string{"org_admin"},
			"tier":      license.TierTeam,
		},
	}, nil
}

func TestOIDCSSOHandlerFlow(t *testing.T) {
	issuer := &mcpauth.SessionIssuer{Secret: testJWTSecret, Issuer: "mcp", TTL: time.Hour}
	handler := mcpauth.NewOIDCSSOHandler(&mockOIDCProvider{authURL: "https://idp.example/auth"}, issuer, mcpauth.ClaimMapper{})

	// Step 1: Login redirect includes state, nonce, PKCE S256
	loginReq := httptest.NewRequest(http.MethodGet, "/mcp/sso/oidc/login", nil)
	loginRec := httptest.NewRecorder()
	handler.HandleLogin(loginRec, loginReq)
	if loginRec.Code != http.StatusFound {
		t.Fatalf("expected 302 redirect, got %d", loginRec.Code)
	}
	loc, err := url.Parse(loginRec.Header().Get("Location"))
	if err != nil {
		t.Fatalf("parse Location: %v", err)
	}
	state := loc.Query().Get("state")
	if state == "" || loc.Query().Get("code_challenge_method") != "S256" || loc.Query().Get("nonce") == "" {
		t.Fatalf("missing PKCE/nonce/state in redirect: %s", loc.String())
	}

	// Step 2: Callback exchanges code and mints MCP JWT
	cbReq := httptest.NewRequest(http.MethodGet, "/mcp/sso/oidc/callback?state="+url.QueryEscape(state)+"&code=good-code", nil)
	cbRec := httptest.NewRecorder()
	handler.HandleCallback(cbRec, cbReq)
	if cbRec.Code != http.StatusOK {
		t.Fatalf("expected 200 callback, got %d: %s", cbRec.Code, cbRec.Body.String())
	}

	var out struct {
		AccessToken string             `json:"access_token"`
		Principal   *mcpauth.Principal `json:"principal"`
	}
	if err := json.Unmarshal(cbRec.Body.Bytes(), &out); err != nil {
		t.Fatalf("unmarshal callback response: %v", err)
	}
	if out.AccessToken == "" || out.Principal.TenantID != "tenant_acme" || out.Principal.EffectiveTier() != license.TierTeam {
		t.Fatalf("unexpected OIDC issued token/principal: %+v", out)
	}

	// Step 3: Reusing the same state must fail
	replayRec := httptest.NewRecorder()
	handler.HandleCallback(replayRec, cbReq)
	if replayRec.Code != http.StatusUnauthorized {
		t.Fatalf("expected 401 on replayed state, got %d", replayRec.Code)
	}
}

func TestSAMLSSOHandlerFlowAndReplayProtection(t *testing.T) {
	priv, err := rsa.GenerateKey(rand.Reader, 2048)
	if err != nil {
		t.Fatalf("rsa.GenerateKey: %v", err)
	}
	tmpl := x509.Certificate{
		SerialNumber: big.NewInt(1),
		Subject:      pkix.Name{CommonName: "idp.example.com"},
		NotBefore:    time.Now().Add(-time.Hour),
		NotAfter:     time.Now().Add(24 * time.Hour),
		KeyUsage:     x509.KeyUsageDigitalSignature,
	}
	der, err := x509.CreateCertificate(rand.Reader, &tmpl, &tmpl, &priv.PublicKey, priv)
	if err != nil {
		t.Fatalf("CreateCertificate: %v", err)
	}
	certPEM := string(pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: der}))

	cfg := sso.SAMLConfig{
		EntityID:       "https://mcp.krewire.com/saml/metadata",
		ACSURL:         "https://mcp.krewire.com/mcp/sso/saml/acs",
		IdPEntityID:    "https://idp.example.com",
		IdPCertificate: certPEM,
	}
	issuer := &mcpauth.SessionIssuer{Secret: testJWTSecret, TTL: time.Hour}
	handler := mcpauth.NewSAMLSSOHandler(cfg, issuer, mcpauth.ClaimMapper{})

	// Metadata endpoint
	metaRec := httptest.NewRecorder()
	handler.HandleMetadata(metaRec, httptest.NewRequest(http.MethodGet, "/mcp/sso/saml/metadata", nil))
	if metaRec.Code != http.StatusOK || !strings.Contains(metaRec.Body.String(), cfg.EntityID) {
		t.Fatalf("unexpected SAML metadata response: %d", metaRec.Code)
	}

	now := time.Now().UTC()
	rawXML := fmt.Sprintf(`<Response xmlns="urn:oasis:names:tc:SAML:2.0:protocol" ID="_resp1" InResponseTo="_req1" Version="2.0" IssueInstant="%s" Destination="%s"><Issuer xmlns="urn:oasis:names:tc:SAML:2.0:assertion">%s</Issuer><Status><StatusCode Value="urn:oasis:names:tc:SAML:2.0:status:Success"/></Status><Assertion xmlns="urn:oasis:names:tc:SAML:2.0:assertion" ID="_assert1" Version="2.0" IssueInstant="%s"><Issuer>%s</Issuer><Subject><NameID>bob@corp.io</NameID><SubjectConfirmation Method="urn:oasis:names:tc:SAML:2.0:cm:bearer"><SubjectConfirmationData InResponseTo="_req1" NotOnOrAfter="%s" Recipient="%s"/></SubjectConfirmation></Subject><Conditions NotBefore="%s" NotOnOrAfter="%s"><AudienceRestriction><Audience>%s</Audience></AudienceRestriction></Conditions><AttributeStatement><Attribute Name="email"><AttributeValue>bob@corp.io</AttributeValue></Attribute><Attribute Name="tenant_id"><AttributeValue>tenant_corp</AttributeValue></Attribute><Attribute Name="roles"><AttributeValue>developer</AttributeValue></Attribute><Attribute Name="tier"><AttributeValue>enterprise</AttributeValue></Attribute></AttributeStatement></Assertion></Response>`,
		now.Format(time.RFC3339), cfg.ACSURL, cfg.IdPEntityID,
		now.Format(time.RFC3339), cfg.IdPEntityID,
		now.Add(5*time.Minute).Format(time.RFC3339), cfg.ACSURL,
		now.Add(-time.Minute).Format(time.RFC3339), now.Add(5*time.Minute).Format(time.RFC3339),
		cfg.EntityID,
	)

	signedXML, err := sso.SignSAMLResponse(rawXML, priv, certPEM)
	if err != nil {
		t.Fatalf("SignSAMLResponse: %v", err)
	}
	signedB64 := base64.StdEncoding.EncodeToString([]byte(signedXML))

	form := url.Values{}
	form.Set("SAMLResponse", signedB64)
	form.Set("RelayState", "_req1")
	acsReq := httptest.NewRequest(http.MethodPost, "/mcp/sso/saml/acs", strings.NewReader(form.Encode()))
	acsReq.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	acsRec := httptest.NewRecorder()
	handler.HandleACS(acsRec, acsReq)
	if acsRec.Code != http.StatusOK {
		t.Fatalf("expected 200 on SAML ACS, got %d: %s", acsRec.Code, acsRec.Body.String())
	}

	var out struct {
		AccessToken string             `json:"access_token"`
		Principal   *mcpauth.Principal `json:"principal"`
	}
	if err := json.Unmarshal(acsRec.Body.Bytes(), &out); err != nil {
		t.Fatalf("unmarshal ACS output: %v", err)
	}
	if out.Principal.TenantID != "tenant_corp" || out.Principal.EffectiveTier() != license.TierEnterprise || out.Principal.Method != mcpauth.MethodSAML {
		t.Fatalf("unexpected SAML principal: %+v", out.Principal)
	}

	// Replaying the same SAML assertion must be rejected.
	replayReq := httptest.NewRequest(http.MethodPost, "/mcp/sso/saml/acs", strings.NewReader(form.Encode()))
	replayReq.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	replayRec := httptest.NewRecorder()
	handler.HandleACS(replayRec, replayReq)
	if replayRec.Code != http.StatusUnauthorized {
		t.Fatalf("expected 401 on SAML replay, got %d", replayRec.Code)
	}
}

func TestKrewireAuthenticator(t *testing.T) {
	authSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/api/userinfo" {
			w.WriteHeader(http.StatusNotFound)
			return
		}
		if r.Header.Get("Authorization") != "Bearer kwp_test_unified_key" {
			w.WriteHeader(http.StatusUnauthorized)
			return
		}
		_ = json.NewEncoder(w).Encode(map[string]any{
			"sub":            "usr_owner",
			"email":          "admin@krewire.com",
			"tenant_id":      "krewire",
			"roles":          []string{"superadmin"},
			"platform_roles": []string{"superadmin"},
		})
	}))
	defer authSrv.Close()

	auth := mcpauth.NewKrewireAuthenticator(authSrv.URL)
	p, err := auth.Authenticate(context.Background(), mcpauth.Credential{APIKey: "kwp_test_unified_key"})
	if err != nil {
		t.Fatalf("Authenticate: %v", err)
	}
	if p.Email != "admin@krewire.com" || p.EffectiveTier() != license.TierPlatform {
		t.Fatalf("unexpected principal: %+v", p)
	}
	if _, err := auth.Authenticate(context.Background(), mcpauth.Credential{APIKey: "kwp_bad_key"}); err == nil {
		t.Fatal("expected invalid key to fail")
	}
}
