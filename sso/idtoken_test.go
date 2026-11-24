package sso

import (
	"context"
	"crypto"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/rsa"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"math/big"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

type testIdP struct {
	srv      *httptest.Server
	rsaKey   *rsa.PrivateKey
	ecKey    *ecdsa.PrivateKey
	rsaKid   string
	fetches  atomic.Int32
	keysJSON atomic.Value // []byte
}

func b64(b []byte) string { return base64.RawURLEncoding.EncodeToString(b) }

func newTestIdP(t *testing.T) *testIdP {
	t.Helper()
	rsaKey, err := rsa.GenerateKey(rand.Reader, 2048)
	if err != nil {
		t.Fatal(err)
	}
	ecKey, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	idp := &testIdP{rsaKey: rsaKey, ecKey: ecKey, rsaKid: "rsa-1"}
	idp.publish()
	mux := http.NewServeMux()
	mux.HandleFunc("/jwks", func(w http.ResponseWriter, _ *http.Request) {
		idp.fetches.Add(1)
		_, _ = w.Write(idp.keysJSON.Load().([]byte))
	})
	mux.HandleFunc("/.well-known/openid-configuration", func(w http.ResponseWriter, _ *http.Request) {
		_ = json.NewEncoder(w).Encode(map[string]string{"issuer": idp.srv.URL, "jwks_uri": idp.srv.URL + "/jwks"})
	})
	idp.srv = httptest.NewServer(mux)
	t.Cleanup(idp.srv.Close)
	return idp
}

func (idp *testIdP) publish() {
	ecPub, _ := idp.ecKey.PublicKey.Bytes() // 0x04 || X || Y
	keys := map[string]any{"keys": []map[string]string{
		{"kty": "RSA", "kid": idp.rsaKid, "use": "sig", "n": b64(idp.rsaKey.N.Bytes()), "e": b64(big.NewInt(int64(idp.rsaKey.E)).Bytes())},
		{"kty": "EC", "kid": "ec-1", "crv": "P-256", "x": b64(ecPub[1:33]), "y": b64(ecPub[33:])},
	}}
	b, _ := json.Marshal(keys)
	idp.keysJSON.Store(b)
}

func (idp *testIdP) provider(t *testing.T, discovery bool) *OIDCProvider {
	t.Helper()
	cfg := OIDCConfig{ClientID: "client-123", AuthURL: idp.srv.URL + "/auth", TokenURL: idp.srv.URL + "/token", Issuer: idp.srv.URL}
	if !discovery {
		cfg.JWKSURL = idp.srv.URL + "/jwks"
	}
	p, err := NewOIDCProvider(cfg)
	if err != nil {
		t.Fatal(err)
	}
	return p
}

func (idp *testIdP) claims() map[string]any {
	now := time.Now()
	return map[string]any{
		"iss": idp.srv.URL, "sub": "user-1", "aud": "client-123", "nonce": "n-0S6",
		"exp": now.Add(5 * time.Minute).Unix(), "iat": now.Unix(), "email": "u@example.com", "email_verified": true,
	}
}

func (idp *testIdP) sign(t *testing.T, alg, kid string, claims map[string]any) string {
	t.Helper()
	hdr, _ := json.Marshal(map[string]string{"alg": alg, "kid": kid, "typ": "JWT"})
	body, _ := json.Marshal(claims)
	input := b64(hdr) + "." + b64(body)
	digest := sha256.Sum256([]byte(input))
	var sig []byte
	var err error
	switch alg {
	case "RS256":
		sig, err = rsa.SignPKCS1v15(rand.Reader, idp.rsaKey, crypto.SHA256, digest[:])
	case "ES256":
		var r, s *big.Int
		r, s, err = ecdsa.Sign(rand.Reader, idp.ecKey, digest[:])
		sig = make([]byte, 64)
		r.FillBytes(sig[:32])
		s.FillBytes(sig[32:])
	default:
		sig = []byte("forged")
	}
	if err != nil {
		t.Fatal(err)
	}
	return input + "." + b64(sig)
}

func TestVerifyIDToken_ValidRSAAndEC(t *testing.T) {
	idp := newTestIdP(t)
	for _, discovery := range []bool{false, true} {
		p := idp.provider(t, discovery)
		c, err := p.VerifyIDToken(context.Background(), idp.sign(t, "RS256", "rsa-1", idp.claims()), "n-0S6")
		if err != nil {
			t.Fatalf("RS256 (discovery=%v): %v", discovery, err)
		}
		if c.Subject != "user-1" || c.Email != "u@example.com" || !c.EmailVerified {
			t.Fatalf("unexpected claims %+v", c)
		}
		if u := c.SSOUser("test"); u.ID != "user-1" || u.Provider != "test" {
			t.Fatalf("unexpected SSOUser %+v", u)
		}
		if _, err := p.VerifyIDToken(context.Background(), idp.sign(t, "ES256", "ec-1", idp.claims()), "n-0S6"); err != nil {
			t.Fatalf("ES256 (discovery=%v): %v", discovery, err)
		}
	}
}

func TestVerifyIDToken_Rejections(t *testing.T) {
	idp := newTestIdP(t)
	p := idp.provider(t, false)
	ctx := context.Background()

	mutate := func(f func(map[string]any)) map[string]any {
		c := idp.claims()
		f(c)
		return c
	}
	cases := map[string]struct {
		token string
		nonce string
	}{
		"wrong issuer":       {idp.sign(t, "RS256", "rsa-1", mutate(func(c map[string]any) { c["iss"] = "https://evil.example" })), "n-0S6"},
		"wrong audience":     {idp.sign(t, "RS256", "rsa-1", mutate(func(c map[string]any) { c["aud"] = "other-client" })), "n-0S6"},
		"multi aud no azp":   {idp.sign(t, "RS256", "rsa-1", mutate(func(c map[string]any) { c["aud"] = []string{"client-123", "x"} })), "n-0S6"},
		"foreign azp":        {idp.sign(t, "RS256", "rsa-1", mutate(func(c map[string]any) { c["azp"] = "x" })), "n-0S6"},
		"expired":            {idp.sign(t, "RS256", "rsa-1", mutate(func(c map[string]any) { c["exp"] = time.Now().Add(-time.Hour).Unix() })), "n-0S6"},
		"missing exp":        {idp.sign(t, "RS256", "rsa-1", mutate(func(c map[string]any) { delete(c, "exp") })), "n-0S6"},
		"future iat":         {idp.sign(t, "RS256", "rsa-1", mutate(func(c map[string]any) { c["iat"] = time.Now().Add(time.Hour).Unix() })), "n-0S6"},
		"not yet valid":      {idp.sign(t, "RS256", "rsa-1", mutate(func(c map[string]any) { c["nbf"] = time.Now().Add(time.Hour).Unix() })), "n-0S6"},
		"nonce mismatch":     {idp.sign(t, "RS256", "rsa-1", idp.claims()), "other"},
		"nonce not expected": {idp.sign(t, "RS256", "rsa-1", idp.claims()), ""},
		"alg none":           {idp.sign(t, "none", "rsa-1", idp.claims()), "n-0S6"},
		"alg HS256":          {idp.sign(t, "HS256", "rsa-1", idp.claims()), "n-0S6"},
		"unknown kid":        {idp.sign(t, "RS256", "nope", idp.claims()), "n-0S6"},
		"key type confusion": {idp.sign(t, "ES256", "rsa-1", idp.claims()), "n-0S6"},
		"malformed":          {"a.b", "n-0S6"},
	}
	for name, tc := range cases {
		if _, err := p.VerifyIDToken(ctx, tc.token, tc.nonce); err == nil {
			t.Errorf("%s: expected verification failure", name)
		}
	}

	// Tampered payload with the original signature.
	good := idp.sign(t, "RS256", "rsa-1", idp.claims())
	parts := strings.Split(good, ".")
	evil, _ := json.Marshal(mutate(func(c map[string]any) { c["sub"] = "admin" }))
	if _, err := p.VerifyIDToken(ctx, parts[0]+"."+b64(evil)+"."+parts[2], "n-0S6"); err == nil {
		t.Fatal("expected tampered payload to fail signature verification")
	}

	// Issuer must be configured.
	bare, _ := NewOIDCProvider(OIDCConfig{ClientID: "client-123", AuthURL: "x", TokenURL: "y", JWKSURL: idp.srv.URL + "/jwks"})
	if _, err := bare.VerifyIDToken(ctx, good, "n-0S6"); err == nil {
		t.Fatal("expected error without configured issuer")
	}
}

func TestVerifyIDToken_RefetchesOnKeyRotation(t *testing.T) {
	idp := newTestIdP(t)
	p := idp.provider(t, false)
	ctx := context.Background()
	if _, err := p.VerifyIDToken(ctx, idp.sign(t, "RS256", "rsa-1", idp.claims()), "n-0S6"); err != nil {
		t.Fatal(err)
	}
	if idp.fetches.Load() != 1 {
		t.Fatalf("expected one JWKS fetch, got %d", idp.fetches.Load())
	}

	// Rotate the RSA key under a new kid and age the cache past the refetch
	// floor; the unknown kid must trigger a refresh.
	newKey, _ := rsa.GenerateKey(rand.Reader, 2048)
	idp.rsaKey, idp.rsaKid = newKey, "rsa-2"
	idp.publish()
	p.jwksMu.Lock()
	p.jwksFetched = time.Now().Add(-2 * jwksMinRefresh)
	p.jwksMu.Unlock()
	if _, err := p.VerifyIDToken(ctx, idp.sign(t, "RS256", "rsa-2", idp.claims()), "n-0S6"); err != nil {
		t.Fatalf("rotated key: %v", err)
	}
	if idp.fetches.Load() != 2 {
		t.Fatalf("expected JWKS refetch on unknown kid, got %d fetches", idp.fetches.Load())
	}
}

func TestAuthCodeURLCarriesNonce(t *testing.T) {
	p, _ := NewOIDCProvider(OIDCConfig{ClientID: "c", AuthURL: "https://idp.example/auth", TokenURL: "https://idp.example/token"})
	nonce, err := GenerateNonce()
	if err != nil || len(nonce) < 32 {
		t.Fatalf("GenerateNonce: %q %v", nonce, err)
	}
	if u := p.AuthCodeURL("st", WithNonce(nonce)); !strings.Contains(u, "nonce="+nonce) {
		t.Fatalf("expected nonce in %s", u)
	}
}
