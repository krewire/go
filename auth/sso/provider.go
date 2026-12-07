package sso

import (
	"context"
)

// SSOUser represents identity claims retrieved from an external SSO provider.
type SSOUser struct {
	ID        string                 `json:"id"`
	Email     string                 `json:"email"`
	Name      string                 `json:"name"`
	Picture   string                 `json:"picture,omitempty"`
	Provider  string                 `json:"provider"`
	RawClaims map[string]interface{} `json:"raw_claims,omitempty"`
}

// TokenResponse represents OAuth2 / OIDC token exchange output.
type TokenResponse struct {
	AccessToken  string `json:"access_token"`
	TokenType    string `json:"token_type"`
	RefreshToken string `json:"refresh_token,omitempty"`
	ExpiresIn    int64  `json:"expires_in"`
	IDToken      string `json:"id_token,omitempty"`
}

// AuthCodeOption configures authorization request parameters (e.g. PKCE).
type AuthCodeOption func(map[string]string)

// WithPKCE attaches code_challenge and code_challenge_method.
func WithPKCE(challenge, method string) AuthCodeOption {
	return func(params map[string]string) {
		params["code_challenge"] = challenge
		params["code_challenge_method"] = method
	}
}

// WithScope overrides or appends scopes to the authorization request.
func WithScope(scope string) AuthCodeOption {
	return func(params map[string]string) {
		params["scope"] = scope
	}
}

// Provider defines the interface implemented by OAuth2 and OIDC Identity Providers.
type Provider interface {
	Name() string
	AuthCodeURL(state string, opts ...AuthCodeOption) string
	Exchange(ctx context.Context, code string) (*TokenResponse, error)
	UserInfo(ctx context.Context, accessToken string) (*SSOUser, error)
}
