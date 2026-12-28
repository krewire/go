// Package auth provides authentication, SSO (OIDC and SAML 2.0), API key/PAT
// verification, and license-tier resolution for Krewire MCP servers.
package auth

import (
	"context"
	"net/http"
	"strings"
	"time"

	"pkg.krewire.com/go/security/license"
)

// AuthMethod identifies how a Principal was authenticated.
type AuthMethod string

const (
	MethodJWT       AuthMethod = "jwt"
	MethodPAT       AuthMethod = "pat"
	MethodOIDC      AuthMethod = "oidc"
	MethodSAML      AuthMethod = "saml"
	MethodAnonymous AuthMethod = "anonymous"
)

// Principal represents an authenticated MCP caller with identity, tenant,
// RBAC roles, and active subscription/license tier.
type Principal struct {
	UserID    string          `json:"user_id"`
	Email     string          `json:"email,omitempty"`
	Name      string          `json:"name,omitempty"`
	TenantID  string          `json:"tenant_id"`
	Roles     []string        `json:"roles"`
	Tier      string          `json:"tier"`
	Features  []string        `json:"features,omitempty"`
	Posture   license.Posture `json:"posture,omitempty"`
	Method    AuthMethod      `json:"method"`
	Provider  string          `json:"provider,omitempty"`
	TokenID   string          `json:"token_id,omitempty"`
	ExpiresAt time.Time       `json:"expires_at,omitempty"`
	Claims    map[string]any  `json:"claims,omitempty"`
}

// EffectiveTier returns the normalized license tier for the principal,
// defaulting to license.TierFree when unset.
func (p *Principal) EffectiveTier() string {
	if p == nil {
		return license.TierFree
	}
	if p.Posture.Licensed && !p.Posture.Expired && p.Posture.Tier != "" {
		return strings.ToLower(strings.TrimSpace(p.Posture.Tier))
	}
	if t := strings.ToLower(strings.TrimSpace(p.Tier)); t != "" {
		return t
	}
	return license.TierFree
}

// EffectivePosture returns a license.Posture reflecting the principal's tier
// and feature entitlements.
func (p *Principal) EffectivePosture() license.Posture {
	if p == nil {
		return license.Posture{Tier: license.TierFree}
	}
	if p.Posture.Tier != "" || p.Posture.Licensed {
		return p.Posture
	}
	tier := p.EffectiveTier()
	return license.Posture{
		Licensed: tier != license.TierFree,
		Tier:     tier,
		Subject:  p.TenantID,
		Features: p.Features,
	}
}

type principalCtxKey struct{}

// WithPrincipal stores the authenticated Principal in ctx.
func WithPrincipal(ctx context.Context, p *Principal) context.Context {
	return context.WithValue(ctx, principalCtxKey{}, p)
}

// PrincipalFromContext extracts the authenticated Principal from ctx, or nil.
func PrincipalFromContext(ctx context.Context) *Principal {
	p, _ := ctx.Value(principalCtxKey{}).(*Principal)
	return p
}

// Credential holds raw authentication material extracted from an HTTP request
// or RPC metadata.
type Credential struct {
	BearerToken string
	APIKey      string
	RawRequest  *http.Request
}

// ExtractCredential reads Bearer token and X-API-Key headers from r.
func ExtractCredential(r *http.Request) Credential {
	var cred Credential
	cred.RawRequest = r
	if r == nil {
		return cred
	}
	authHdr := strings.TrimSpace(r.Header.Get("Authorization"))
	if len(authHdr) > 7 && strings.EqualFold(authHdr[:7], "Bearer ") {
		cred.BearerToken = strings.TrimSpace(authHdr[7:])
	}
	if apiKey := strings.TrimSpace(r.Header.Get("X-API-Key")); apiKey != "" {
		cred.APIKey = apiKey
	}
	return cred
}

// Authenticator validates a Credential and returns the authenticated Principal.
type Authenticator interface {
	Authenticate(ctx context.Context, cred Credential) (*Principal, error)
}

// AuthenticatorFunc adapts a function to Authenticator.
type AuthenticatorFunc func(ctx context.Context, cred Credential) (*Principal, error)

// Authenticate implements Authenticator.
func (f AuthenticatorFunc) Authenticate(ctx context.Context, cred Credential) (*Principal, error) {
	return f(ctx, cred)
}
