package api

import (
	"crypto/rand"
	"embed"
	"encoding/hex"
	"fmt"
	"html/template"
	"net/http"
	"strings"
	"sync"
	"time"

	"github.com/krewire/services/auth/identity"
	"github.com/krewire/services/cloud/controlplane"
	"github.com/krewire/ui/kiw"
)

//go:embed templates/*.kiw
var consoleTemplatesFS embed.FS

var tmplConsole = func() *template.Template {
	content, err := consoleTemplatesFS.ReadFile("templates/Console.kiw")
	if err != nil {
		panic(fmt.Sprintf("failed to read Console.kiw: %v", err))
	}
	mod, err := kiw.ParseKiw(string(content))
	if err != nil {
		panic(fmt.Sprintf("failed to parse Console.kiw: %v", err))
	}
	htmlContent := mod.Body
	if len(mod.Styles) > 0 {
		styleTag := "<style>\n" + strings.Join(mod.Styles, "\n") + "\n</style>\n"
		if strings.Contains(htmlContent, "</head>") {
			htmlContent = strings.Replace(htmlContent, "</head>", styleTag+"</head>", 1)
		} else {
			htmlContent = styleTag + htmlContent
		}
	}
	return template.Must(template.New("console").Parse(htmlContent))
}()

type consoleViewModel struct {
	TenantName    string
	TenantPlan    string
	DisplayUser   string
	ProjectsCount int
	BaseDomain    string
	Projects      any
}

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

// handleConsole renders the Krewire Cloud Console using Krewire UI.
func (s *Server) handleConsole(w http.ResponseWriter, r *http.Request) {
	var tenantID string
	// externalTenantID is set when the identity comes from Krewire Auth; the
	// Cloud tenant is then looked up (or created once) by that external ID.
	var externalTenantID string
	tenantName := "Organization"
	tenantPlan := "free"
	userEmail := ""
	userName := ""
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
			userEmail = authUser.Email
			userName = authUser.Name
			externalTenantID = authExternalTenantID(authUser.TenantID, authUser.ID)
			if userName != "" {
				tenantName = userName + " Workspace"
			}
			tenantPlan = "pro"
		}
	}

	// 3. Fallback to local sessionStore if in dev mode or local auth mode
	if !authenticated && s.sessionStore != nil && token != "" {
		sess, err := s.sessionStore.Get(r.Context(), token)
		if err == nil && sess != nil && !sess.IsExpired() {
			authenticated = true
			tenantID = sess.TenantID
			if s.userStore != nil {
				if u, err := s.userStore.GetUserByID(r.Context(), sess.UserID); err == nil && u != nil {
					userEmail = u.Email
					userName = u.Name
				}
			}
		}
	}

	// 4. Dev mode fallback
	if !authenticated && s.devAuth {
		authenticated = true
		tenantID = s.devTenantID
		tenantName = "Development Tenant"
		tenantPlan = "pro"
		userEmail = "dev@krewire.local"
		userName = "Developer"
	}

	if !authenticated {
		// Not authenticated -> redirect to centralized login or local login
		scheme := "https"
		if r.TLS == nil && r.Header.Get("X-Forwarded-Proto") != "https" && (r.Host == "localhost" || strings.HasPrefix(r.Host, "127.0.0.1") || r.Host == "") {
			scheme = "http"
		}
		host := r.Host
		if host == "" {
			host = "localhost"
		}
		target := fmt.Sprintf("%s://%s/console", scheme, host)
		if s.authClient != nil && !s.devAuth {
			http.Redirect(w, r, s.authClient.LoginURL(target), http.StatusFound)
			return
		}
		http.Redirect(w, r, "/login?return_to=/console", http.StatusFound)
		return
	}

	// Resolve the Cloud tenant. A Krewire Auth identity maps to a stable
	// Cloud tenant through its external ID; a local session names a Cloud
	// tenant directly, and an unknown one is mapped (not re-created) through
	// a "session:" external ID so repeated loads reuse the same tenant.
	if s.store != nil {
		var tenant *controlplane.Tenant
		var err error
		switch {
		case externalTenantID != "":
			tenant, err = s.store.GetOrCreateTenantByExternalID(externalTenantID, tenantName, tenantPlan)
		case tenantID != "":
			tenant, _ = s.store.GetTenant(tenantID)
			if tenant == nil {
				tenant, err = s.store.GetOrCreateTenantByExternalID("session:"+tenantID, tenantName, tenantPlan)
			}
		}
		if err != nil {
			http.Error(w, "failed to resolve tenant", http.StatusInternalServerError)
			return
		}
		if tenant != nil {
			tenantID = tenant.ID
			tenantName = tenant.Name
			tenantPlan = tenant.Plan
		}
	}

	projects := s.store.ListProjects(tenantID)

	displayUser := userEmail
	if displayUser == "" {
		displayUser = userName
	}
	if displayUser == "" {
		displayUser = "User"
	}

	vm := consoleViewModel{
		TenantName:    tenantName,
		TenantPlan:    tenantPlan,
		DisplayUser:   displayUser,
		ProjectsCount: len(projects),
		BaseDomain:    s.baseDomain,
		Projects:      projects,
	}

	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.WriteHeader(http.StatusOK)
	_ = tmplConsole.Execute(w, vm)
}

// authExternalTenantID names the Cloud tenant that belongs to a Krewire Auth
// identity: the Auth tenant when the user has one, otherwise a personal
// tenant keyed by the Auth user ID.
func authExternalTenantID(authTenantID, authUserID string) string {
	if authTenantID != "" {
		return "auth:tenant:" + authTenantID
	}
	return "auth:user:" + authUserID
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
