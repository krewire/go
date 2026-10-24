package sso_test

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/krewire/auth/pkg/sso"
)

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

	sampleXML := `<Response xmlns="urn:oasis:names:tc:SAML:2.0:protocol">
  <Assertion xmlns="urn:oasis:names:tc:SAML:2.0:assertion">
    <Subject>
      <NameID>budi@perusahaan.co.id</NameID>
    </Subject>
    <AttributeStatement>
      <Attribute Name="email">
        <AttributeValue>budi@perusahaan.co.id</AttributeValue>
      </Attribute>
      <Attribute Name="givenName">
        <AttributeValue>Budi</AttributeValue>
      </Attribute>
      <Attribute Name="surname">
        <AttributeValue>Pratama</AttributeValue>
      </Attribute>
    </AttributeStatement>
  </Assertion>
</Response>`

	b64 := base64.StdEncoding.EncodeToString([]byte(sampleXML))
	samlUser, err := sso.ParseSAMLResponse(b64)
	if err != nil {
		t.Fatalf("ParseSAMLResponse failed: %v", err)
	}

	if samlUser.Email != "budi@perusahaan.co.id" || samlUser.FirstName != "Budi" || samlUser.LastName != "Pratama" {
		t.Errorf("unexpected parsed SAML user: %+v", samlUser)
	}
}
