package auth

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"net/http"
	"strings"
	"sync"
	"time"

	"pkg.krewire.com/go/security/auth/identity"
	"pkg.krewire.com/go/security/auth/rbac"
	"pkg.krewire.com/go/security/license"
)

type cachedPrincipal struct {
	principal *Principal
	expiresAt time.Time
}

// KrewireAuthenticator verifies a unified KREWIRE_API_KEY (Personal Access
// Token) or Krewire Auth session token against Krewire Auth's /api/userinfo
// endpoint so one API key works across the entire Krewire ecosystem and its
// permissions stay centrally managed in Krewire Auth Account.
type KrewireAuthenticator struct {
	AuthURL    string
	HTTPClient *http.Client
	CacheTTL   time.Duration

	mu    sync.RWMutex
	cache map[string]cachedPrincipal
}

// NewKrewireAuthenticator creates a KrewireAuthenticator targeting authURL.
func NewKrewireAuthenticator(authURL string) *KrewireAuthenticator {
	return &KrewireAuthenticator{
		AuthURL:    strings.TrimRight(strings.TrimSpace(authURL), "/"),
		HTTPClient: &http.Client{Timeout: 5 * time.Second},
		CacheTTL:   15 * time.Second,
		cache:      make(map[string]cachedPrincipal),
	}
}

// Authenticate implements Authenticator by delegating token verification to
// Krewire Auth (/api/userinfo).
func (a *KrewireAuthenticator) Authenticate(ctx context.Context, cred Credential) (*Principal, error) {
	token := cred.APIKey
	if token == "" {
		token = cred.BearerToken
	}
	if token == "" {
		return nil, ErrUnauthenticated
	}
	// If it looks like a 3-segment JWT, let JWT/OIDC verifiers handle it unless
	// no other verifier claims it. Actually, Krewire Auth tokens are PATs (kwp_...)
	// or opaque session tokens; skip JWTs here so JWTAuthenticator handles them.
	if strings.Count(token, ".") == 2 {
		return nil, ErrUnauthenticated
	}
	if a.AuthURL == "" {
		return nil, fmt.Errorf("%w: krewire auth URL not configured", ErrInvalidCredential)
	}

	keyHash := hashCred(token)
	if p := a.fromCache(keyHash); p != nil {
		return p, nil
	}

	client := a.HTTPClient
	if client == nil {
		client = &http.Client{Timeout: 5 * time.Second}
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, a.AuthURL+"/api/userinfo", nil)
	if err != nil {
		return nil, fmt.Errorf("%w: %v", ErrInvalidCredential, err)
	}
	req.Header.Set("Authorization", "Bearer "+token)

	resp, err := client.Do(req)
	if err != nil {
		return nil, fmt.Errorf("%w: auth service unavailable: %v", ErrInvalidCredential, err)
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("%w: auth rejected credential (%d)", ErrInvalidCredential, resp.StatusCode)
	}

	var claims struct {
		Sub           string   `json:"sub"`
		Email         string   `json:"email"`
		Name          string   `json:"name"`
		TenantID      string   `json:"tenant_id"`
		Roles         []string `json:"roles"`
		PlatformRoles []string `json:"platform_roles"`
		Permissions   []string `json:"permissions"`
		Tier          string   `json:"tier"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&claims); err != nil {
		return nil, fmt.Errorf("%w: decode userinfo: %v", ErrInvalidCredential, err)
	}

	roles := mergeUnique(claims.Roles, claims.PlatformRoles)
	tier := strings.ToLower(strings.TrimSpace(claims.Tier))
	features := []string(nil)
	if tier == "" {
		tier = license.TierFree
		for _, r := range roles {
			if r == rbac.RoleSuperAdmin.Name {
				tier = license.TierPlatform
				features = []string{"*"}
				break
			}
		}
		if tier == license.TierFree {
			for _, perm := range claims.Permissions {
				if perm == "*:*" || perm == "*" {
					tier = license.TierPlatform
					features = []string{"*"}
					break
				}
			}
		}
	}

	method := MethodJWT
	if identity.IsPAT(token) {
		method = MethodPAT
	}
	userID := claims.Sub
	if userID == "" {
		userID = claims.Email
	}

	p := &Principal{
		UserID:   userID,
		Email:    claims.Email,
		Name:     claims.Name,
		TenantID: claims.TenantID,
		Roles:    roles,
		Tier:     tier,
		Features: features,
		Method:   method,
		Provider: "krewire-auth",
		Claims: map[string]any{
			"permissions": claims.Permissions,
		},
	}

	a.putCache(keyHash, p)
	return p, nil
}

func (a *KrewireAuthenticator) fromCache(keyHash string) *Principal {
	if a.CacheTTL <= 0 {
		return nil
	}
	a.mu.RLock()
	entry, ok := a.cache[keyHash]
	a.mu.RUnlock()
	if !ok || time.Now().After(entry.expiresAt) {
		return nil
	}
	cp := *entry.principal
	cp.Roles = append([]string(nil), entry.principal.Roles...)
	cp.Features = append([]string(nil), entry.principal.Features...)
	return &cp
}

func (a *KrewireAuthenticator) putCache(keyHash string, p *Principal) {
	if a.CacheTTL <= 0 {
		return
	}
	a.mu.Lock()
	defer a.mu.Unlock()
	if a.cache == nil {
		a.cache = make(map[string]cachedPrincipal)
	}
	if len(a.cache) > 1024 {
		now := time.Now()
		for k, v := range a.cache {
			if now.After(v.expiresAt) {
				delete(a.cache, k)
			}
		}
	}
	a.cache[keyHash] = cachedPrincipal{
		principal: p,
		expiresAt: time.Now().Add(a.CacheTTL),
	}
}

func hashCred(token string) string {
	sum := sha256.Sum256([]byte(token))
	return hex.EncodeToString(sum[:])
}
