package api

import (
	"context"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"

	"github.com/krewire/services/auth/audit"
	"github.com/krewire/services/auth/identity"
	"github.com/krewire/services/auth/middleware"
	"github.com/krewire/services/auth/rbac"
	"github.com/krewire/services/auth/sso"
	"github.com/krewire/services/cloud/controlplane"
)

func setupConsoleServer(t *testing.T) (*Server, identity.UserStore, identity.SessionStore, *audit.MemoryLedger) {
	t.Helper()
	store := controlplane.NewStore()
	sessionStore := identity.NewMemorySessionStore()
	tokenStore := identity.NewMemoryTokenStore()
	tokenService := identity.NewTokenService(tokenStore, nil)
	userStore := identity.NewMemoryUserStore()
	auditLedger := audit.NewMemoryLedger()
	evaluator := rbac.NewEvaluator()

	srv := NewServer(Config{
		Store:        store,
		Builder:      nil,
		Supervisor:   nil,
		Router:       nil,
		Meter:        nil,
		BaseDomain:   "krewire.dev",
		SessionStore: sessionStore,
		TokenService: tokenService,
		UserStore:    userStore,
		AuditLedger:  auditLedger,
		Evaluator:    evaluator,
		DevAuth:      false,
	})

	return srv, userStore, sessionStore, auditLedger
}

func TestWebConsole_CSRFProtection(t *testing.T) {
	srv, _, _, _ := setupConsoleServer(t)
	handler := srv.Handler()

	// 1. GET /login generates CSRF cookie
	reqGet := httptest.NewRequest("GET", "/login", nil)
	wGet := httptest.NewRecorder()
	handler.ServeHTTP(wGet, reqGet)

	if wGet.Code != http.StatusOK {
		t.Fatalf("expected 200 OK, got %d", wGet.Code)
	}

	var csrfCookie *http.Cookie
	for _, c := range wGet.Result().Cookies() {
		if c.Name == middleware.CSRFCookieName {
			csrfCookie = c
			break
		}
	}
	if csrfCookie == nil || csrfCookie.Value == "" {
		t.Fatal("expected krewire_csrf cookie on GET /login")
	}

	// 2. POST /login without CSRF token -> 400 Bad Request
	formNoCSRF := url.Values{
		"email":    {"alice@example.com"},
		"password": {"SecurePass123!"},
	}
	reqPostNoCSRF := httptest.NewRequest("POST", "/login", strings.NewReader(formNoCSRF.Encode()))
	reqPostNoCSRF.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	wPostNoCSRF := httptest.NewRecorder()
	handler.ServeHTTP(wPostNoCSRF, reqPostNoCSRF)

	if wPostNoCSRF.Code != http.StatusBadRequest {
		t.Fatalf("expected 400 Bad Request on missing CSRF token, got %d", wPostNoCSRF.Code)
	}

	// 3. POST /login with mismatched CSRF token -> 400 Bad Request
	formMismatch := url.Values{
		"email":      {"alice@example.com"},
		"password":   {"SecurePass123!"},
		"csrf_token": {"tampered-or-invalid-token"},
	}
	reqPostMismatch := httptest.NewRequest("POST", "/login", strings.NewReader(formMismatch.Encode()))
	reqPostMismatch.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	reqPostMismatch.AddCookie(csrfCookie)
	wPostMismatch := httptest.NewRecorder()
	handler.ServeHTTP(wPostMismatch, reqPostMismatch)

	if wPostMismatch.Code != http.StatusBadRequest {
		t.Fatalf("expected 400 Bad Request on mismatched CSRF token, got %d", wPostMismatch.Code)
	}
}

func TestWebConsole_RegistrationAndDashboardFlow(t *testing.T) {
	srv, userStore, sessionStore, _ := setupConsoleServer(t)
	handler := srv.Handler()

	// 1. Unauthenticated request to /console redirects to /login?return_to=/console
	{
		req := httptest.NewRequest("GET", "/console", nil)
		w := httptest.NewRecorder()
		handler.ServeHTTP(w, req)

		if w.Code != http.StatusFound {
			t.Fatalf("expected 302 Found redirect, got %d", w.Code)
		}
		loc := w.Header().Get("Location")
		if loc != "/login?return_to=/console" {
			t.Fatalf("expected redirect to /login?return_to=/console, got %q", loc)
		}
	}

	// 2. Fetch registration page to obtain CSRF cookie
	reqRegView := httptest.NewRequest("GET", "/register", nil)
	wRegView := httptest.NewRecorder()
	handler.ServeHTTP(wRegView, reqRegView)

	var csrfCookie *http.Cookie
	for _, c := range wRegView.Result().Cookies() {
		if c.Name == middleware.CSRFCookieName {
			csrfCookie = c
			break
		}
	}
	if csrfCookie == nil {
		t.Fatal("expected CSRF cookie on /register")
	}

	// 3. Register user via POST /register
	regForm := url.Values{
		"name":             {"Bob Developer"},
		"email":            {"bob@example.com"},
		"password":         {"SuperSecretPassword123!"},
		"password_confirm": {"SuperSecretPassword123!"},
		"csrf_token":       {csrfCookie.Value},
	}
	reqRegSubmit := httptest.NewRequest("POST", "/register", strings.NewReader(regForm.Encode()))
	reqRegSubmit.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	reqRegSubmit.AddCookie(csrfCookie)
	wRegSubmit := httptest.NewRecorder()
	handler.ServeHTTP(wRegSubmit, reqRegSubmit)

	// Successful registration redirects or sets session
	if wRegSubmit.Code != http.StatusSeeOther && wRegSubmit.Code != http.StatusFound && wRegSubmit.Code != http.StatusOK {
		t.Fatalf("expected redirect or OK on register, got %d: %s", wRegSubmit.Code, wRegSubmit.Body.String())
	}

	user, err := userStore.GetUserByEmail(context.Background(), "bob@example.com")
	if err != nil || user == nil {
		t.Fatalf("expected user to be created in UserStore: %v", err)
	}

	// 4. Login with registered user via POST /login
	loginForm := url.Values{
		"email":      {"bob@example.com"},
		"password":   {"SuperSecretPassword123!"},
		"csrf_token": {csrfCookie.Value},
	}
	reqLogin := httptest.NewRequest("POST", "/login", strings.NewReader(loginForm.Encode()))
	reqLogin.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	reqLogin.AddCookie(csrfCookie)
	wLogin := httptest.NewRecorder()
	handler.ServeHTTP(wLogin, reqLogin)

	if wLogin.Code != http.StatusSeeOther && wLogin.Code != http.StatusFound {
		t.Fatalf("expected 303 SeeOther or 302 Found redirect on login, got %d: %s", wLogin.Code, wLogin.Body.String())
	}

	var sessionCookie *http.Cookie
	for _, c := range wLogin.Result().Cookies() {
		if c.Name == "krewire_session" {
			sessionCookie = c
			break
		}
	}
	if sessionCookie == nil || sessionCookie.Value == "" {
		t.Fatal("expected krewire_session cookie after successful login")
	}

	// Verify session cookie attributes: HttpOnly; Path=/; SameSite=Lax
	if !sessionCookie.HttpOnly {
		t.Errorf("session cookie must be HttpOnly")
	}
	if sessionCookie.Path != "/" {
		t.Errorf("expected session cookie path '/', got %q", sessionCookie.Path)
	}
	if sessionCookie.SameSite != http.SameSiteLaxMode {
		t.Errorf("expected SameSite=Lax, got %v", sessionCookie.SameSite)
	}

	// Verify session exists in SessionStore
	sess, err := sessionStore.Get(context.Background(), sessionCookie.Value)
	if err != nil || sess == nil {
		t.Fatalf("expected valid session in SessionStore: %v", err)
	}

	// 5. Access /console with session cookie -> 200 OK
	reqConsole := httptest.NewRequest("GET", "/console", nil)
	reqConsole.AddCookie(sessionCookie)
	wConsole := httptest.NewRecorder()
	handler.ServeHTTP(wConsole, reqConsole)

	if wConsole.Code != http.StatusOK {
		t.Fatalf("expected 200 OK on /console with session, got %d", wConsole.Code)
	}
	body := wConsole.Body.String()
	if !strings.Contains(body, "Krewire Cloud Console") {
		t.Errorf("expected console dashboard page, got %s", body)
	}
}

func TestWebConsole_2FAInvalidTokenBlockedAndAudited(t *testing.T) {
	srv, userStore, _, auditLedger := setupConsoleServer(t)
	handler := srv.Handler()

	// Seed user with 2FA enabled
	hash, _ := identity.HashPassword("Password123!")
	user := &identity.User{
		Email:        "mfa-user@example.com",
		Name:         "MFA User",
		TenantID:     "ten_mfa",
		Roles:        []string{"developer"},
		PasswordHash: hash,
		MFAEnabled:   true,
		MFASecret:    "JBSWY3DPEHPK3PXP", // Base32 test secret
	}
	if err := userStore.CreateUser(context.Background(), user); err != nil {
		t.Fatalf("failed to create user: %v", err)
	}

	// 1. Get CSRF cookie
	reqGet := httptest.NewRequest("GET", "/login", nil)
	wGet := httptest.NewRecorder()
	handler.ServeHTTP(wGet, reqGet)

	var csrfCookie *http.Cookie
	for _, c := range wGet.Result().Cookies() {
		if c.Name == middleware.CSRFCookieName {
			csrfCookie = c
			break
		}
	}

	// 2. Login triggers 2FA challenge redirect
	loginForm := url.Values{
		"email":      {"mfa-user@example.com"},
		"password":   {"Password123!"},
		"csrf_token": {csrfCookie.Value},
	}
	reqLogin := httptest.NewRequest("POST", "/login", strings.NewReader(loginForm.Encode()))
	reqLogin.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	reqLogin.AddCookie(csrfCookie)
	wLogin := httptest.NewRecorder()
	handler.ServeHTTP(wLogin, reqLogin)

	if wLogin.Code != http.StatusSeeOther && wLogin.Code != http.StatusFound {
		t.Fatalf("expected 303 SeeOther or 302 Found redirect to 2FA challenge, got %d", wLogin.Code)
	}
	loc := wLogin.Header().Get("Location")
	if !strings.HasPrefix(loc, "/2fa/challenge?token=") {
		t.Fatalf("expected redirect to /2fa/challenge?token=..., got %q", loc)
	}
	token := strings.TrimPrefix(loc, "/2fa/challenge?token=")

	// 3. Submit INVALID TOTP code -> 401 Unauthorized and blocked
	challengeForm := url.Values{
		"token":      {token},
		"code":       {"000000"}, // invalid TOTP code
		"csrf_token": {csrfCookie.Value},
	}
	reqChallenge := httptest.NewRequest("POST", "/2fa/challenge", strings.NewReader(challengeForm.Encode()))
	reqChallenge.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	reqChallenge.AddCookie(csrfCookie)
	wChallenge := httptest.NewRecorder()
	handler.ServeHTTP(wChallenge, reqChallenge)

	if wChallenge.Code != http.StatusUnauthorized {
		t.Fatalf("expected 401 Unauthorized on invalid TOTP, got %d", wChallenge.Code)
	}

	// 4. Verify audit ledger captured security event
	events, err := auditLedger.Query(context.Background(), audit.Filter{
		Action: "auth.mfa.challenge",
	})
	if err != nil {
		t.Fatalf("failed to query audit ledger: %v", err)
	}
	if len(events) == 0 {
		t.Fatalf("expected audit event for failed 2FA challenge, got 0")
	}
	if events[len(events)-1].Status != "failure" {
		t.Errorf("expected audit event status failure, got %s", events[len(events)-1].Status)
	}
}

// MockProvider implements sso.Provider for testing SSO flow.
type MockProvider struct {
	name string
}

func (m *MockProvider) Name() string { return m.name }
func (m *MockProvider) AuthCodeURL(state string, opts ...sso.AuthCodeOption) string {
	return "https://accounts.google.com/o/oauth2/v2/auth?state=" + state
}
func (m *MockProvider) Exchange(ctx context.Context, code string) (*sso.TokenResponse, error) {
	return &sso.TokenResponse{
		AccessToken: "mock-access-token-12345",
		TokenType:   "Bearer",
		ExpiresIn:   3600,
	}, nil
}
func (m *MockProvider) UserInfo(ctx context.Context, accessToken string) (*sso.SSOUser, error) {
	return &sso.SSOUser{
		ID:       "google_user_999",
		Email:    "sso-developer@example.com",
		Name:     "SSO Developer",
		Provider: m.name,
	}, nil
}

func TestWebConsole_SSOProviderFlow(t *testing.T) {
	srv, userStore, sessionStore, _ := setupConsoleServer(t)
	handler := srv.Handler()

	srv.RegisterSSOProvider("google", &MockProvider{name: "google"})

	// 1. Initiate SSO redirect: GET /auth/sso/google
	reqSSO := httptest.NewRequest("GET", "/auth/sso/google", nil)
	wSSO := httptest.NewRecorder()
	handler.ServeHTTP(wSSO, reqSSO)

	if wSSO.Code != http.StatusFound {
		t.Fatalf("expected 302 Found, got %d", wSSO.Code)
	}
	authURL := wSSO.Header().Get("Location")
	if !strings.HasPrefix(authURL, "https://accounts.google.com/o/oauth2/v2/auth?state=") {
		t.Fatalf("unexpected SSO redirect URL: %q", authURL)
	}

	state := strings.TrimPrefix(authURL, "https://accounts.google.com/o/oauth2/v2/auth?state=")

	// 2. Callback from provider with valid state and code: GET /auth/sso/google/callback
	callbackURL := "/auth/sso/google/callback?code=mock-auth-code&state=" + state
	reqCallback := httptest.NewRequest("GET", callbackURL, nil)
	wCallback := httptest.NewRecorder()
	handler.ServeHTTP(wCallback, reqCallback)

	if wCallback.Code != http.StatusFound {
		t.Fatalf("expected 302 redirect to /console, got %d: %s", wCallback.Code, wCallback.Body.String())
	}
	if wCallback.Header().Get("Location") != "/console" {
		t.Errorf("expected redirect to /console, got %q", wCallback.Header().Get("Location"))
	}

	// Verify session cookie set
	var sessionCookie *http.Cookie
	for _, c := range wCallback.Result().Cookies() {
		if c.Name == "krewire_session" {
			sessionCookie = c
			break
		}
	}
	if sessionCookie == nil {
		t.Fatal("expected session cookie set after SSO callback")
	}

	// Verify user created in UserStore
	user, err := userStore.GetUserByEmail(context.Background(), "sso-developer@example.com")
	if err != nil || user == nil {
		t.Fatalf("expected user created by SSO callback: %v", err)
	}
	if user.Name != "SSO Developer" {
		t.Errorf("expected user name 'SSO Developer', got %q", user.Name)
	}

	// Verify session created in SessionStore
	sess, err := sessionStore.Get(context.Background(), sessionCookie.Value)
	if err != nil || sess == nil {
		t.Fatalf("expected session in SessionStore: %v", err)
	}
	if sess.UserID != user.ID {
		t.Errorf("expected session user ID %s, got %s", user.ID, sess.UserID)
	}
}
