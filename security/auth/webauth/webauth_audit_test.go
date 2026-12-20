package webauth

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
	"time"

	"pkg.krewire.com/go/security/auth/audit"
	"pkg.krewire.com/go/security/auth/identity"
)

// setupAuditAuth builds a handler wired to an in-memory audit ledger with
// proxy-aware client IP and security resolvers.
func setupAuditAuth(t *testing.T) (*Handler, *http.ServeMux, audit.Ledger, identity.SessionStore) {
	t.Helper()

	handler := NewHandler(Config{
		BrandName:       "Test Brand",
		DefaultTenantID: "ten_test",
		UserStore:       identity.NewMemoryUserStore(),
		SessionStore:    identity.NewMemorySessionStore(),
		ResetTokenStore: identity.NewMemoryResetTokenStore(),
		CookieName:      "test_session",
		SessionDuration: 24 * time.Hour,
		LoginRedirect:   "/app",
		EmailSender:     func(string, string, string) error { return nil },
		Audit:           audit.NewMemoryLedger(),
		ClientIPFrom:    func(r *http.Request) string { return "198.51.100.77" },
		SecureFrom: func(r *http.Request) bool {
			return strings.EqualFold(r.Header.Get("X-Forwarded-Proto"), "https")
		},
	})

	mux := http.NewServeMux()
	handler.RegisterRoutes(mux)
	return handler, mux, handler.auditLedger, handler.sessionStore
}

func auditEvents(t *testing.T, ledger audit.Ledger, action string) []*audit.Event {
	t.Helper()
	events, err := ledger.Query(t.Context(), audit.Filter{Action: action})
	if err != nil {
		t.Fatalf("audit query failed: %v", err)
	}
	return events
}

func postForm(mux *http.ServeMux, target string) *http.Response {
	req := httptest.NewRequest(http.MethodPost, target, strings.NewReader(url.Values{}.Encode()))
	addCSRF(req)
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	w := httptest.NewRecorder()
	mux.ServeHTTP(w, req)
	return w.Result()
}

func TestWebAuth_AuditTrail(t *testing.T) {
	_, mux, ledger, _ := setupAuditAuth(t)

	// 1. Failed login records a failure event with the probed email.
	req := httptest.NewRequest(http.MethodPost, "/login", strings.NewReader("email=ghost@example.com&password=wrong"))
	addCSRF(req)
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	mux.ServeHTTP(httptest.NewRecorder(), req)

	failed := auditEvents(t, ledger, "auth.login")
	if len(failed) != 1 || failed[0].Status != "failure" {
		t.Fatalf("expected one failed login event, got %+v", failed)
	}
	if failed[0].IPAddress != "198.51.100.77" {
		t.Errorf("expected remote IP resolved via ClientIPFrom, got %q", failed[0].IPAddress)
	}

	// 2. Register records success with actor and tenant.
	req = httptest.NewRequest(http.MethodPost, "/register",
		strings.NewReader("name=Dev&email=dev@example.com&password=longenough8&password_confirm=longenough8"))
	addCSRF(req)
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	mux.ServeHTTP(httptest.NewRecorder(), req)

	registered := auditEvents(t, ledger, "auth.register")
	if len(registered) != 1 || registered[0].Status != "success" {
		t.Fatalf("expected one register event, got %+v", registered)
	}
	if registered[0].ActorID == "" || registered[0].TenantID != "ten_test" {
		t.Errorf("expected actor and tenant on register event, got %+v", registered[0])
	}

	// 3. Successful login records success with the session id.
	req = httptest.NewRequest(http.MethodPost, "/login",
		strings.NewReader("email=dev@example.com&password=longenough8"))
	addCSRF(req)
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	mux.ServeHTTP(httptest.NewRecorder(), req)

	logins := auditEvents(t, ledger, "auth.login")
	var success *audit.Event
	for _, ev := range logins {
		if ev.Status == "success" {
			success = ev
		}
	}
	if success == nil {
		t.Fatalf("expected a successful login event, got %+v", logins)
	}
	if _, leaked := success.Metadata["session_id"]; leaked {
		t.Errorf("audit metadata must not carry the raw session token")
	}
	if sid, _ := success.Metadata["session_ref"].(string); len(sid) != 16 {
		t.Errorf("expected session id in login metadata, got %+v", success.Metadata)
	}
}

func TestWebAuth_UserInfo(t *testing.T) {
	handler, mux, _, sessionStore := setupAuditAuth(t)

	handler.userStore.CreateUser(t.Context(), &identity.User{
		TenantID:     "ten_test",
		Email:        "dev@example.com",
		Name:         "Dev",
		PasswordHash: "x",
		Roles:        []string{"developer"},
	})
	user, err := handler.userStore.GetUserByEmail(t.Context(), "dev@example.com")
	if err != nil {
		t.Fatalf("seed user: %v", err)
	}

	sess := &identity.Session{
		UserID:    user.ID,
		TenantID:  "ten_test",
		ExpiresAt: time.Now().Add(time.Hour),
	}
	if err := sessionStore.Create(t.Context(), sess); err != nil {
		t.Fatalf("seed session: %v", err)
	}

	// Missing cookie -> 401.
	unauthorized := httptest.NewRecorder()
	mux.ServeHTTP(unauthorized, httptest.NewRequest(http.MethodGet, "/api/userinfo", nil))
	if unauthorized.Code != http.StatusUnauthorized {
		t.Fatalf("expected 401 without cookie, got %d", unauthorized.Code)
	}

	// Expired session -> 401 too.
	expired := &identity.Session{UserID: user.ID, TenantID: "ten_test", ExpiresAt: time.Now().Add(-time.Minute)}
	sessionStore.Create(t.Context(), expired)
	expiredReq := httptest.NewRequest(http.MethodGet, "/api/userinfo", nil)
	expiredReq.Header.Set("Cookie", "test_session="+expired.ID)
	expiredW := httptest.NewRecorder()
	mux.ServeHTTP(expiredW, expiredReq)
	if expiredW.Code != http.StatusUnauthorized {
		t.Fatalf("expected 401 for expired session, got %d", expiredW.Code)
	}

	// Valid session cookie -> claims.
	req := httptest.NewRequest(http.MethodGet, "/api/userinfo", nil)
	req.Header.Set("Cookie", "test_session="+sess.ID)

	w := httptest.NewRecorder()
	mux.ServeHTTP(w, req)
	if w.Code != http.StatusOK {
		t.Fatalf("expected 200 for valid session, got %d", w.Code)
	}

	var claims map[string]any
	if err := json.NewDecoder(w.Body).Decode(&claims); err != nil {
		t.Fatalf("decode userinfo: %v", err)
	}
	if got, _ := claims["sub"].(string); got != user.ID {
		t.Errorf("expected sub %q, got %q", user.ID, got)
	}
	if email, _ := claims["email"].(string); email != "dev@example.com" {
		t.Errorf("unexpected email claim: %v", claims["email"])
	}
	if roles, _ := claims["roles"].([]any); len(roles) != 1 || roles[0] != "developer" {
		t.Errorf("unexpected roles claim: %v", claims["roles"])
	}
}

func TestWebAuth_OIDCDiscovery(t *testing.T) {
	handler := NewHandler(Config{
		UserStore:    identity.NewMemoryUserStore(),
		SessionStore: identity.NewMemorySessionStore(),
		Issuer:       "https://id.example.com/",
	})
	mux := http.NewServeMux()
	handler.RegisterRoutes(mux)

	req := httptest.NewRequest(http.MethodGet, "/.well-known/openid-configuration", nil)
	w := httptest.NewRecorder()
	mux.ServeHTTP(w, req)

	if w.Code != http.StatusOK {
		t.Fatalf("expected 200, got %d", w.Code)
	}

	var doc struct {
		Issuer                 string   `json:"issuer"`
		AuthorizationEndpoint  string   `json:"authorization_endpoint"`
		UserinfoEndpoint       string   `json:"userinfo_endpoint"`
		ScopesSupported        []string `json:"scopes_supported"`
		SubjectTypesSupported  []string `json:"subject_types_supported"`
		ResponseTypesSupported []string `json:"response_types_supported"`
	}
	if err := json.NewDecoder(w.Body).Decode(&doc); err != nil {
		t.Fatalf("decode discovery document: %v", err)
	}
	if doc.Issuer != "https://id.example.com" {
		t.Errorf("expected trailing slash trimmed from issuer, got %q", doc.Issuer)
	}
	if doc.AuthorizationEndpoint != "https://id.example.com/login" {
		t.Errorf("expected authorization endpoint, got %q", doc.AuthorizationEndpoint)
	}
	if doc.UserinfoEndpoint != "https://id.example.com/api/userinfo" {
		t.Errorf("expected userinfo endpoint, got %q", doc.UserinfoEndpoint)
	}
	if len(doc.ScopesSupported) == 0 || doc.ScopesSupported[0] != "openid" {
		t.Errorf("expected openid scope, got %v", doc.ScopesSupported)
	}
	if len(doc.SubjectTypesSupported) != 1 || doc.SubjectTypesSupported[0] != "public" {
		t.Errorf("expected public subject type, got %v", doc.SubjectTypesSupported)
	}
}

func TestWebAuth_OIDCDiscovery_DerivesIssuerFromRequest(t *testing.T) {
	_, mux, _, _ := setupAuditAuth(t)

	// X-Forwarded-Proto=https with SecureFrom wired -> derived issuer uses https.
	req := httptest.NewRequest(http.MethodGet, "/.well-known/openid-configuration", nil)
	req.Host = "id.example.com"
	req.Header.Set("X-Forwarded-Proto", "https")

	w := httptest.NewRecorder()
	mux.ServeHTTP(w, req)

	var doc struct {
		Issuer                 string   `json:"issuer"`
		ResponseTypesSupported []string `json:"response_types_supported"`
	}
	if err := json.NewDecoder(w.Body).Decode(&doc); err != nil {
		t.Fatalf("decode discovery document: %v", err)
	}
	if doc.Issuer != "https://id.example.com" {
		t.Errorf("expected derived https issuer, got %q", doc.Issuer)
	}
}
