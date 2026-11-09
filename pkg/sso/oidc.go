package sso

import (
	"context"
	"crypto"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
	"sync"
	"time"

	"github.com/krewire/krewire/pkg/errs"
)

// OIDCConfig contains endpoints and credentials for an OpenID Connect provider.
type OIDCConfig struct {
	Name         string
	ClientID     string
	ClientSecret string
	AuthURL      string
	TokenURL     string
	UserInfoURL  string
	RedirectURL  string
	Scopes       []string
	HTTPClient   *http.Client
	// Issuer is the provider's exact "iss" value. VerifyIDToken requires it.
	Issuer string
	// JWKSURL is the provider's key set. When empty, VerifyIDToken reads
	// jwks_uri from Issuer's /.well-known/openid-configuration.
	JWKSURL string
	// ClockSkew tolerated when checking exp, iat and nbf (default 2 minutes).
	ClockSkew time.Duration
}

// OIDCProvider implements Provider for OAuth2/OIDC.
type OIDCProvider struct {
	cfg    OIDCConfig
	client *http.Client

	jwksMu      sync.Mutex
	jwks        map[string]crypto.PublicKey
	jwksFetched time.Time
}

// NewOIDCProvider creates an OIDC provider.
func NewOIDCProvider(cfg OIDCConfig) (*OIDCProvider, error) {
	if cfg.ClientID == "" {
		return nil, errs.UsageError("sso: client_id is required")
	}
	if cfg.AuthURL == "" || cfg.TokenURL == "" {
		return nil, errs.UsageError("sso: auth_url and token_url are required")
	}

	client := cfg.HTTPClient
	if client == nil {
		client = &http.Client{Timeout: 30 * time.Second}
	}

	if len(cfg.Scopes) == 0 {
		cfg.Scopes = []string{"openid", "email", "profile"}
	}

	return &OIDCProvider{
		cfg:    cfg,
		client: client,
	}, nil
}

func (p *OIDCProvider) Name() string {
	if p.cfg.Name != "" {
		return p.cfg.Name
	}
	return "oidc"
}

// AuthCodeURL constructs the authorization redirect URL with state and parameters.
func (p *OIDCProvider) AuthCodeURL(state string, opts ...AuthCodeOption) string {
	params := map[string]string{
		"response_type": "code",
		"client_id":     p.cfg.ClientID,
		"redirect_uri":  p.cfg.RedirectURL,
		"scope":         strings.Join(p.cfg.Scopes, " "),
		"state":         state,
	}

	for _, opt := range opts {
		opt(params)
	}

	v := url.Values{}
	for k, val := range params {
		v.Set(k, val)
	}

	sep := "?"
	if strings.Contains(p.cfg.AuthURL, "?") {
		sep = "&"
	}
	return p.cfg.AuthURL + sep + v.Encode()
}

// Exchange swaps an authorization code for an access token.
func (p *OIDCProvider) Exchange(ctx context.Context, code string) (*TokenResponse, error) {
	data := url.Values{}
	data.Set("grant_type", "authorization_code")
	data.Set("code", code)
	data.Set("redirect_uri", p.cfg.RedirectURL)
	data.Set("client_id", p.cfg.ClientID)
	if p.cfg.ClientSecret != "" {
		data.Set("client_secret", p.cfg.ClientSecret)
	}

	req, err := http.NewRequestWithContext(ctx, http.MethodPost, p.cfg.TokenURL, strings.NewReader(data.Encode()))
	if err != nil {
		return nil, err
	}
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	req.Header.Set("Accept", "application/json")

	res, err := p.client.Do(req)
	if err != nil {
		return nil, errs.FailureError(fmt.Sprintf("sso: token exchange failed: %v", err))
	}
	defer res.Body.Close()

	bodyBytes, err := io.ReadAll(res.Body)
	if err != nil {
		return nil, err
	}

	if res.StatusCode < 200 || res.StatusCode >= 300 {
		return nil, errs.FailureError(fmt.Sprintf("sso: token endpoint error (%d): %s", res.StatusCode, string(bodyBytes)))
	}

	var tokenRes TokenResponse
	if err := json.Unmarshal(bodyBytes, &tokenRes); err != nil {
		return nil, errs.FailureError(fmt.Sprintf("sso: decode token response: %v", err))
	}

	return &tokenRes, nil
}

// UserInfo fetches and unmarshals user profile data from the provider's UserInfo endpoint.
func (p *OIDCProvider) UserInfo(ctx context.Context, accessToken string) (*SSOUser, error) {
	if p.cfg.UserInfoURL == "" {
		return nil, errs.UsageError("sso: user_info_url not configured for provider")
	}

	req, err := http.NewRequestWithContext(ctx, http.MethodGet, p.cfg.UserInfoURL, nil)
	if err != nil {
		return nil, err
	}

	req.Header.Set("Authorization", "Bearer "+accessToken)
	req.Header.Set("Accept", "application/json")

	res, err := p.client.Do(req)
	if err != nil {
		return nil, errs.FailureError(fmt.Sprintf("sso: userinfo request failed: %v", err))
	}
	defer res.Body.Close()

	bodyBytes, err := io.ReadAll(res.Body)
	if err != nil {
		return nil, err
	}

	if res.StatusCode < 200 || res.StatusCode >= 300 {
		return nil, errs.FailureError(fmt.Sprintf("sso: userinfo endpoint error (%d): %s", res.StatusCode, string(bodyBytes)))
	}

	var claims map[string]interface{}
	if err := json.Unmarshal(bodyBytes, &claims); err != nil {
		return nil, err
	}

	sub, _ := claims["sub"].(string)
	if sub == "" {
		if id, ok := claims["id"].(string); ok {
			sub = id
		} else if idNum, ok := claims["id"].(float64); ok {
			sub = fmt.Sprintf("%.0f", idNum)
		}
	}

	email, _ := claims["email"].(string)
	name, _ := claims["name"].(string)
	picture, _ := claims["picture"].(string)
	if picture == "" {
		picture, _ = claims["avatar_url"].(string)
	}

	return &SSOUser{
		ID:        sub,
		Email:     email,
		Name:      name,
		Picture:   picture,
		Provider:  p.Name(),
		RawClaims: claims,
	}, nil
}

// ----------------------------------------------------------------------------
// Well-Known Pre-Configured Provider Presets
// ----------------------------------------------------------------------------

// GoogleProvider initializes Google Identity OIDC.
func GoogleProvider(clientID, clientSecret, redirectURL string) (*OIDCProvider, error) {
	return NewOIDCProvider(OIDCConfig{
		Name:         "google",
		ClientID:     clientID,
		ClientSecret: clientSecret,
		AuthURL:      "https://accounts.google.com/o/oauth2/v2/auth",
		TokenURL:     "https://oauth2.googleapis.com/token",
		UserInfoURL:  "https://openidconnect.googleapis.com/v1/userinfo",
		RedirectURL:  redirectURL,
		Scopes:       []string{"openid", "email", "profile"},
		Issuer:       "https://accounts.google.com",
		JWKSURL:      "https://www.googleapis.com/oauth2/v3/certs",
	})
}

// GitHubProvider initializes GitHub OAuth2. GitHub is not an OpenID
// Provider and issues no ID tokens, so identity comes from UserInfo only.
func GitHubProvider(clientID, clientSecret, redirectURL string) (*OIDCProvider, error) {
	return NewOIDCProvider(OIDCConfig{
		Name:         "github",
		ClientID:     clientID,
		ClientSecret: clientSecret,
		AuthURL:      "https://github.com/login/oauth/authorize",
		TokenURL:     "https://github.com/login/oauth/access_token",
		UserInfoURL:  "https://api.github.com/user",
		RedirectURL:  redirectURL,
		Scopes:       []string{"read:user", "user:email"},
	})
}

// MicrosoftAzureProvider initializes Microsoft Entra ID (Azure AD) OIDC.
func MicrosoftAzureProvider(tenantID, clientID, clientSecret, redirectURL string) (*OIDCProvider, error) {
	if tenantID == "" {
		tenantID = "common"
	}
	base := fmt.Sprintf("https://login.microsoftonline.com/%s/oauth2/v2.0", tenantID)
	// A single-tenant app has a fixed issuer. The multi-tenant aliases
	// (common, organizations, consumers) issue tokens whose iss names the
	// user's tenant, so Issuer stays empty and VerifyIDToken refuses to run
	// until the caller pins one.
	var issuer, jwksURL string
	switch strings.ToLower(tenantID) {
	case "common", "organizations", "consumers":
	default:
		issuer = fmt.Sprintf("https://login.microsoftonline.com/%s/v2.0", tenantID)
		jwksURL = fmt.Sprintf("https://login.microsoftonline.com/%s/discovery/v2.0/keys", tenantID)
	}
	return NewOIDCProvider(OIDCConfig{
		Issuer:       issuer,
		JWKSURL:      jwksURL,
		Name:         "azure",
		ClientID:     clientID,
		ClientSecret: clientSecret,
		AuthURL:      base + "/authorize",
		TokenURL:     base + "/token",
		UserInfoURL:  "https://graph.microsoft.com/oidc/userinfo",
		RedirectURL:  redirectURL,
		Scopes:       []string{"openid", "email", "profile"},
	})
}

// ----------------------------------------------------------------------------
// RFC 7636 PKCE Helper
// ----------------------------------------------------------------------------

// GeneratePKCE creates a high-entropy code_verifier and its S256 code_challenge.
func GeneratePKCE() (verifier, challenge string, err error) {
	b := make([]byte, 32)
	if _, err := rand.Read(b); err != nil {
		return "", "", err
	}
	verifier = base64.RawURLEncoding.EncodeToString(b)
	h := sha256.Sum256([]byte(verifier))
	challenge = base64.RawURLEncoding.EncodeToString(h[:])
	return verifier, challenge, nil
}
