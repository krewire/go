package webauth

import (
	"context"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
	"time"

	"github.com/krewire/services/auth/identity"
	"github.com/krewire/services/auth/middleware"
)

// formRequest builds a POST form request without any CSRF material.
func formRequest(target string, form url.Values) *http.Request {
	req := httptest.NewRequest(http.MethodPost, target, strings.NewReader(form.Encode()))
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	return req
}

func serve(h http.Handler, req *http.Request) *httptest.ResponseRecorder {
	w := httptest.NewRecorder()
	h.ServeHTTP(w, req)
	return w
}

func cookieNamed(resp *http.Response, name string) *http.Cookie {
	for _, c := range resp.Cookies() {
		if c.Name == name {
			return c
		}
	}
	return nil
}

// hiddenField extracts the value of a hidden form input from rendered HTML.
func hiddenField(body, name string) string {
	marker := `name="` + name + `" value="`
	i := strings.Index(body, marker)
	if i < 0 {
		return ""
	}
	rest := body[i+len(marker):]
	return rest[:strings.Index(rest, `"`)]
}

// signedInSession creates a user and a live session for them.
func signedInSession(t *testing.T, users identity.UserStore, sessions identity.SessionStore) (*identity.User, *identity.Session) {
	t.Helper()
	ctx := context.Background()
	hash, _ := identity.HashPassword("CorrectHorse1!")
	u := &identity.User{TenantID: "ten_test", Email: "csrf@example.com", Name: "Csrf", PasswordHash: hash, Roles: []string{"developer"}}
	if err := users.CreateUser(ctx, u); err != nil {
		t.Fatalf("create user: %v", err)
	}
	sess := &identity.Session{UserID: u.ID, TenantID: u.TenantID, ExpiresAt: time.Now().Add(time.Hour)}
	if err := sessions.Create(ctx, sess); err != nil {
		t.Fatalf("create session: %v", err)
	}
	return u, sess
}

func TestCSRF_FormRoutesRejectMissingOrMismatchedToken(t *testing.T) {
	_, mux, _, _, _, _ := setupTestAuth(t)

	routes := []string{"/login", "/register", "/forgot-password", "/reset-password", "/2fa/challenge", "/2fa/setup", "/logout"}
	for _, route := range routes {
		if w := serve(mux, formRequest(route, url.Values{})); w.Code != http.StatusForbidden {
			t.Errorf("POST %s without token: expected 403, got %d", route, w.Code)
		}

		req := formRequest(route, url.Values{"csrf_token": {"attacker"}})
		req.AddCookie(&http.Cookie{Name: "krewire_csrf", Value: "victim"})
		if w := serve(mux, req); w.Code != http.StatusForbidden {
			t.Errorf("POST %s with mismatched token: expected 403, got %d", route, w.Code)
		}
	}
}

func TestCSRF_TokenRoundTripThroughRenderedForm(t *testing.T) {
	_, mux, _, _, _, _ := setupTestAuth(t)

	w := serve(mux, httptest.NewRequest(http.MethodGet, "/login", nil))
	cookie := cookieNamed(w.Result(), "krewire_csrf")
	if cookie == nil || cookie.Value == "" || !cookie.HttpOnly || cookie.SameSite != http.SameSiteLaxMode {
		t.Fatalf("expected HttpOnly SameSite=Lax CSRF cookie, got %+v", cookie)
	}
	field := hiddenField(w.Body.String(), "csrf_token")
	if field != cookie.Value {
		t.Fatalf("rendered csrf_token %q does not match cookie %q", field, cookie.Value)
	}
	for _, hdr := range []string{"X-Frame-Options", "Content-Security-Policy", "Cache-Control"} {
		if w.Header().Get(hdr) == "" {
			t.Errorf("expected %s header on HTML page", hdr)
		}
	}

	req := formRequest("/login", url.Values{"csrf_token": {field}, "email": {"nobody@example.com"}, "password": {"wrong-password"}})
	req.AddCookie(cookie)
	req.Header.Set("Origin", "http://example.com") // httptest default host
	if w := serve(mux, req); w.Code != http.StatusUnauthorized {
		t.Fatalf("valid token should reach the login handler (401 for bad credentials), got %d", w.Code)
	}
}

func TestCSRF_OriginAndRefererChecks(t *testing.T) {
	h := NewHandler(Config{
		UserStore:      identity.NewMemoryUserStore(),
		SessionStore:   identity.NewMemorySessionStore(),
		Issuer:         "https://auth.example.com",
		TrustedOrigins: []string{"https://console.example.com"},
	})
	mux := http.NewServeMux()
	h.RegisterRoutes(mux)

	cases := []struct {
		name    string
		header  string
		value   string
		allowed bool
	}{
		{"same host", "Origin", "http://example.com", true},
		{"issuer origin behind proxy", "Origin", "https://auth.example.com", true},
		{"configured trusted origin", "Origin", "https://console.example.com", true},
		{"sibling subdomain", "Origin", "https://evil.example.com", false},
		{"opaque origin", "Origin", "null", false},
		{"referer same host", "Referer", "http://example.com/login", true},
		{"referer foreign", "Referer", "https://attacker.test/form", false},
		{"no origin or referer", "", "", true},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			req := formRequest("/login", url.Values{"email": {"x@example.com"}, "password": {"wrong-password"}})
			addCSRF(req)
			if tc.header != "" {
				req.Header.Set(tc.header, tc.value)
			}
			w := serve(mux, req)
			if tc.allowed && w.Code == http.StatusForbidden {
				t.Fatalf("expected request to pass CSRF checks, got 403")
			}
			if !tc.allowed && w.Code != http.StatusForbidden {
				t.Fatalf("expected 403, got %d", w.Code)
			}
		})
	}
}

// Products such as cloud wrap these routes in middleware.CSRF; both layers
// must agree on one token.
func TestCSRF_SharesTokenWithOuterMiddleware(t *testing.T) {
	_, inner, _, _, _, _ := setupTestAuth(t)
	outer := middleware.CSRF()(inner)

	w := serve(outer, httptest.NewRequest(http.MethodGet, "/login", nil))
	values := map[string]bool{}
	for _, c := range w.Result().Cookies() {
		if c.Name == middleware.CSRFCookieName {
			values[c.Value] = true
		}
	}
	if len(values) != 1 {
		t.Fatalf("expected exactly one CSRF token value, got %v", values)
	}
	field := hiddenField(w.Body.String(), "csrf_token")
	if !values[field] {
		t.Fatalf("form token %q does not match the issued cookie", field)
	}

	req := formRequest("/login", url.Values{"csrf_token": {field}, "email": {"x@example.com"}, "password": {"wrong-password"}})
	req.AddCookie(&http.Cookie{Name: middleware.CSRFCookieName, Value: field})
	if w := serve(outer, req); w.Code != http.StatusUnauthorized {
		t.Fatalf("expected both CSRF layers to accept the shared token (401), got %d", w.Code)
	}
}

func TestLogout_GetDoesNotEndSession(t *testing.T) {
	_, mux, users, sessions, _, _ := setupTestAuth(t)
	_, sess := signedInSession(t, users, sessions)

	req := httptest.NewRequest(http.MethodGet, "/logout?return_to=/bye", nil)
	req.AddCookie(&http.Cookie{Name: "test_session", Value: sess.ID})
	w := serve(mux, req)
	if w.Code != http.StatusOK {
		t.Fatalf("GET /logout with a session should render a confirmation page, got %d", w.Code)
	}
	if !strings.Contains(w.Body.String(), `action="/logout"`) || hiddenField(w.Body.String(), "return_to") != "/bye" {
		t.Fatalf("confirmation page must POST to /logout and carry return_to")
	}
	if _, err := sessions.Get(context.Background(), sess.ID); err != nil {
		t.Fatalf("GET /logout must not delete the session: %v", err)
	}

	// Without a session there is nothing to confirm.
	w = serve(mux, httptest.NewRequest(http.MethodGet, "/logout", nil))
	if w.Code != http.StatusSeeOther || w.Header().Get("Location") != "/login" {
		t.Fatalf("expected redirect to /login, got %d %q", w.Code, w.Header().Get("Location"))
	}
}

func TestLogout_PostRequiresCSRF(t *testing.T) {
	_, mux, users, sessions, _, _ := setupTestAuth(t)
	_, sess := signedInSession(t, users, sessions)

	req := formRequest("/logout", url.Values{})
	req.AddCookie(&http.Cookie{Name: "test_session", Value: sess.ID})
	if w := serve(mux, req); w.Code != http.StatusForbidden {
		t.Fatalf("expected 403 for logout without CSRF token, got %d", w.Code)
	}
	if _, err := sessions.Get(context.Background(), sess.ID); err != nil {
		t.Fatalf("forged logout must not delete the session: %v", err)
	}

	req = formRequest("/logout", url.Values{"return_to": {"/bye"}})
	req.AddCookie(&http.Cookie{Name: "test_session", Value: sess.ID})
	addCSRF(req)
	w := serve(mux, req)
	if w.Code != http.StatusSeeOther || w.Header().Get("Location") != "/bye" {
		t.Fatalf("expected redirect to /bye, got %d %q", w.Code, w.Header().Get("Location"))
	}
	if _, err := sessions.Get(context.Background(), sess.ID); err == nil {
		t.Fatalf("expected session to be deleted")
	}
}

func TestSessionCookie_HostOnlyByDefaultAndLegacyDomainsExpired(t *testing.T) {
	users := identity.NewMemoryUserStore()
	sessions := identity.NewMemorySessionStore()
	newMux := func(cfg Config) *http.ServeMux {
		cfg.UserStore, cfg.SessionStore = users, sessions
		h := NewHandler(cfg)
		mux := http.NewServeMux()
		h.RegisterRoutes(mux)
		return mux
	}
	hash, _ := identity.HashPassword("CorrectHorse1!")
	_ = users.CreateUser(context.Background(), &identity.User{Email: "cookie@example.com", Name: "C", PasswordHash: hash})
	login := func(mux *http.ServeMux) *http.Response {
		req := formRequest("/login", url.Values{"email": {"cookie@example.com"}, "password": {"CorrectHorse1!"}})
		addCSRF(req)
		return serve(mux, req).Result()
	}

	resp := login(newMux(Config{}))
	var live []*http.Cookie
	for _, c := range resp.Cookies() {
		if c.Name == "krewire_session" {
			live = append(live, c)
		}
	}
	if len(live) != 1 || live[0].Domain != "" || !live[0].HttpOnly || live[0].SameSite != http.SameSiteLaxMode {
		t.Fatalf("expected one host-only HttpOnly SameSite=Lax session cookie, got %+v", live)
	}

	resp = login(newMux(Config{ClearCookieDomains: []string{".example.com"}}))
	var expired, set bool
	for _, c := range resp.Cookies() {
		if c.Name != "krewire_session" {
			continue
		}
		if c.Domain == "example.com" && c.MaxAge < 0 {
			expired = true
		}
		if c.Domain == "" && c.Value != "" {
			set = true
		}
	}
	if !expired || !set {
		t.Fatalf("expected legacy .example.com cookie expired and host-only cookie set, got %v", resp.Header.Values("Set-Cookie"))
	}
}

func TestLogin_SuspendedAccountGetsGenericError(t *testing.T) {
	_, mux, users, _, _, _ := setupTestAuth(t)
	hash, _ := identity.HashPassword("GoodPassword123!")
	_ = users.CreateUser(context.Background(), &identity.User{Email: "s@example.com", Name: "S", PasswordHash: hash, Status: "suspended"})

	attempt := func(email, password string) (int, string) {
		req := formRequest("/login", url.Values{"email": {email}, "password": {password}})
		addCSRF(req)
		w := serve(mux, req)
		return w.Code, w.Body.String()
	}
	codeSusp, bodySusp := attempt("s@example.com", "GoodPassword123!")
	codeWrong, bodyWrong := attempt("s@example.com", "WrongPassword1!")
	codeNone, bodyNone := attempt("nobody@example.com", "WrongPassword1!")
	if codeSusp != http.StatusUnauthorized || codeWrong != codeSusp || codeNone != codeSusp {
		t.Fatalf("expected identical 401s, got %d/%d/%d", codeSusp, codeWrong, codeNone)
	}
	if strings.Contains(bodySusp, "dinonaktifkan") {
		t.Fatal("suspended status leaked on the login page")
	}
	strip := func(s string) string { return s[:strings.Index(s, `name="email"`)] }
	if strip(bodySusp) != strip(bodyWrong) || strip(bodyWrong) != strip(bodyNone) {
		t.Fatal("login failure pages differ between suspended, wrong-password and unknown accounts")
	}
}
