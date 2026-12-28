package auth

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	secauth "pkg.krewire.com/go/security/auth"
	"pkg.krewire.com/go/security/auth/identity"
	"pkg.krewire.com/go/security/license"
)

var (
	// ErrUnauthenticated indicates no valid credentials were provided.
	ErrUnauthenticated = errors.New("mcp/auth: unauthenticated")
	// ErrInvalidCredential indicates the presented token or key is malformed,
	// expired, or revoked.
	ErrInvalidCredential = errors.New("mcp/auth: invalid credential")
)

// TierResolver resolves the active license tier and feature entitlements for
// an authenticated principal (for example, from a tenant billing store or
// signed license key).
type TierResolver interface {
	ResolveTier(ctx context.Context, p *Principal) (license.Posture, error)
}

// TierResolverFunc adapts a function to TierResolver.
type TierResolverFunc func(ctx context.Context, p *Principal) (license.Posture, error)

// ResolveTier implements TierResolver.
func (f TierResolverFunc) ResolveTier(ctx context.Context, p *Principal) (license.Posture, error) {
	return f(ctx, p)
}

// StaticLicenseTierResolver applies a fixed license.Posture (or falls back to
// claims/free tier if unlicensed).
type StaticLicenseTierResolver struct {
	Posture license.Posture
}

// ResolveTier implements TierResolver.
func (r StaticLicenseTierResolver) ResolveTier(_ context.Context, _ *Principal) (license.Posture, error) {
	return r.Posture, nil
}

// JWTAuthenticator verifies HS256 JWTs issued by Krewire Auth or an MCP SSO
// gateway using pkg.krewire.com/go/security/auth.ParseJWT.
type JWTAuthenticator struct {
	Secret      []byte
	ParseOpts   []secauth.ParseOption
	Issuer      string
	Audience    string
	DefaultTier string
}

// Authenticate implements Authenticator for Bearer JWTs.
func (a *JWTAuthenticator) Authenticate(_ context.Context, cred Credential) (*Principal, error) {
	token := cred.BearerToken
	if token == "" || strings.Count(token, ".") != 2 {
		return nil, ErrUnauthenticated
	}
	if len(a.Secret) == 0 {
		return nil, fmt.Errorf("%w: jwt secret not configured", ErrInvalidCredential)
	}

	claims, err := secauth.ParseJWT(a.Secret, token, a.ParseOpts...)
	if err != nil {
		return nil, fmt.Errorf("%w: %v", ErrInvalidCredential, err)
	}

	if a.Issuer != "" {
		if iss, _ := claims["iss"].(string); iss != a.Issuer {
			return nil, fmt.Errorf("%w: unexpected issuer", ErrInvalidCredential)
		}
	}
	if a.Audience != "" && !claimHasAudience(claims["aud"], a.Audience) {
		return nil, fmt.Errorf("%w: unexpected audience", ErrInvalidCredential)
	}

	sub, _ := claims["sub"].(string)
	if sub == "" {
		return nil, fmt.Errorf("%w: missing sub claim", ErrInvalidCredential)
	}

	tenantID, _ := claims["tenant_id"].(string)
	email, _ := claims["email"].(string)
	name, _ := claims["name"].(string)
	tier, _ := claims["tier"].(string)
	if tier == "" {
		tier = a.DefaultTier
	}
	if tier == "" {
		tier = license.TierFree
	}

	var exp time.Time
	if rawExp, ok := numericClaim(claims["exp"]); ok {
		exp = time.Unix(rawExp, 0)
	}

	return &Principal{
		UserID:    sub,
		Email:     email,
		Name:      name,
		TenantID:  tenantID,
		Roles:     stringSliceClaim(claims["roles"]),
		Tier:      strings.ToLower(strings.TrimSpace(tier)),
		Features:  stringSliceClaim(claims["features"]),
		Method:    MethodJWT,
		ExpiresAt: exp,
		Claims:    claims,
	}, nil
}

// PATAuthenticator verifies Krewire Personal Access Tokens (kwp_...) and API keys
// via pkg.krewire.com/go/security/auth/identity.TokenService.
type PATAuthenticator struct {
	Service     *identity.TokenService
	TierLookup  func(ctx context.Context, pat *identity.PersonalAccessToken) (string, []string)
	DefaultTier string
}

// Authenticate implements Authenticator for PATs / API keys.
func (a *PATAuthenticator) Authenticate(ctx context.Context, cred Credential) (*Principal, error) {
	raw := cred.APIKey
	if raw == "" && identity.IsPAT(cred.BearerToken) {
		raw = cred.BearerToken
	}
	if raw == "" || !identity.IsPAT(raw) {
		return nil, ErrUnauthenticated
	}
	if a.Service == nil {
		return nil, fmt.Errorf("%w: pat service not configured", ErrInvalidCredential)
	}

	pat, err := a.Service.Authenticate(ctx, raw)
	if err != nil {
		return nil, fmt.Errorf("%w: %v", ErrInvalidCredential, err)
	}

	tier := a.DefaultTier
	var features []string
	if a.TierLookup != nil {
		t, f := a.TierLookup(ctx, pat)
		if t != "" {
			tier = t
		}
		features = f
	}
	if tier == "" {
		tier = license.TierFree
	}

	return &Principal{
		UserID:    pat.UserID,
		TenantID:  pat.TenantID,
		Roles:     append([]string(nil), pat.Roles...),
		Tier:      strings.ToLower(strings.TrimSpace(tier)),
		Features:  features,
		Method:    MethodPAT,
		TokenID:   pat.ID,
		ExpiresAt: pat.ExpiresAt,
	}, nil
}

// CompositeAuthenticator tries each configured Authenticator in order until one
// succeeds. If an Authenticator returns ErrUnauthenticated, it falls through to
// the next one; any other error aborts immediately as an invalid credential.
type CompositeAuthenticator struct {
	Authenticators []Authenticator
	TierResolver   TierResolver
}

// Authenticate implements Authenticator.
func (c *CompositeAuthenticator) Authenticate(ctx context.Context, cred Credential) (*Principal, error) {
	if cred.BearerToken == "" && cred.APIKey == "" {
		return nil, ErrUnauthenticated
	}

	var lastErr error
	for _, a := range c.Authenticators {
		if a == nil {
			continue
		}
		p, err := a.Authenticate(ctx, cred)
		if err == nil && p != nil {
			if c.TierResolver != nil {
				posture, terr := c.TierResolver.ResolveTier(ctx, p)
				if terr == nil && posture.Licensed && !posture.Expired {
					p.Posture = posture
					if posture.Tier != "" {
						p.Tier = posture.Tier
					}
					if len(posture.Features) > 0 {
						p.Features = mergeUnique(p.Features, posture.Features)
					}
				}
			}
			return p, nil
		}
		if errors.Is(err, ErrUnauthenticated) {
			continue
		}
		lastErr = err
	}
	if lastErr != nil {
		return nil, lastErr
	}
	return nil, ErrUnauthenticated
}

func claimHasAudience(raw any, expected string) bool {
	switch v := raw.(type) {
	case string:
		return v == expected
	case []string:
		for _, item := range v {
			if item == expected {
				return true
			}
		}
	case []any:
		for _, item := range v {
			if s, ok := item.(string); ok && s == expected {
				return true
			}
		}
	}
	return false
}

func stringSliceClaim(raw any) []string {
	switch v := raw.(type) {
	case []string:
		return append([]string(nil), v...)
	case []any:
		out := make([]string, 0, len(v))
		for _, item := range v {
			if s, ok := item.(string); ok && s != "" {
				out = append(out, s)
			}
		}
		return out
	case string:
		if v == "" {
			return nil
		}
		parts := strings.Split(v, ",")
		out := make([]string, 0, len(parts))
		for _, part := range parts {
			if s := strings.TrimSpace(part); s != "" {
				out = append(out, s)
			}
		}
		return out
	}
	return nil
}

func numericClaim(raw any) (int64, bool) {
	switch v := raw.(type) {
	case float64:
		return int64(v), true
	case int64:
		return v, true
	case int:
		return int64(v), true
	}
	return 0, false
}

func mergeUnique(a, b []string) []string {
	seen := make(map[string]struct{}, len(a)+len(b))
	out := make([]string, 0, len(a)+len(b))
	for _, s := range a {
		if _, ok := seen[s]; !ok {
			seen[s] = struct{}{}
			out = append(out, s)
		}
	}
	for _, s := range b {
		if _, ok := seen[s]; !ok {
			seen[s] = struct{}{}
			out = append(out, s)
		}
	}
	return out
}
