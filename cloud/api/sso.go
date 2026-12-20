package api

import (
	"crypto/rand"
	"encoding/hex"
	"fmt"
	"net/http"
	"strings"
	"sync"
	"time"

	"pkg.krewire.com/go/security/auth/identity"
)

type ssoStateTracker struct {
	mu     sync.Mutex
	states map[string]time.Time
}

func newSSOStateTracker() *ssoStateTracker {
	return &ssoStateTracker{
		states: make(map[string]time.Time),
	}
}

func (t *ssoStateTracker) generate() string {
	t.mu.Lock()
	defer t.mu.Unlock()

	// Prune old states
	now := time.Now()
	for k, exp := range t.states {
		if now.After(exp) {
			delete(t.states, k)
		}
	}

	b := make([]byte, 16)
	_, _ = rand.Read(b)
	state := hex.EncodeToString(b)
	t.states[state] = now.Add(10 * time.Minute)
	return state
}

func (t *ssoStateTracker) validate(state string) bool {
	t.mu.Lock()
	defer t.mu.Unlock()

	exp, ok := t.states[state]
	if !ok {
		return false
	}
	delete(t.states, state)
	return time.Now().Before(exp)
}

// handleSSORedirect initiates the OAuth2/OIDC redirect to Google, GitHub, or generic OIDC.
func (s *Server) handleSSORedirect(w http.ResponseWriter, r *http.Request) {
	providerName := r.PathValue("provider")
	if providerName == "" {
		parts := strings.Split(r.URL.Path, "/")
		if len(parts) >= 4 {
			providerName = parts[3]
		}
	}

	s.ssoMu.RLock()
	provider, exists := s.ssoProviders[providerName]
	s.ssoMu.RUnlock()

	if !exists {
		writeJSON(w, http.StatusNotFound, map[string]string{
			"error": fmt.Sprintf("SSO provider %q not configured", providerName),
		})
		return
	}

	state := s.ssoStates.generate()
	authURL := provider.AuthCodeURL(state)
	http.Redirect(w, r, authURL, http.StatusFound)
}

// handleSSOCallback handles the identity provider callback.
func (s *Server) handleSSOCallback(w http.ResponseWriter, r *http.Request) {
	providerName := r.PathValue("provider")
	if providerName == "" {
		parts := strings.Split(r.URL.Path, "/")
		for i, part := range parts {
			if part == "sso" && i+1 < len(parts) {
				providerName = parts[i+1]
				break
			}
		}
	}

	s.ssoMu.RLock()
	provider, exists := s.ssoProviders[providerName]
	s.ssoMu.RUnlock()

	if !exists {
		writeJSON(w, http.StatusNotFound, map[string]string{"error": "SSO provider not found"})
		return
	}

	state := r.URL.Query().Get("state")
	if !s.ssoStates.validate(state) {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "invalid or expired state token"})
		return
	}

	code := r.URL.Query().Get("code")
	if code == "" {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "missing authorization code"})
		return
	}

	tokenResp, err := provider.Exchange(r.Context(), code)
	if err != nil {
		writeJSON(w, http.StatusUnauthorized, map[string]string{"error": "failed to exchange code: " + err.Error()})
		return
	}

	userInfo, err := provider.UserInfo(r.Context(), tokenResp.AccessToken)
	if err != nil {
		writeJSON(w, http.StatusUnauthorized, map[string]string{"error": "failed to retrieve userinfo: " + err.Error()})
		return
	}

	// Find or provision user
	var user *identity.User
	if s.userStore != nil {
		user, _ = s.userStore.GetUserByEmail(r.Context(), userInfo.Email)
		if user == nil {
			tenantID := s.devTenantID
			if tenantID == "" && s.store != nil {
				tenant := s.store.CreateTenant(userInfo.Name+" Workspace", "pro")
				tenantID = tenant.ID
			}
			newUser := &identity.User{
				Email:    userInfo.Email,
				Name:     userInfo.Name,
				TenantID: tenantID,
				Roles:    []string{"developer"},
			}
			if err := s.userStore.CreateUser(r.Context(), newUser); err == nil {
				user = newUser
			}
		}
	}

	// Create session and set cookie
	if s.sessionStore != nil && user != nil {
		sess := &identity.Session{
			ID:        identity.NewSessionID(),
			UserID:    user.ID,
			TenantID:  user.TenantID,
			Roles:     user.Roles,
			ExpiresAt: time.Now().Add(7 * 24 * time.Hour),
			UserAgent: r.UserAgent(),
		}
		_ = s.sessionStore.Create(r.Context(), sess)

		cookieSecure := r.TLS != nil || r.Header.Get("X-Forwarded-Proto") == "https"
		http.SetCookie(w, &http.Cookie{
			Name:     "krewire_session",
			Value:    sess.ID,
			Path:     "/",
			HttpOnly: true,
			Secure:   cookieSecure,
			SameSite: http.SameSiteLaxMode,
			Expires:  sess.ExpiresAt,
		})
	}

	// Backend-only service: hand the browser back to the projects API.
	http.Redirect(w, r, "/api/v1/projects", http.StatusFound)
}
