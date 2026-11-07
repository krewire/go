package api

import (
	"crypto/rand"
	"encoding/hex"
	"fmt"
	"html"
	"net/http"
	"strings"
	"sync"
	"time"

	"github.com/krewire/auth/pkg/identity"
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

// handleConsole delegates console UI to Krewire Dash (https://dash.krewire.com/console).
func (s *Server) handleConsole(w http.ResponseWriter, r *http.Request) {
	if !s.devAuth {
		http.Redirect(w, r, "https://dash.krewire.com/console", http.StatusFound)
		return
	}

	var tenantID string
	tenantName := "Organization"
	tenantPlan := "free"
	var authenticated bool

	// 1. Extract session token from cookie or Authorization header
	token := ""
	if cookie, err := r.Cookie("krewire_session"); err == nil && cookie.Value != "" {
		token = cookie.Value
	} else if authHdr := r.Header.Get("Authorization"); authHdr != "" {
		parts := strings.SplitN(authHdr, " ", 2)
		if len(parts) == 2 && strings.EqualFold(parts[0], "Bearer") {
			token = strings.TrimSpace(parts[1])
		}
	}

	// 2. Validate via Centralized Auth Client if available
	if s.authClient != nil && token != "" {
		authUser, err := s.authClient.VerifySession(r.Context(), token)
		if err == nil && authUser != nil {
			authenticated = true
			tenantID = authUser.TenantID
			if tenantID == "" {
				tenantID = "ten_" + authUser.ID
			}
			tenantName = authUser.Name + " Workspace"
			tenantPlan = "pro"
		}
	}

	// 3. Fallback to local sessionStore if in dev mode
	if !authenticated && s.sessionStore != nil && token != "" {
		sess, err := s.sessionStore.Get(r.Context(), token)
		if err == nil && sess != nil && !sess.IsExpired() {
			authenticated = true
			tenantID = sess.TenantID
		}
	}

	// 4. Dev mode fallback
	if !authenticated && s.devAuth {
		authenticated = true
		tenantID = s.devTenantID
		tenantName = "Development Tenant"
		tenantPlan = "pro"
	}

	if !authenticated {
		// Not authenticated -> redirect to centralized login
		scheme := "https"
		if r.TLS == nil && r.Header.Get("X-Forwarded-Proto") != "https" && (r.Host == "localhost" || strings.HasPrefix(r.Host, "127.0.0.1")) {
			scheme = "http"
		}
		target := fmt.Sprintf("%s://%s/console", scheme, r.Host)
		if s.authClient != nil && !s.devAuth {
			http.Redirect(w, r, s.authClient.LoginURL(target), http.StatusFound)
			return
		}
		http.Redirect(w, r, "/login?return_to=/console", http.StatusFound)
		return
	}

	// Ensure tenant exists in controlplane store
	if s.store != nil && tenantID != "" {
		tenant, _ := s.store.GetTenant(tenantID)
		if tenant == nil {
			newTenant := s.store.CreateTenant(tenantName, tenantPlan)
			if newTenant != nil {
				tenantID = newTenant.ID
				tenantName = newTenant.Name
				tenantPlan = newTenant.Plan
			}
		} else {
			tenantName = tenant.Name
			tenantPlan = tenant.Plan
		}
	}

	projects := s.store.ListProjects(tenantID)

	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.WriteHeader(http.StatusOK)

	fmt.Fprintf(w, `<!DOCTYPE html>
<html lang="en">
<head>
    <meta charset="utf-8">
    <meta name="viewport" content="width=device-width, initial-scale=1">
    <title>Krewire Cloud Console</title>
    <style>
        body { font-family: -apple-system, BlinkMacSystemFont, "Segoe UI", Roboto, sans-serif; background: #0a0a0c; color: #f0f0f4; margin: 0; padding: 24px; }
        .container { max-width: 900px; margin: 0 auto; }
        header { display: flex; justify-content: space-between; align-items: center; border-bottom: 1px solid #222; padding-bottom: 16px; margin-bottom: 24px; }
        h1 { margin: 0; font-size: 20px; }
        .badge { background: #1f2937; border: 1px solid #374151; padding: 4px 10px; border-radius: 9999px; font-size: 12px; text-transform: uppercase; color: #60a5fa; }
        .card { background: #141418; border: 1px solid #26262e; border-radius: 8px; padding: 20px; margin-bottom: 16px; }
        .project-row { display: flex; justify-content: space-between; align-items: center; border-bottom: 1px solid #1e1e24; padding: 12px 0; }
        .project-row:last-child { border-bottom: none; }
        a.btn { display: inline-block; background: #2563eb; color: #fff; padding: 8px 16px; border-radius: 6px; text-decoration: none; font-size: 14px; }
        a.btn:hover { background: #1d4ed8; }
        form.inline { display: inline; }
        button.logout { background: none; border: 1px solid #374151; color: #9ca3af; padding: 6px 12px; border-radius: 6px; cursor: pointer; }
    </style>
</head>
<body>
    <div class="container">
        <header>
            <div>
                <h1>Krewire Cloud Console</h1>
                <small style="color: #9ca3af;">Tenant: %s <span class="badge">%s</span></small>
            </div>
            <div>
                <form action="/logout" method="POST" class="inline">
                    <button type="submit" class="logout">Sign out</button>
                </form>
            </div>
        </header>

        <div class="card">
            <h3>Active Workloads (%d)</h3>
            <div id="projects-list">`,
		html.EscapeString(tenantName),
		html.EscapeString(tenantPlan),
		len(projects),
	)

	if len(projects) == 0 {
		fmt.Fprintf(w, `<p style="color: #6b7280;">No workloads deployed yet. Run <code>kiw deploy --cloud</code> to launch your first service.</p>`)
	} else {
		for _, p := range projects {
			url := fmt.Sprintf("https://%s.%s", p.Slug, s.baseDomain)
			if p.CustomDomain != "" {
				url = fmt.Sprintf("https://%s", p.CustomDomain)
			}
			fmt.Fprintf(w, `
                <div class="project-row">
                    <div>
                        <strong>%s</strong> <small style="color: #9ca3af;">(%s)</small><br>
                        <a href="%s" target="_blank" style="color: #3b82f6; font-size: 13px;">%s</a>
                    </div>
                    <div>
                        <span style="color: #10b981; font-size: 13px;">● Running</span>
                    </div>
                </div>`,
				html.EscapeString(p.Name),
				html.EscapeString(p.Kind),
				html.EscapeString(url),
				html.EscapeString(url),
			)
		}
	}

	fmt.Fprintf(w, `
            </div>
        </div>
    </div>
</body>
</html>`)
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

	http.Redirect(w, r, "/console", http.StatusFound)
}
