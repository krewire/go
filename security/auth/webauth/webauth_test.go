package webauth

import (
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
	"time"

	"pkg.krewire.com/go/security/auth/identity"
)

func setupTestAuth(t *testing.T) (*Handler, *http.ServeMux, identity.UserStore, identity.SessionStore, identity.ResetTokenStore, *[]string) {
	userStore := identity.NewMemoryUserStore()
	sessionStore := identity.NewMemorySessionStore()
	resetStore := identity.NewMemoryResetTokenStore()

	var sentEmails []string
	sender := func(toEmail, subject, body string) error {
		sentEmails = append(sentEmails, toEmail+":"+subject+":"+body)
		return nil
	}

	handler := NewHandler(Config{
		BrandName:       "Krewire Platform",
		DefaultTenantID: "ten_test",
		UserStore:       userStore,
		SessionStore:    sessionStore,
		ResetTokenStore: resetStore,
		CookieName:      "test_session",
		SessionDuration: 24 * time.Hour,
		LoginRedirect:   "/app",
		EmailSender:     sender,
	})

	mux := http.NewServeMux()
	handler.RegisterRoutes(mux)

	return handler, mux, userStore, sessionStore, resetStore, &sentEmails
}

func TestWebAuth_FullFlow(t *testing.T) {
	ctx := context.Background()
	_, mux, userStore, sessionStore, _, sentEmails := setupTestAuth(t)

	// 1. GET /login -> returns HTML page
	req := httptest.NewRequest("GET", "/login", nil)
	w := httptest.NewRecorder()
	mux.ServeHTTP(w, req)

	resp := w.Result()
	body, _ := io.ReadAll(resp.Body)
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("expected 200 OK, got %d", resp.StatusCode)
	}
	if !strings.Contains(string(body), "Masuk ke Akun Anda") {
		t.Fatalf("expected login title in HTML body")
	}

	// 2. POST /register -> create new user
	regForm := url.Values{
		"name":             {"John Doe"},
		"email":            {"john@example.com"},
		"password":         {"Secr3tPassword!"},
		"password_confirm": {"Secr3tPassword!"},
	}
	req = httptest.NewRequest("POST", "/register", strings.NewReader(regForm.Encode()))
	addCSRF(req)
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	w = httptest.NewRecorder()
	mux.ServeHTTP(w, req)

	resp = w.Result()
	if resp.StatusCode != http.StatusSeeOther || resp.Header.Get("Location") != "/login?registered=1" {
		t.Fatalf("expected 303 redirect to /login?registered=1, got %d (loc: %s)", resp.StatusCode, resp.Header.Get("Location"))
	}

	// 3. POST /login with invalid password -> 401
	loginBad := url.Values{
		"email":    {"john@example.com"},
		"password": {"WrongPassword!"},
	}
	req = httptest.NewRequest("POST", "/login", strings.NewReader(loginBad.Encode()))
	addCSRF(req)
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	w = httptest.NewRecorder()
	mux.ServeHTTP(w, req)
	if w.Result().StatusCode != http.StatusUnauthorized {
		t.Fatalf("expected 401 for bad password, got %d", w.Result().StatusCode)
	}

	// 4. POST /login with correct password -> sets session cookie & redirects
	loginGood := url.Values{
		"email":    {"john@example.com"},
		"password": {"Secr3tPassword!"},
	}
	req = httptest.NewRequest("POST", "/login", strings.NewReader(loginGood.Encode()))
	addCSRF(req)
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	w = httptest.NewRecorder()
	mux.ServeHTTP(w, req)

	resp = w.Result()
	if resp.StatusCode != http.StatusSeeOther || resp.Header.Get("Location") != "/app" {
		t.Fatalf("expected 303 redirect to /app, got %d (loc: %s)", resp.StatusCode, resp.Header.Get("Location"))
	}

	var sessionCookie *http.Cookie
	for _, c := range resp.Cookies() {
		if c.Name == "test_session" {
			sessionCookie = c
			break
		}
	}
	if sessionCookie == nil || sessionCookie.Value == "" {
		t.Fatalf("expected session cookie to be set")
	}

	// Verify session exists in store
	sess, err := sessionStore.Get(ctx, sessionCookie.Value)
	if err != nil || sess.UserID == "" {
		t.Fatalf("expected session in store, got error: %v", err)
	}

	// 5. POST /logout -> clears cookie
	req = httptest.NewRequest("POST", "/logout", nil)
	addCSRF(req)
	req.AddCookie(sessionCookie)
	w = httptest.NewRecorder()
	mux.ServeHTTP(w, req)

	resp = w.Result()
	if resp.StatusCode != http.StatusSeeOther || resp.Header.Get("Location") != "/login" {
		t.Fatalf("expected 303 redirect to /login, got %d", resp.StatusCode)
	}
	// Verify deleted in store
	_, err = sessionStore.Get(ctx, sessionCookie.Value)
	if err == nil {
		t.Fatalf("expected session to be deleted from store")
	}

	// 6. Forgot Password Flow
	forgotForm := url.Values{"email": {"john@example.com"}}
	req = httptest.NewRequest("POST", "/forgot-password", strings.NewReader(forgotForm.Encode()))
	addCSRF(req)
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	w = httptest.NewRecorder()
	mux.ServeHTTP(w, req)

	if len(*sentEmails) != 1 {
		t.Fatalf("expected 1 email sent, got %d", len(*sentEmails))
	}
	emailMsg := (*sentEmails)[0]
	if !strings.Contains(emailMsg, "john@example.com") || !strings.Contains(emailMsg, "/reset-password?token=") {
		t.Fatalf("unexpected email format: %s", emailMsg)
	}

	// Extract token from email
	idx := strings.Index(emailMsg, "token=")
	tokenPart := emailMsg[idx+6:]
	token := strings.Fields(tokenPart)[0]

	// 7. GET /reset-password?token=... -> 200 OK
	req = httptest.NewRequest("GET", "/reset-password?token="+token, nil)
	w = httptest.NewRecorder()
	mux.ServeHTTP(w, req)
	if w.Result().StatusCode != http.StatusOK {
		t.Fatalf("expected 200 OK on valid reset token, got %d", w.Result().StatusCode)
	}

	// 8. POST /reset-password -> submit new password
	resetForm := url.Values{
		"token":            {token},
		"password":         {"BrandNewPassword123!"},
		"password_confirm": {"BrandNewPassword123!"},
	}
	req = httptest.NewRequest("POST", "/reset-password", strings.NewReader(resetForm.Encode()))
	addCSRF(req)
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	w = httptest.NewRecorder()
	mux.ServeHTTP(w, req)

	resp = w.Result()
	if resp.StatusCode != http.StatusSeeOther || resp.Header.Get("Location") != "/login?reset=1" {
		t.Fatalf("expected 303 redirect to /login?reset=1, got %d", resp.StatusCode)
	}

	// 9. Login with new password succeeds
	loginNew := url.Values{
		"email":    {"john@example.com"},
		"password": {"BrandNewPassword123!"},
	}
	req = httptest.NewRequest("POST", "/login", strings.NewReader(loginNew.Encode()))
	addCSRF(req)
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	w = httptest.NewRecorder()
	mux.ServeHTTP(w, req)
	if w.Result().StatusCode != http.StatusSeeOther {
		t.Fatalf("expected 303 for new password, got %d", w.Result().StatusCode)
	}

	// 10. Test 2FA Flow
	u, _ := userStore.GetUserByEmail(ctx, "john@example.com")
	totpSecret, _ := identity.GenerateTOTPSecret()
	_ = userStore.SetMFA(ctx, u.ID, true, totpSecret)

	// Login triggers 2FA redirect
	req = httptest.NewRequest("POST", "/login", strings.NewReader(loginNew.Encode()))
	addCSRF(req)
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	w = httptest.NewRecorder()
	mux.ServeHTTP(w, req)

	resp = w.Result()
	loc := resp.Header.Get("Location")
	if resp.StatusCode != http.StatusSeeOther || !strings.HasPrefix(loc, "/2fa/challenge?token=") {
		t.Fatalf("expected redirect to /2fa/challenge, got loc: %s", loc)
	}

	challengeToken := strings.TrimPrefix(loc, "/2fa/challenge?token=")

	// Compute valid TOTP code
	code, _ := identity.GenerateCode(totpSecret, time.Now().UTC())

	// Submit 2FA code
	twoFAForm := url.Values{
		"token": {challengeToken},
		"code":  {code},
	}
	req = httptest.NewRequest("POST", "/2fa/challenge", strings.NewReader(twoFAForm.Encode()))
	addCSRF(req)
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	w = httptest.NewRecorder()
	mux.ServeHTTP(w, req)

	resp = w.Result()
	if resp.StatusCode != http.StatusSeeOther || resp.Header.Get("Location") != "/app" {
		t.Fatalf("expected 303 to /app after 2FA, got %d (loc: %s)", resp.StatusCode, resp.Header.Get("Location"))
	}
}

func TestWebAuth_EdgeCases(t *testing.T) {
	_, mux, userStore, _, resetStore, _ := setupTestAuth(t)

	// 1. Password mismatch on register
	mismatchForm := url.Values{
		"name":             {"Bob"},
		"email":            {"bob@example.com"},
		"password":         {"Password123!"},
		"password_confirm": {"MismatchPassword!"},
	}
	req := httptest.NewRequest("POST", "/register", strings.NewReader(mismatchForm.Encode()))
	addCSRF(req)
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	w := httptest.NewRecorder()
	mux.ServeHTTP(w, req)
	if w.Result().StatusCode != http.StatusBadRequest {
		t.Fatalf("expected 400 for password mismatch, got %d", w.Result().StatusCode)
	}

	// 2. Too short password
	shortForm := url.Values{
		"name":             {"Bob"},
		"email":            {"bob@example.com"},
		"password":         {"short"},
		"password_confirm": {"short"},
	}
	req = httptest.NewRequest("POST", "/register", strings.NewReader(shortForm.Encode()))
	addCSRF(req)
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	w = httptest.NewRecorder()
	mux.ServeHTTP(w, req)
	if w.Result().StatusCode != http.StatusBadRequest {
		t.Fatalf("expected 400 for short password, got %d", w.Result().StatusCode)
	}

	// 3. Suspended account login rejection
	hash, _ := identity.HashPassword("GoodPassword123!")
	_ = userStore.CreateUser(context.Background(), &identity.User{
		Email:        "suspended@example.com",
		PasswordHash: hash,
		Status:       "suspended",
	})
	suspForm := url.Values{
		"email":    {"suspended@example.com"},
		"password": {"GoodPassword123!"},
	}
	req = httptest.NewRequest("POST", "/login", strings.NewReader(suspForm.Encode()))
	addCSRF(req)
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	w = httptest.NewRecorder()
	mux.ServeHTTP(w, req)
	if w.Result().StatusCode != http.StatusUnauthorized {
		t.Fatalf("expected 401 for suspended account, got %d", w.Result().StatusCode)
	}

	// 4. Invalid reset token rejection
	badResetForm := url.Values{
		"token":            {"invalid-token"},
		"password":         {"BrandNewPass123!"},
		"password_confirm": {"BrandNewPass123!"},
	}
	req = httptest.NewRequest("POST", "/reset-password", strings.NewReader(badResetForm.Encode()))
	addCSRF(req)
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	w = httptest.NewRecorder()
	mux.ServeHTTP(w, req)
	if w.Result().StatusCode != http.StatusBadRequest {
		t.Fatalf("expected 400 for invalid reset token, got %d", w.Result().StatusCode)
	}

	// 5. GET /2fa/setup without a session sends the browser to sign in
	req = httptest.NewRequest("GET", "/2fa/setup", nil)
	w = httptest.NewRecorder()
	mux.ServeHTTP(w, req)
	if w.Result().StatusCode != http.StatusSeeOther || w.Result().Header.Get("Location") != "/login?return_to=%2F2fa%2Fsetup" {
		t.Fatalf("expected redirect to sign-in for 2FA setup, got %d %q", w.Result().StatusCode, w.Result().Header.Get("Location"))
	}

	_ = resetStore
}

func TestWebAuth_OpenRedirectAnd2FAReturnTo(t *testing.T) {
	ctx := context.Background()
	_, mux, userStore, _, _, _ := setupTestAuth(t)

	// Register user
	regForm := url.Values{
		"name":             {"Alice Safe"},
		"email":            {"alice@example.com"},
		"password":         {"SafePassword123!"},
		"password_confirm": {"SafePassword123!"},
	}
	req := httptest.NewRequest("POST", "/register", strings.NewReader(regForm.Encode()))
	addCSRF(req)
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	w := httptest.NewRecorder()
	mux.ServeHTTP(w, req)

	// Test invalid / malicious return_to values
	maliciousReturnTos := []string{
		"//evil.com",
		"//evil.com/path",
		`/\evil.com`,
		`/foo\bar`,
		"https://evil.com",
		"http://evil.com/login",
		"javascript:alert(1)",
		"data:text/html;base64,PHNjcmlwdD4=",
	}

	for _, mal := range maliciousReturnTos {
		loginForm := url.Values{
			"email":     {"alice@example.com"},
			"password":  {"SafePassword123!"},
			"return_to": {mal},
		}
		req = httptest.NewRequest("POST", "/login", strings.NewReader(loginForm.Encode()))
		addCSRF(req)
		req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
		w = httptest.NewRecorder()
		mux.ServeHTTP(w, req)

		resp := w.Result()
		if resp.StatusCode != http.StatusSeeOther {
			t.Fatalf("expected 303 redirect, got %d for return_to=%q", resp.StatusCode, mal)
		}
		loc := resp.Header.Get("Location")
		if loc != "/app" {
			t.Errorf("open redirect vulnerability: expected fallback to /app for return_to=%q, got %q", mal, loc)
		}
	}

	// Test valid relative return_to
	validReturnTos := []string{
		"/dashboard",
		"/settings/profile",
		"/org/123/projects?tab=overview",
	}

	for _, valid := range validReturnTos {
		loginForm := url.Values{
			"email":     {"alice@example.com"},
			"password":  {"SafePassword123!"},
			"return_to": {valid},
		}
		req = httptest.NewRequest("POST", "/login", strings.NewReader(loginForm.Encode()))
		addCSRF(req)
		req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
		w = httptest.NewRecorder()
		mux.ServeHTTP(w, req)

		resp := w.Result()
		loc := resp.Header.Get("Location")
		if loc != valid {
			t.Errorf("expected redirect to valid return_to %q, got %q", valid, loc)
		}
	}

	// Test 2FA preservation of return_to
	u, err := userStore.GetUserByEmail(ctx, "alice@example.com")
	if err != nil {
		t.Fatalf("failed to get user: %v", err)
	}
	totpSecret, _ := identity.GenerateTOTPSecret()
	_ = userStore.SetMFA(ctx, u.ID, true, totpSecret)

	expectedTarget := "/reports/financial-2026"
	loginWith2FA := url.Values{
		"email":     {"alice@example.com"},
		"password":  {"SafePassword123!"},
		"return_to": {expectedTarget},
	}
	req = httptest.NewRequest("POST", "/login", strings.NewReader(loginWith2FA.Encode()))
	addCSRF(req)
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	w = httptest.NewRecorder()
	mux.ServeHTTP(w, req)

	resp := w.Result()
	loc := resp.Header.Get("Location")
	if resp.StatusCode != http.StatusSeeOther || !strings.Contains(loc, "/2fa/challenge?token=") {
		t.Fatalf("expected redirect to /2fa/challenge, got loc: %s", loc)
	}
	if !strings.Contains(loc, "return_to="+url.QueryEscape(expectedTarget)) {
		t.Fatalf("expected return_to query parameter preserved in redirect, got loc: %s", loc)
	}

	uParsed, _ := url.Parse(loc)
	challengeToken := uParsed.Query().Get("token")
	code, _ := identity.GenerateCode(totpSecret, time.Now().UTC())

	challengeForm := url.Values{
		"token":     {challengeToken},
		"code":      {code},
		"return_to": {expectedTarget},
	}
	req = httptest.NewRequest("POST", "/2fa/challenge", strings.NewReader(challengeForm.Encode()))
	addCSRF(req)
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	w = httptest.NewRecorder()
	mux.ServeHTTP(w, req)

	resp = w.Result()
	if resp.StatusCode != http.StatusSeeOther || resp.Header.Get("Location") != expectedTarget {
		t.Fatalf("expected 303 redirect to %s after 2FA challenge, got %d (loc: %s)", expectedTarget, resp.StatusCode, resp.Header.Get("Location"))
	}
}
