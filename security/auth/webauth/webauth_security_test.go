package webauth

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
	"time"

	"pkg.krewire.com/go/security/auth/identity"
)

func postTo(mux *http.ServeMux, target string, form url.Values) *httptest.ResponseRecorder {
	req := httptest.NewRequest(http.MethodPost, target, strings.NewReader(form.Encode()))
	addCSRF(req)
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	w := httptest.NewRecorder()
	mux.ServeHTTP(w, req)
	return w
}

// startMFALogin registers a user with TOTP enabled and returns the 2FA
// challenge token issued after a correct password.
func startMFALogin(t *testing.T, mux *http.ServeMux, users identity.UserStore) (token, secret string) {
	t.Helper()
	postTo(mux, "/register", url.Values{
		"name": {"Mfa User"}, "email": {"mfa@example.com"},
		"password": {"CorrectHorse1!"}, "password_confirm": {"CorrectHorse1!"},
	})
	u, err := users.GetUserByEmail(context.Background(), "mfa@example.com")
	if err != nil {
		t.Fatalf("lookup user: %v", err)
	}
	secret, _ = identity.GenerateTOTPSecret()
	if err := users.SetMFA(context.Background(), u.ID, true, secret); err != nil {
		t.Fatalf("enable mfa: %v", err)
	}

	w := postTo(mux, "/login", url.Values{"email": {"mfa@example.com"}, "password": {"CorrectHorse1!"}})
	loc, _ := url.Parse(w.Result().Header.Get("Location"))
	if loc == nil || loc.Path != "/2fa/challenge" {
		t.Fatalf("expected 2FA challenge redirect, got %q", w.Result().Header.Get("Location"))
	}
	return loc.Query().Get("token"), secret
}

// challengeTokenFrom extracts the re-issued challenge token from a retry page.
func challengeTokenFrom(body string) string {
	const marker = `name="token" value="`
	i := strings.Index(body, marker)
	if i < 0 {
		return ""
	}
	rest := body[i+len(marker):]
	return rest[:strings.Index(rest, `"`)]
}

func TestTwoFactorChallenge_LocksAfterMaxAttempts(t *testing.T) {
	_, mux, users, sessions, _, _ := setupTestAuth(t)
	token, secret := startMFALogin(t, mux, users)

	for attempt := 1; attempt < MaxTwoFactorAttempts; attempt++ {
		w := postTo(mux, "/2fa/challenge", url.Values{"token": {token}, "code": {"000000"}})
		if w.Code != http.StatusUnauthorized {
			t.Fatalf("attempt %d: expected 401 retry page, got %d", attempt, w.Code)
		}
		token = challengeTokenFrom(w.Body.String())
		if token == "" {
			t.Fatalf("attempt %d: retry page carries no challenge token", attempt)
		}
	}

	// The final wrong code discards the challenge.
	w := postTo(mux, "/2fa/challenge", url.Values{"token": {token}, "code": {"000000"}})
	if w.Code != http.StatusSeeOther || w.Result().Header.Get("Location") != "/login" {
		t.Fatalf("expected redirect to /login after %d failures, got %d %q",
			MaxTwoFactorAttempts, w.Code, w.Result().Header.Get("Location"))
	}

	// No token survives, so even the correct code cannot complete this login.
	code, _ := identity.GenerateCode(secret, time.Now().UTC())
	w = postTo(mux, "/2fa/challenge", url.Values{"token": {token}, "code": {code}})
	if w.Result().Header.Get("Location") != "/login" {
		t.Fatalf("locked challenge was reusable: %d %q", w.Code, w.Result().Header.Get("Location"))
	}
	for _, c := range w.Result().Cookies() {
		if c.Name == "test_session" && c.Value != "" {
			if _, err := sessions.Get(context.Background(), c.Value); err == nil {
				t.Fatal("session issued for a locked 2FA challenge")
			}
		}
	}
}

func TestTwoFactorChallenge_ExpiredIsRejected(t *testing.T) {
	h, mux, _, _, _, _ := setupTestAuth(t)

	if err := h.putChallenge(context.Background(), "stale", &PendingChallenge{UserID: "usr_x", ExpiresAt: time.Now().UTC().Add(-time.Minute)}); err != nil {
		t.Fatal(err)
	}
	w := postTo(mux, "/2fa/challenge", url.Values{"token": {"stale"}, "code": {"000000"}})
	if w.Result().Header.Get("Location") != "/login" {
		t.Fatalf("expired challenge accepted: %d %q", w.Code, w.Result().Header.Get("Location"))
	}
	// Challenges are not stored under their bearer token.
	if _, err := h.stateStore.Get(context.Background(), "stale"); err == nil {
		t.Fatal("challenge stored under the raw token")
	}
}

func TestForgotPassword_ResetLinkUsesIssuer(t *testing.T) {
	var body string
	users := identity.NewMemoryUserStore()
	h := NewHandler(Config{
		UserStore:       users,
		SessionStore:    identity.NewMemorySessionStore(),
		ResetTokenStore: identity.NewMemoryResetTokenStore(),
		Issuer:          "https://id.example.test/",
		EmailSender: func(_, _, b string) error {
			body = b
			return nil
		},
	})
	mux := http.NewServeMux()
	h.RegisterRoutes(mux)

	postTo(mux, "/register", url.Values{
		"name": {"Reset User"}, "email": {"reset@example.com"},
		"password": {"CorrectHorse1!"}, "password_confirm": {"CorrectHorse1!"},
	})
	postTo(mux, "/forgot-password", url.Values{"email": {"reset@example.com"}})

	if !strings.Contains(body, "https://id.example.test/reset-password?token=") {
		t.Fatalf("reset e-mail lacks an absolute link: %q", body)
	}
}

type captureLogger struct {
	logs []string
}

func (c *captureLogger) Warn(msg string, args ...any) {
	c.logs = append(c.logs, fmt.Sprintf("WARN: %s %v", msg, args))
}

func (c *captureLogger) Error(msg string, args ...any) {
	c.logs = append(c.logs, fmt.Sprintf("ERROR: %s %v", msg, args))
}

func TestForgotPassword_LogAndAuditRedaction(t *testing.T) {
	users := identity.NewMemoryUserStore()
	cl := &captureLogger{}
	var capturedEmailBody string

	h := NewHandler(Config{
		UserStore:       users,
		SessionStore:    identity.NewMemorySessionStore(),
		ResetTokenStore: identity.NewMemoryResetTokenStore(),
		Issuer:          "https://id.example.test/",
		Logger:          cl,
		EmailSender: func(toEmail, subject, body string) error {
			capturedEmailBody = body
			// Simulate delivery failure to trigger warning logger
			return errors.New("simulated mail drop")
		},
	})
	mux := http.NewServeMux()
	h.RegisterRoutes(mux)

	postTo(mux, "/register", url.Values{
		"name": {"Audit User"}, "email": {"audit@example.com"},
		"password": {"CorrectHorse1!"}, "password_confirm": {"CorrectHorse1!"},
	})
	postTo(mux, "/forgot-password", url.Values{"email": {"audit@example.com"}})

	// Extract the actual raw token from the captured body to verify it never appears in logs
	tokenPrefix := "?token="
	idx := strings.Index(capturedEmailBody, tokenPrefix)
	if idx < 0 {
		t.Fatalf("expected token in email body, got: %s", capturedEmailBody)
	}
	rawToken := strings.Fields(capturedEmailBody[idx+len(tokenPrefix):])[0]

	if len(cl.logs) == 0 {
		t.Fatal("expected warnings in logger on dispatch failure, got none")
	}

	for _, logLine := range cl.logs {
		if strings.Contains(logLine, rawToken) {
			t.Fatalf("logger leaked reset token %q: %s", rawToken, logLine)
		}
		if strings.Contains(logLine, capturedEmailBody) {
			t.Fatalf("logger leaked email body: %s", logLine)
		}
	}
}

// testCSRFToken is the double-submit token the tests present.
const testCSRFToken = "test-csrf-token"

// addCSRF attaches a matching CSRF cookie and header to a form request.
func addCSRF(req *http.Request) {
	req.AddCookie(&http.Cookie{Name: "krewire_csrf", Value: testCSRFToken})
	req.Header.Set("X-CSRF-Token", testCSRFToken)
}
