package webauth

import (
	"context"
	"net/http"
	"net/http/httptest"
	"net/url"
	"regexp"
	"strings"
	"sync"
	"testing"
	"time"

	"pkg.krewire.com/go/security/auth/identity"
)

var reBackupCode = regexp.MustCompile(`[0-9A-F]{5}-[0-9A-F]{5}`)

func withSession(req *http.Request, sess *identity.Session) *http.Request {
	req.AddCookie(&http.Cookie{Name: "test_session", Value: sess.ID})
	return req
}

func TestTwoFactorSetup_RequiresSessionAndEnrolsSignedInUser(t *testing.T) {
	_, mux, users, sessions, _, _ := setupTestAuth(t)
	user, sess := signedInSession(t, users, sessions)

	// A POST without a session cannot enrol anyone.
	req := formRequest("/2fa/setup", url.Values{"secret": {"JBSWY3DPEHPK3PXPJBSWY3DP"}, "code": {"000000"}})
	addCSRF(req)
	if w := serve(mux, req); w.Code != http.StatusSeeOther {
		t.Fatalf("expected redirect to sign-in, got %d", w.Code)
	}

	w := serve(mux, withSession(httptest.NewRequest(http.MethodGet, "/2fa/setup", nil), sess))
	if w.Code != http.StatusOK {
		t.Fatalf("GET /2fa/setup with session: %d", w.Code)
	}
	body := w.Body.String()
	secret := hiddenField(body, "secret")
	if secret == "" || !strings.Contains(body, url.PathEscape(user.Email)) {
		t.Fatalf("expected a secret and a provisioning URI naming the user's e-mail")
	}
	if reBackupCode.MatchString(body) {
		t.Fatal("backup codes must not be shown before enrolment succeeds")
	}

	// Wrong code: nothing changes.
	req = withSession(formRequest("/2fa/setup", url.Values{"secret": {secret}, "code": {"000000"}}), sess)
	addCSRF(req)
	if w := serve(mux, req); w.Code != http.StatusBadRequest {
		t.Fatalf("expected 400 for wrong code, got %d", w.Code)
	}

	code, _ := identity.GenerateCode(secret, time.Now())
	req = withSession(formRequest("/2fa/setup", url.Values{"secret": {secret}, "code": {code}}), sess)
	addCSRF(req)
	w = serve(mux, req)
	if w.Code != http.StatusOK {
		t.Fatalf("expected enrolment page, got %d", w.Code)
	}
	codes := reBackupCode.FindAllString(w.Body.String(), -1)
	if len(codes) != 8 {
		t.Fatalf("expected 8 backup codes after enrolment, got %d", len(codes))
	}
	got, _ := users.GetUserByID(context.Background(), user.ID)
	if !got.MFAEnabled || got.MFASecret != secret {
		t.Fatalf("expected MFA enabled with the verified secret")
	}

	// An active secret cannot be replaced through setup.
	other, _ := identity.GenerateTOTPSecret()
	otherCode, _ := identity.GenerateCode(other, time.Now())
	req = withSession(formRequest("/2fa/setup", url.Values{"secret": {other}, "code": {otherCode}}), sess)
	addCSRF(req)
	if w := serve(mux, req); w.Code != http.StatusConflict {
		t.Fatalf("expected 409 when MFA is already enabled, got %d", w.Code)
	}
	if got, _ := users.GetUserByID(context.Background(), user.ID); got.MFASecret != secret {
		t.Fatal("active TOTP secret was replaced")
	}
}

func TestTwoFactorChallenge_AcceptsBackupCodeOnce(t *testing.T) {
	_, mux, users, sessions, _, _ := setupTestAuth(t)
	user, sess := signedInSession(t, users, sessions)

	secret, _ := identity.GenerateTOTPSecret()
	code, _ := identity.GenerateCode(secret, time.Now())
	req := withSession(formRequest("/2fa/setup", url.Values{"secret": {secret}, "code": {code}}), sess)
	addCSRF(req)
	codes := reBackupCode.FindAllString(serve(mux, req).Body.String(), -1)
	if len(codes) == 0 {
		t.Fatal("no backup codes issued")
	}

	challenge := func() string {
		resp := postFrom(mux, "192.0.2.90:1", "/login", url.Values{"email": {user.Email}, "password": {"CorrectHorse1!"}})
		loc, _ := url.Parse(resp.Header.Get("Location"))
		return loc.Query().Get("token")
	}

	// Lower case and without the dash still matches.
	typed := strings.ToLower(strings.ReplaceAll(codes[0], "-", ""))
	resp := postFrom(mux, "192.0.2.90:1", "/2fa/challenge", url.Values{"token": {challenge()}, "code": {typed}})
	if resp.StatusCode != http.StatusSeeOther || resp.Header.Get("Location") != "/app" {
		t.Fatalf("backup code sign-in: %d %q", resp.StatusCode, resp.Header.Get("Location"))
	}

	resp = postFrom(mux, "192.0.2.90:1", "/2fa/challenge", url.Values{"token": {challenge()}, "code": {codes[0]}})
	if resp.StatusCode != http.StatusUnauthorized {
		t.Fatalf("reused backup code must be rejected, got %d", resp.StatusCode)
	}
}

func TestTwoFactorChallenge_RejectsReplayedTOTPCode(t *testing.T) {
	_, mux, users, sessions, _, _ := setupTestAuth(t)
	user, sess := signedInSession(t, users, sessions)

	secret, _ := identity.GenerateTOTPSecret()
	code, _ := identity.GenerateCode(secret, time.Now())
	req := withSession(formRequest("/2fa/setup", url.Values{"secret": {secret}, "code": {code}}), sess)
	addCSRF(req)
	if w := serve(mux, req); w.Code != http.StatusOK {
		t.Fatalf("enrolment failed: %d", w.Code)
	}

	challenge := func() string {
		resp := postFrom(mux, "192.0.2.91:1", "/login", url.Values{"email": {user.Email}, "password": {"CorrectHorse1!"}})
		loc, _ := url.Parse(resp.Header.Get("Location"))
		return loc.Query().Get("token")
	}

	// 1. Current step code: first use succeeds
	now := time.Now()
	currentCode, err := identity.GenerateCode(secret, now)
	if err != nil {
		t.Fatalf("GenerateCode: %v", err)
	}

	resp := postFrom(mux, "192.0.2.91:1", "/2fa/challenge", url.Values{"token": {challenge()}, "code": {currentCode}})
	if resp.StatusCode != http.StatusSeeOther || resp.Header.Get("Location") != "/app" {
		t.Fatalf("first TOTP sign-in failed: %d %q", resp.StatusCode, resp.Header.Get("Location"))
	}

	// 2. Replay of current step code: must be rejected
	resp = postFrom(mux, "192.0.2.91:1", "/2fa/challenge", url.Values{"token": {challenge()}, "code": {currentCode}})
	if resp.StatusCode != http.StatusUnauthorized {
		t.Fatalf("replayed TOTP code must be rejected with 401, got %d", resp.StatusCode)
	}

	// Skew codes are derived from the clock just before use: password
	// hashing makes each sign-in slow (seconds under -race), so a step
	// computed from the start of the test can fall out of the ±1 window.
	// Steps already consumed above are skipped by waiting for the next one.
	used := map[int64]bool{now.Unix() / 30: true}
	skewCode := func(offset int64) string {
		t.Helper()
		for {
			n := time.Now()
			step := n.Unix()/30 + offset
			if !used[step] {
				used[step] = true
				c, err := identity.GenerateCode(secret, time.Unix(step*30, 0))
				if err != nil {
					t.Fatalf("GenerateCode: %v", err)
				}
				return c
			}
			time.Sleep(time.Until(time.Unix((n.Unix()/30+1)*30, 0)))
		}
	}

	// 3. Clock skew: previous step (-30s) code
	// First use of previous step succeeds
	tok := challenge()
	prevCode := skewCode(-1)
	resp = postFrom(mux, "192.0.2.91:1", "/2fa/challenge", url.Values{"token": {tok}, "code": {prevCode}})
	if resp.StatusCode != http.StatusSeeOther || resp.Header.Get("Location") != "/app" {
		t.Fatalf("backward clock-skew TOTP sign-in failed: %d %q", resp.StatusCode, resp.Header.Get("Location"))
	}
	// Replay of previous step rejected
	resp = postFrom(mux, "192.0.2.91:1", "/2fa/challenge", url.Values{"token": {challenge()}, "code": {prevCode}})
	if resp.StatusCode != http.StatusUnauthorized {
		t.Fatalf("replayed backward clock-skew TOTP must be rejected, got %d", resp.StatusCode)
	}

	// 4. Clock skew: next step (+30s) code
	// First use of next step succeeds
	tok = challenge()
	nextCode := skewCode(1)
	resp = postFrom(mux, "192.0.2.91:1", "/2fa/challenge", url.Values{"token": {tok}, "code": {nextCode}})
	if resp.StatusCode != http.StatusSeeOther || resp.Header.Get("Location") != "/app" {
		t.Fatalf("forward clock-skew TOTP sign-in failed: %d %q", resp.StatusCode, resp.Header.Get("Location"))
	}
	// Replay of next step rejected
	resp = postFrom(mux, "192.0.2.91:1", "/2fa/challenge", url.Values{"token": {challenge()}, "code": {nextCode}})
	if resp.StatusCode != http.StatusUnauthorized {
		t.Fatalf("replayed forward clock-skew TOTP must be rejected, got %d", resp.StatusCode)
	}
}

func TestTwoFactorChallenge_ConcurrentReplay(t *testing.T) {
	_, mux, users, sessions, _, _ := setupTestAuth(t)
	user, sess := signedInSession(t, users, sessions)

	secret, _ := identity.GenerateTOTPSecret()
	code, _ := identity.GenerateCode(secret, time.Now())
	req := withSession(formRequest("/2fa/setup", url.Values{"secret": {secret}, "code": {code}}), sess)
	addCSRF(req)
	if w := serve(mux, req); w.Code != http.StatusOK {
		t.Fatalf("enrolment failed: %d", w.Code)
	}

	challenge := func() string {
		resp := postFrom(mux, "192.0.2.92:1", "/login", url.Values{"email": {user.Email}, "password": {"CorrectHorse1!"}})
		loc, _ := url.Parse(resp.Header.Get("Location"))
		return loc.Query().Get("token")
	}

	token1 := challenge()
	token2 := challenge()

	now := time.Now()
	validCode, err := identity.GenerateCode(secret, now)
	if err != nil {
		t.Fatalf("GenerateCode: %v", err)
	}

	var statusCodes []int
	var mu sync.Mutex
	var wg sync.WaitGroup
	wg.Add(2)

	go func() {
		defer wg.Done()
		resp := postFrom(mux, "192.0.2.92:1", "/2fa/challenge", url.Values{"token": {token1}, "code": {validCode}})
		mu.Lock()
		statusCodes = append(statusCodes, resp.StatusCode)
		mu.Unlock()
	}()

	go func() {
		defer wg.Done()
		resp := postFrom(mux, "192.0.2.92:1", "/2fa/challenge", url.Values{"token": {token2}, "code": {validCode}})
		mu.Lock()
		statusCodes = append(statusCodes, resp.StatusCode)
		mu.Unlock()
	}()

	wg.Wait()

	var successCount, rejectedCount int
	for _, sc := range statusCodes {
		if sc == http.StatusSeeOther {
			successCount++
		} else if sc == http.StatusUnauthorized {
			rejectedCount++
		}
	}

	if successCount != 1 {
		t.Fatalf("expected exactly 1 successful authentication under concurrent submission, got %d (statuses: %v)", successCount, statusCodes)
	}
	if rejectedCount != 1 {
		t.Fatalf("expected 1 rejected replay under concurrent submission, got %d (statuses: %v)", rejectedCount, statusCodes)
	}
}

func TestSignup_ConfigurableAvailabilityAndRoles(t *testing.T) {
	newMux := func(cfg Config) (*http.ServeMux, identity.UserStore) {
		users := identity.NewMemoryUserStore()
		cfg.UserStore, cfg.SessionStore = users, identity.NewMemorySessionStore()
		h := NewHandler(cfg)
		mux := http.NewServeMux()
		h.RegisterRoutes(mux)
		return mux, users
	}
	form := url.Values{"name": {"N"}, "email": {"new@example.com"}, "password": {"LongEnough1!"}, "password_confirm": {"LongEnough1!"}}

	// Default: open registration with role developer.
	mux, users := newMux(Config{})
	if resp := postFrom(mux, "192.0.2.100:1", "/register", form); resp.StatusCode != http.StatusSeeOther {
		t.Fatalf("default registration: %d", resp.StatusCode)
	}
	if u, _ := users.GetUserByEmail(context.Background(), "new@example.com"); u == nil || len(u.Roles) != 1 || u.Roles[0] != "developer" {
		t.Fatalf("expected default role developer, got %+v", u)
	}

	// Custom roles.
	mux, users = newMux(Config{SignupRoles: []string{"viewer"}})
	postFrom(mux, "192.0.2.100:1", "/register", form)
	if u, _ := users.GetUserByEmail(context.Background(), "new@example.com"); u == nil || len(u.Roles) != 1 || u.Roles[0] != "viewer" {
		t.Fatalf("expected configured role viewer, got %+v", u)
	}

	// Disabled.
	mux, users = newMux(Config{DisableSignup: true})
	if resp := postFrom(mux, "192.0.2.100:1", "/register", form); resp.StatusCode != http.StatusForbidden {
		t.Fatalf("expected 403 when signup disabled, got %d", resp.StatusCode)
	}
	if _, err := users.GetUserByEmail(context.Background(), "new@example.com"); err == nil {
		t.Fatal("user created although signup is disabled")
	}
	w := serve(mux, httptest.NewRequest(http.MethodGet, "/register", nil))
	if w.Code != http.StatusForbidden || strings.Contains(w.Body.String(), `action="/register"`) {
		t.Fatalf("GET /register must not offer the form when disabled (%d)", w.Code)
	}
	if w := serve(mux, httptest.NewRequest(http.MethodGet, "/login", nil)); strings.Contains(w.Body.String(), `href="/register"`) {
		t.Fatal("login page still links to registration")
	}
}

func TestAccountPage_IsSignedInLanding(t *testing.T) {
	_, mux, users, sessions, _, _ := setupTestAuth(t)

	w := serve(mux, httptest.NewRequest(http.MethodGet, "/account", nil))
	if w.Code != http.StatusSeeOther || w.Header().Get("Location") != "/login?return_to=%2Faccount" {
		t.Fatalf("expected redirect to sign-in, got %d %q", w.Code, w.Header().Get("Location"))
	}

	user, sess := signedInSession(t, users, sessions)
	w = serve(mux, withSession(httptest.NewRequest(http.MethodGet, "/account", nil), sess))
	body := w.Body.String()
	if w.Code != http.StatusOK || !strings.Contains(body, user.Email) || !strings.Contains(body, `action="/logout"`) || hiddenField(body, "csrf_token") == "" {
		t.Fatalf("expected account page with e-mail and CSRF-protected logout form (%d)", w.Code)
	}

	// Signing in without return_to lands on the configured redirect, which
	// the daemon sets to /account.
	h := NewHandler(Config{UserStore: users, SessionStore: sessions, LoginRedirect: "/account"})
	daemonMux := http.NewServeMux()
	h.RegisterRoutes(daemonMux)
	resp := postFrom(daemonMux, "192.0.2.110:1", "/login", url.Values{"email": {user.Email}, "password": {"CorrectHorse1!"}})
	if resp.StatusCode != http.StatusSeeOther || resp.Header.Get("Location") != "/account" {
		t.Fatalf("expected landing on /account, got %d %q", resp.StatusCode, resp.Header.Get("Location"))
	}
}
