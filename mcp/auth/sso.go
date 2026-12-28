package auth

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"strings"
	"sync"
	"time"

	secauth "pkg.krewire.com/go/security/auth"
	"pkg.krewire.com/go/security/auth/sso"
	"pkg.krewire.com/go/security/license"
)

// ClaimMapper maps raw SSO attributes/claims to MCP tenant, RBAC roles,
// subscription tier, and feature flags.
type ClaimMapper struct {
	TenantClaim   string
	RolesClaim    string
	TierClaim     string
	FeaturesClaim string
	DefaultTenant string
	DefaultRoles  []string
	DefaultTier   string
}

func (m ClaimMapper) withDefaults() ClaimMapper {
	if m.TenantClaim == "" {
		m.TenantClaim = "tenant_id"
	}
	if m.RolesClaim == "" {
		m.RolesClaim = "roles"
	}
	if m.TierClaim == "" {
		m.TierClaim = "tier"
	}
	if m.FeaturesClaim == "" {
		m.FeaturesClaim = "features"
	}
	if m.DefaultTier == "" {
		m.DefaultTier = license.TierFree
	}
	if len(m.DefaultRoles) == 0 {
		m.DefaultRoles = []string{"viewer"}
	}
	return m
}

// MapClaims projects an SSOUser into an MCP Principal.
func (m ClaimMapper) MapSSOUser(user *sso.SSOUser, method AuthMethod) *Principal {
	cfg := m.withDefaults()
	tenantID := cfg.DefaultTenant
	roles := append([]string(nil), cfg.DefaultRoles...)
	tier := cfg.DefaultTier
	var features []string

	if user.RawClaims != nil {
		if t, ok := user.RawClaims[cfg.TenantClaim].(string); ok && t != "" {
			tenantID = t
		}
		if r := stringSliceClaim(user.RawClaims[cfg.RolesClaim]); len(r) > 0 {
			roles = r
		}
		if tr, ok := user.RawClaims[cfg.TierClaim].(string); ok && tr != "" {
			tier = strings.ToLower(strings.TrimSpace(tr))
		}
		if f := stringSliceClaim(user.RawClaims[cfg.FeaturesClaim]); len(f) > 0 {
			features = f
		}
	}

	return &Principal{
		UserID:   user.ID,
		Email:    user.Email,
		Name:     user.Name,
		TenantID: tenantID,
		Roles:    roles,
		Tier:     tier,
		Features: features,
		Method:   method,
		Provider: user.Provider,
		Claims:   user.RawClaims,
	}
}

// MapSAMLUser projects a verified SAMLUser into an MCP Principal.
func (m ClaimMapper) MapSAMLUser(user *sso.SAMLUser) *Principal {
	cfg := m.withDefaults()
	tenantID := cfg.DefaultTenant
	roles := append([]string(nil), cfg.DefaultRoles...)
	tier := cfg.DefaultTier
	var features []string

	if vals := user.Attributes[cfg.TenantClaim]; len(vals) > 0 && vals[0] != "" {
		tenantID = vals[0]
	}
	if vals := user.Attributes[cfg.RolesClaim]; len(vals) > 0 {
		roles = append([]string(nil), vals...)
	}
	if vals := user.Attributes[cfg.TierClaim]; len(vals) > 0 && vals[0] != "" {
		tier = strings.ToLower(strings.TrimSpace(vals[0]))
	}
	if vals := user.Attributes[cfg.FeaturesClaim]; len(vals) > 0 {
		features = append([]string(nil), vals...)
	}

	name := strings.TrimSpace(user.FirstName + " " + user.LastName)
	if name == "" {
		name = user.Email
	}
	userID := user.NameID
	if userID == "" {
		userID = user.Email
	}

	raw := make(map[string]any, len(user.Attributes))
	for k, v := range user.Attributes {
		raw[k] = v
	}

	return &Principal{
		UserID:   userID,
		Email:    user.Email,
		Name:     name,
		TenantID: tenantID,
		Roles:    roles,
		Tier:     tier,
		Features: features,
		Method:   MethodSAML,
		Provider: "saml",
		Claims:   raw,
	}
}

// OIDCAuthenticator verifies OIDC ID tokens directly as Bearer credentials.
type OIDCAuthenticator struct {
	Provider *sso.OIDCProvider
	Mapper   ClaimMapper
}

// Authenticate implements Authenticator by verifying an OIDC ID token via JWKS.
func (a *OIDCAuthenticator) Authenticate(ctx context.Context, cred Credential) (*Principal, error) {
	if cred.BearerToken == "" || strings.Count(cred.BearerToken, ".") != 2 {
		return nil, ErrUnauthenticated
	}
	if a.Provider == nil {
		return nil, fmt.Errorf("%w: oidc provider not configured", ErrInvalidCredential)
	}
	claims, err := a.Provider.VerifyIDToken(ctx, cred.BearerToken, "")
	if err != nil {
		return nil, fmt.Errorf("%w: %v", ErrInvalidCredential, err)
	}
	p := a.Mapper.MapSSOUser(claims.SSOUser(a.Provider.Name()), MethodOIDC)
	p.ExpiresAt = claims.ExpiresAt
	return p, nil
}

// SessionIssuer mints signed MCP Bearer JWTs from an authenticated Principal.
type SessionIssuer struct {
	Secret   []byte
	Issuer   string
	Audience string
	TTL      time.Duration
}

// Issue produces a signed HS256 JWT encoding the Principal's identity, tenant,
// RBAC roles, and subscription tier.
func (i *SessionIssuer) Issue(p *Principal) (string, time.Time, error) {
	if i == nil || len(i.Secret) == 0 {
		return "", time.Time{}, errors.New("mcp/auth: session issuer secret not configured")
	}
	ttl := i.TTL
	if ttl <= 0 {
		ttl = 1 * time.Hour
	}
	exp := time.Now().Add(ttl)
	claims := secauth.DefaultClaims(p.UserID, ttl)
	if i.Issuer != "" {
		claims["iss"] = i.Issuer
	}
	if i.Audience != "" {
		claims["aud"] = i.Audience
	}
	if p.TenantID != "" {
		claims["tenant_id"] = p.TenantID
	}
	if p.Email != "" {
		claims["email"] = p.Email
	}
	if p.Name != "" {
		claims["name"] = p.Name
	}
	if len(p.Roles) > 0 {
		claims["roles"] = p.Roles
	}
	claims["tier"] = p.EffectiveTier()
	if len(p.Features) > 0 {
		claims["features"] = p.Features
	}
	claims["auth_method"] = string(p.Method)
	if p.Provider != "" {
		claims["provider"] = p.Provider
	}

	tok, err := secauth.SignJWT(i.Secret, claims)
	if err != nil {
		return "", time.Time{}, err
	}
	return tok, exp, nil
}

type pendingOIDCState struct {
	nonce     string
	verifier  string
	expiresAt time.Time
}

// OIDCSSOHandler provides /login and /callback HTTP endpoints for OIDC
// Authorization Code + PKCE flows, issuing MCP session JWTs on completion.
type OIDCSSOHandler struct {
	Provider   sso.Provider
	IDVerifier *sso.OIDCProvider // optional; when set, verifies id_token signatures
	Mapper     ClaimMapper
	Issuer     *SessionIssuer
	StateTTL   time.Duration

	mu     sync.Mutex
	states map[string]pendingOIDCState
}

// NewOIDCSSOHandler constructs an OIDC SSO HTTP handler.
func NewOIDCSSOHandler(provider sso.Provider, issuer *SessionIssuer, mapper ClaimMapper) *OIDCSSOHandler {
	var idVerifier *sso.OIDCProvider
	if op, ok := provider.(*sso.OIDCProvider); ok {
		idVerifier = op
	}
	return &OIDCSSOHandler{
		Provider:   provider,
		IDVerifier: idVerifier,
		Mapper:     mapper,
		Issuer:     issuer,
		StateTTL:   10 * time.Minute,
		states:     make(map[string]pendingOIDCState),
	}
}

// HandleLogin initiates the OIDC authorization code flow with PKCE and nonce.
func (h *OIDCSSOHandler) HandleLogin(w http.ResponseWriter, r *http.Request) {
	if h.Provider == nil {
		http.Error(w, "oidc provider not configured", http.StatusServiceUnavailable)
		return
	}
	state, err := randomHex(16)
	if err != nil {
		http.Error(w, "failed to generate state", http.StatusInternalServerError)
		return
	}
	nonce, err := sso.GenerateNonce()
	if err != nil {
		http.Error(w, "failed to generate nonce", http.StatusInternalServerError)
		return
	}
	verifier, challenge, err := sso.GeneratePKCE()
	if err != nil {
		http.Error(w, "failed to generate pkce", http.StatusInternalServerError)
		return
	}

	ttl := h.StateTTL
	if ttl <= 0 {
		ttl = 10 * time.Minute
	}
	now := time.Now()

	h.mu.Lock()
	for k, v := range h.states {
		if now.After(v.expiresAt) {
			delete(h.states, k)
		}
	}
	h.states[state] = pendingOIDCState{
		nonce:     nonce,
		verifier:  verifier,
		expiresAt: now.Add(ttl),
	}
	h.mu.Unlock()

	authURL := h.Provider.AuthCodeURL(
		state,
		sso.WithPKCE(challenge, "S256"),
		sso.WithNonce(nonce),
	)
	http.Redirect(w, r, authURL, http.StatusFound)
}

// HandleCallback completes the OIDC code exchange and returns an MCP JWT.
func (h *OIDCSSOHandler) HandleCallback(w http.ResponseWriter, r *http.Request) {
	if h.Provider == nil || h.Issuer == nil {
		http.Error(w, "oidc sso not configured", http.StatusServiceUnavailable)
		return
	}
	state := r.URL.Query().Get("state")
	code := r.URL.Query().Get("code")
	if state == "" || code == "" {
		http.Error(w, "missing state or code", http.StatusBadRequest)
		return
	}

	h.mu.Lock()
	pending, ok := h.states[state]
	delete(h.states, state)
	h.mu.Unlock()

	if !ok || time.Now().After(pending.expiresAt) {
		http.Error(w, "invalid or expired state", http.StatusUnauthorized)
		return
	}

	tokResp, err := h.Provider.Exchange(r.Context(), code)
	if err != nil {
		http.Error(w, "token exchange failed", http.StatusBadGateway)
		return
	}

	var ssoUser *sso.SSOUser
	if tokResp.IDToken != "" && h.IDVerifier != nil {
		claims, err := h.IDVerifier.VerifyIDToken(r.Context(), tokResp.IDToken, pending.nonce)
		if err != nil {
			http.Error(w, "id token verification failed", http.StatusUnauthorized)
			return
		}
		ssoUser = claims.SSOUser(h.Provider.Name())
	} else {
		ssoUser, err = h.Provider.UserInfo(r.Context(), tokResp.AccessToken)
		if err != nil {
			http.Error(w, "userinfo lookup failed", http.StatusBadGateway)
			return
		}
	}

	principal := h.Mapper.MapSSOUser(ssoUser, MethodOIDC)
	writeIssuedToken(w, h.Issuer, principal)
}

// SAMLSSOHandler provides /metadata and /acs HTTP endpoints for SAML 2.0 SSO.
type SAMLSSOHandler struct {
	Config      sso.SAMLConfig
	Mapper      ClaimMapper
	Issuer      *SessionIssuer
	ReplayCache sso.ReplayStore
}

// NewSAMLSSOHandler constructs a SAML 2.0 SSO HTTP handler with replay protection.
func NewSAMLSSOHandler(cfg sso.SAMLConfig, issuer *SessionIssuer, mapper ClaimMapper) *SAMLSSOHandler {
	replay := cfg.ReplayStore
	if replay == nil {
		replay = sso.NewSAMLReplayCache()
		cfg.ReplayStore = replay
	}
	return &SAMLSSOHandler{
		Config:      cfg,
		Mapper:      mapper,
		Issuer:      issuer,
		ReplayCache: replay,
	}
}

// HandleMetadata serves the SAML 2.0 Service Provider metadata XML.
func (h *SAMLSSOHandler) HandleMetadata(w http.ResponseWriter, _ *http.Request) {
	w.Header().Set("Content-Type", "application/samlmetadata+xml; charset=utf-8")
	w.WriteHeader(http.StatusOK)
	_, _ = w.Write([]byte(sso.GenerateSPMetadata(h.Config)))
}

// HandleACS validates a SAMLResponse POST assertion and returns an MCP JWT.
func (h *SAMLSSOHandler) HandleACS(w http.ResponseWriter, r *http.Request) {
	if h.Issuer == nil {
		http.Error(w, "saml sso issuer not configured", http.StatusServiceUnavailable)
		return
	}
	if r.Method != http.MethodPost {
		http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
		return
	}
	if err := r.ParseForm(); err != nil {
		http.Error(w, "invalid form body", http.StatusBadRequest)
		return
	}
	samlResponse := r.FormValue("SAMLResponse")
	if samlResponse == "" {
		http.Error(w, "missing SAMLResponse", http.StatusBadRequest)
		return
	}

	cfg := h.Config
	if cfg.ReplayStore == nil && h.ReplayCache != nil {
		cfg.ReplayStore = h.ReplayCache
	}
	requestID := r.FormValue("RelayState")
	user, err := sso.ParseSAMLResponseForRequest(samlResponse, cfg, requestID)
	if err != nil {
		http.Error(w, "invalid saml assertion", http.StatusUnauthorized)
		return
	}

	principal := h.Mapper.MapSAMLUser(user)
	writeIssuedToken(w, h.Issuer, principal)
}

func writeIssuedToken(w http.ResponseWriter, issuer *SessionIssuer, p *Principal) {
	jwtTok, exp, err := issuer.Issue(p)
	if err != nil {
		http.Error(w, "failed to issue mcp session token", http.StatusInternalServerError)
		return
	}
	p.ExpiresAt = exp
	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(map[string]any{
		"access_token": jwtTok,
		"token_type":   "Bearer",
		"expires_in":   int64(time.Until(exp).Seconds()),
		"principal":    p,
	})
}

func randomHex(nBytes int) (string, error) {
	b := make([]byte, nBytes)
	if _, err := rand.Read(b); err != nil {
		return "", err
	}
	return hex.EncodeToString(b), nil
}
