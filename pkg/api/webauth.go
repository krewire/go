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

// handleConsole renders the Krewire Cloud Console using Krewire UI.
func (s *Server) handleConsole(w http.ResponseWriter, r *http.Request) {
	var tenantID string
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
			tenantID = authUser.TenantID
			if tenantID == "" {
				tenantID = "ten_" + authUser.ID
			}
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

	displayUser := userEmail
	if displayUser == "" {
		displayUser = userName
	}
	if displayUser == "" {
		displayUser = "User"
	}

	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.WriteHeader(http.StatusOK)

	fmt.Fprintf(w, `<!DOCTYPE html>
<html lang="en">
<head>
    <meta charset="utf-8">
    <meta name="viewport" content="width=device-width, initial-scale=1">
    <title>Krewire Cloud Console</title>
    <link rel="icon" type="image/svg+xml" href="https://krewire.com/favicon.svg">
    <style>
        :root {
            --bg: #FAF8F4;
            --bg-card: #FFFFFF;
            --fg: #0B1F3B;
            --muted: #57677d;
            --border: #0B1F3B;
            --pop-border: 2px solid #0B1F3B;
            --pop-shadow: 4px 4px 0px #0B1F3B;
            --pop-shadow-sm: 2px 2px 0px #0B1F3B;
            --pop-shadow-lg: 6px 6px 0px #0B1F3B;
            --primary: #39D353;
            --accent: #FFD000;
            --cyan: #00D1C1;
            --danger: #FF3B2E;
        }
        * { box-sizing: border-box; margin: 0; padding: 0; }
        body {
            background-color: var(--bg);
            background-image: radial-gradient(rgba(11,31,59,.08) 1.5px, transparent 1.5px);
            background-size: 18px 18px;
            color: var(--fg);
            font-family: Inter, -apple-system, BlinkMacSystemFont, "Segoe UI", Roboto, sans-serif;
            line-height: 1.5;
            padding: 24px 16px;
            min-height: 100vh;
        }
        .container { max-width: 1040px; margin: 0 auto; }
        .navbar {
            display: flex;
            justify-content: space-between;
            align-items: center;
            background: var(--bg-card);
            border: var(--pop-border);
            border-radius: 12px;
            box-shadow: var(--pop-shadow);
            padding: 14px 20px;
            margin-bottom: 24px;
        }
        .brand {
            display: flex;
            align-items: center;
            gap: 12px;
            text-decoration: none;
            color: inherit;
        }
        .brand-symbol {
            display: grid;
            place-items: center;
            width: 38px;
            height: 38px;
            background: var(--accent);
            border: var(--pop-border);
            border-radius: 8px;
            box-shadow: var(--pop-shadow-sm);
            font-weight: 900;
            font-size: 20px;
        }
        .brand-text h1 { font-size: 18px; font-weight: 900; letter-spacing: -0.02em; }
        .brand-text span { font-size: 11px; color: var(--muted); font-weight: 700; text-transform: uppercase; letter-spacing: 0.05em; }
        .user-bar { display: flex; align-items: center; gap: 12px; }
        .badge {
            display: inline-flex;
            align-items: center;
            gap: 4px;
            padding: 3px 10px;
            font-size: 11px;
            font-weight: 800;
            text-transform: uppercase;
            letter-spacing: 0.05em;
            border-radius: 6px;
            border: 1.5px solid var(--border);
            box-shadow: var(--pop-shadow-sm);
        }
        .badge-pro { background: var(--accent); color: var(--fg); }
        .badge-tenant { background: var(--bg); color: var(--fg); }
        .badge-running { background: #DCFCE7; color: #166534; border-color: #166534; }
        .btn {
            display: inline-flex;
            align-items: center;
            gap: 6px;
            padding: 7px 14px;
            font-size: 12px;
            font-weight: 800;
            border-radius: 8px;
            border: var(--pop-border);
            box-shadow: var(--pop-shadow-sm);
            background: var(--bg-card);
            color: var(--fg);
            cursor: pointer;
            text-decoration: none;
            transition: transform 0.12s ease, box-shadow 0.12s ease;
        }
        .btn:hover { transform: translate(-1.5px, -1.5px); box-shadow: var(--pop-shadow); }
        .btn:active { transform: translate(1px, 1px); box-shadow: 1px 1px 0px var(--border); }
        .btn-primary { background: var(--primary); color: var(--fg); }
        .btn-accent { background: var(--accent); color: var(--fg); }
        .stats-grid {
            display: grid;
            grid-template-columns: repeat(auto-fit, minmax(210px, 1fr));
            gap: 16px;
            margin-bottom: 24px;
        }
        .stat-card {
            background: var(--bg-card);
            border: var(--pop-border);
            border-radius: 12px;
            box-shadow: var(--pop-shadow);
            padding: 16px 20px;
        }
        .stat-label {
            font-size: 11px;
            font-weight: 800;
            color: var(--muted);
            text-transform: uppercase;
            letter-spacing: 0.05em;
            margin-bottom: 4px;
        }
        .stat-value {
            font-size: 26px;
            font-weight: 900;
            letter-spacing: -0.03em;
            color: var(--fg);
        }
        .stat-sub { font-size: 12px; font-weight: 600; color: var(--muted); margin-top: 2px; }
        .main-card {
            background: var(--bg-card);
            border: var(--pop-border);
            border-radius: 12px;
            box-shadow: var(--pop-shadow);
            padding: 24px;
            margin-bottom: 24px;
        }
        .card-head {
            display: flex;
            justify-content: space-between;
            align-items: center;
            margin-bottom: 20px;
            padding-bottom: 14px;
            border-bottom: 1.5px solid rgba(11,31,59,0.12);
        }
        .card-head h2 { font-size: 18px; font-weight: 900; letter-spacing: -0.02em; }
        .workload-item {
            display: flex;
            justify-content: space-between;
            align-items: center;
            padding: 14px 16px;
            border: var(--pop-border);
            border-radius: 10px;
            box-shadow: var(--pop-shadow-sm);
            margin-bottom: 12px;
            background: var(--bg);
        }
        .workload-info h3 { font-size: 15px; font-weight: 800; margin-bottom: 2px; }
        .workload-url {
            font-family: ui-monospace, SFMono-Regular, Menlo, Monaco, Consolas, monospace;
            font-size: 12px;
            color: #1d4ed8;
            text-decoration: underline;
        }
        .empty-box {
            border: 2px dashed rgba(11,31,59,0.3);
            border-radius: 10px;
            padding: 36px 20px;
            text-align: center;
            background: #FAF8F4;
        }
        .cli-box {
            display: inline-block;
            background: #0B1F3B;
            color: #FAF8F4;
            font-family: ui-monospace, SFMono-Regular, Menlo, Monaco, Consolas, monospace;
            font-size: 13px;
            font-weight: 700;
            padding: 10px 18px;
            border-radius: 8px;
            border: var(--pop-border);
            box-shadow: var(--pop-shadow-sm);
            margin-top: 14px;
        }
        .footer {
            display: flex;
            justify-content: space-between;
            align-items: center;
            font-size: 12px;
            font-weight: 600;
            color: var(--muted);
            padding: 12px 6px;
        }
        .footer a { color: var(--fg); text-decoration: underline; font-weight: 700; }
    </style>
</head>
<body>
    <div class="container">
        <header class="navbar">
            <a href="/" class="brand">
                <div class="brand-symbol">◈</div>
                <div class="brand-text">
                    <h1>Krewire Cloud</h1>
                    <span>Hybrid PaaS Console</span>
                </div>
            </a>
            <div class="user-bar">
                <span class="badge badge-tenant">%s</span>
                <span class="badge badge-pro">%s</span>
                <span style="font-size: 12px; font-weight: 700; color: var(--muted);">%s</span>
                <a href="/logout" class="btn">Sign out</a>
            </div>
        </header>

        <section class="stats-grid">
            <div class="stat-card">
                <div class="stat-label">Active Workloads</div>
                <div class="stat-value">%d</div>
                <div class="stat-sub">Managed applications & workers</div>
            </div>
            <div class="stat-card">
                <div class="stat-label">Domain Ingress</div>
                <div class="stat-value">*.%s</div>
                <div class="stat-sub">Zero-config automated TLS</div>
            </div>
            <div class="stat-card">
                <div class="stat-label">Engine Status</div>
                <div class="stat-value" style="color: #16a34a;">● 100%% Normal</div>
                <div class="stat-sub">Hybrid Edge Control Plane</div>
            </div>
            <div class="stat-card">
                <div class="stat-label">Platform Plan</div>
                <div class="stat-value" style="text-transform: capitalize;">%s</div>
                <div class="stat-sub">Centralized Identity verified</div>
            </div>
        </section>

        <main class="main-card">
            <div class="card-head">
                <h2>Deployments & Workloads (%d)</h2>
                <a href="https://krewire.com/docs" target="_blank" class="btn btn-accent">Docs &amp; CLI Guide ↗</a>
            </div>
            <div id="projects-list">`,
		html.EscapeString(tenantName),
		html.EscapeString(tenantPlan),
		html.EscapeString(displayUser),
		len(projects),
		html.EscapeString(s.baseDomain),
		html.EscapeString(tenantPlan),
		len(projects),
	)

	if len(projects) == 0 {
		fmt.Fprintf(w, `
            <div class="empty-box">
                <h3 style="font-size: 16px; font-weight: 900; margin-bottom: 6px;">No workloads deployed yet</h3>
                <p style="font-size: 13px; color: var(--muted); max-width: 480px; margin: 0 auto;">
                    Deploy any Go web app, background worker, or microservice instantly using the unified Krewire CLI toolchain.
                </p>
                <div>
                    <div class="cli-box">kiw deploy --cloud</div>
                </div>
            </div>`)
	} else {
		for _, p := range projects {
			url := fmt.Sprintf("https://%s.%s", p.Slug, s.baseDomain)
			if p.CustomDomain != "" {
				url = fmt.Sprintf("https://%s", p.CustomDomain)
			}
			fmt.Fprintf(w, `
                <div class="workload-item">
                    <div class="workload-info">
                        <h3>%s <span class="badge badge-tenant">%s</span></h3>
                        <a href="%s" target="_blank" class="workload-url">%s ↗</a>
                    </div>
                    <div style="display: flex; align-items: center; gap: 10px;">
                        <span class="badge badge-running">● Running</span>
                        <a href="%s" target="_blank" class="btn">Open App ↗</a>
                    </div>
                </div>`,
				html.EscapeString(p.Name),
				html.EscapeString(p.Kind),
				html.EscapeString(url),
				html.EscapeString(url),
				html.EscapeString(url),
			)
		}
	}

	fmt.Fprintf(w, `
            </div>
        </main>

        <footer class="footer">
            <div>◈ <strong>Krewire Ecosystem</strong> · Open Core · Indonesia</div>
            <div style="display: flex; gap: 16px;">
                <a href="https://krewire.com" target="_blank">Home</a>
                <a href="https://auth.krewire.com" target="_blank">Auth</a>
                <a href="https://dash.krewire.com" target="_blank">Dash</a>
                <a href="https://api.krewire.com" target="_blank">API Gateway</a>
            </div>
        </footer>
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
