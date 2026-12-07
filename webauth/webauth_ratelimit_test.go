package webauth

import (
	"context"
	"net/http"
	"net/url"
	"testing"
	"time"

	"github.com/krewire/services/auth/identity"
	"github.com/krewire/services/auth/state"
)

func rateLimitedMux(t *testing.T, rl RateLimitConfig) (*http.ServeMux, identity.UserStore) {
	t.Helper()
	users := identity.NewMemoryUserStore()
	h := NewHandler(Config{
		UserStore:       users,
		SessionStore:    identity.NewMemorySessionStore(),
		ResetTokenStore: identity.NewMemoryResetTokenStore(),
		RateLimit:       rl,
	})
	mux := http.NewServeMux()
	h.RegisterRoutes(mux)
	hash, _ := identity.HashPassword("CorrectHorse1!")
	if err := users.CreateUser(context.Background(), &identity.User{Email: "victim@example.com", Name: "V", PasswordHash: hash}); err != nil {
		t.Fatal(err)
	}
	return mux, users
}

func postFrom(mux *http.ServeMux, ip, target string, form url.Values) *http.Response {
	req := formRequest(target, form)
	req.RemoteAddr = ip
	addCSRF(req)
	return serve(mux, req).Result()
}

func TestRateLimit_LoginPerAccount(t *testing.T) {
	mux, _ := rateLimitedMux(t, RateLimitConfig{PerAccount: 3, PerIP: 100})
	bad := url.Values{"email": {"victim@example.com"}, "password": {"wrong-password"}}
	for i := 0; i < 3; i++ {
		// Distinct source addresses: the account limit applies regardless.
		if resp := postFrom(mux, "198.51.100."+string(rune('1'+i))+":1000", "/login", bad); resp.StatusCode != http.StatusUnauthorized {
			t.Fatalf("attempt %d: expected 401, got %d", i+1, resp.StatusCode)
		}
	}
	resp := postFrom(mux, "203.0.113.9:1000", "/login", url.Values{"email": {"VICTIM@example.com"}, "password": {"CorrectHorse1!"}})
	if resp.StatusCode != http.StatusTooManyRequests || resp.Header.Get("Retry-After") == "" {
		t.Fatalf("expected 429 with Retry-After once the account limit is reached, got %d", resp.StatusCode)
	}
}

func TestRateLimit_LoginPerIPAndSuccessResetsAccount(t *testing.T) {
	mux, _ := rateLimitedMux(t, RateLimitConfig{PerAccount: 2, PerIP: 3})
	const ip = "192.0.2.50:4321"

	// A failure followed by a success clears the per-account counter.
	postFrom(mux, ip, "/login", url.Values{"email": {"victim@example.com"}, "password": {"wrong-password"}})
	if resp := postFrom(mux, ip, "/login", url.Values{"email": {"victim@example.com"}, "password": {"CorrectHorse1!"}}); resp.StatusCode != http.StatusSeeOther {
		t.Fatalf("expected successful login, got %d", resp.StatusCode)
	}
	postFrom(mux, ip, "/login", url.Values{"email": {"victim@example.com"}, "password": {"wrong-password"}})

	// Spraying other accounts from one address hits the per-IP limit
	// (two failures above plus one more).
	postFrom(mux, "192.0.2.50:9999", "/login", url.Values{"email": {"other@example.com"}, "password": {"x-password"}})
	if resp := postFrom(mux, ip, "/login", url.Values{"email": {"third@example.com"}, "password": {"x-password"}}); resp.StatusCode != http.StatusTooManyRequests {
		t.Fatalf("expected per-IP 429 (port must not matter), got %d", resp.StatusCode)
	}
}

func TestRateLimit_RegisterForgotAndReset(t *testing.T) {
	mux, _ := rateLimitedMux(t, RateLimitConfig{PerAccount: 2, PerIP: 2})
	const ip = "192.0.2.60:1"

	for i := 0; i < 2; i++ {
		postFrom(mux, ip, "/register", url.Values{"name": {"n"}, "email": {"r@example.com"}, "password": {"short"}, "password_confirm": {"short"}})
	}
	if resp := postFrom(mux, ip, "/register", url.Values{}); resp.StatusCode != http.StatusTooManyRequests {
		t.Fatalf("register: expected 429, got %d", resp.StatusCode)
	}

	for i := 0; i < 2; i++ {
		postFrom(mux, "192.0.2.61:1", "/forgot-password", url.Values{"email": {"victim@example.com"}})
	}
	if resp := postFrom(mux, "192.0.2.62:1", "/forgot-password", url.Values{"email": {"victim@example.com"}}); resp.StatusCode != http.StatusTooManyRequests {
		t.Fatalf("forgot-password: expected per-account 429, got %d", resp.StatusCode)
	}

	for i := 0; i < 2; i++ {
		postFrom(mux, "192.0.2.63:1", "/reset-password", url.Values{"token": {"bogus"}, "password": {"NewPassword1!"}, "password_confirm": {"NewPassword1!"}})
	}
	if resp := postFrom(mux, "192.0.2.63:1", "/reset-password", url.Values{"token": {"bogus"}, "password": {"NewPassword1!"}, "password_confirm": {"NewPassword1!"}}); resp.StatusCode != http.StatusTooManyRequests {
		t.Fatalf("reset-password: expected 429, got %d", resp.StatusCode)
	}
}

func TestRateLimit_TwoFactorPerUserAcrossChallenges(t *testing.T) {
	mux, users := rateLimitedMux(t, RateLimitConfig{PerAccount: 3, PerIP: 100})
	u, _ := users.GetUserByEmail(context.Background(), "victim@example.com")
	secret, _ := identity.GenerateTOTPSecret()
	_ = users.SetMFA(context.Background(), u.ID, true, secret)

	newChallenge := func() string {
		resp := postFrom(mux, "192.0.2.70:1", "/login", url.Values{"email": {"victim@example.com"}, "password": {"CorrectHorse1!"}})
		loc, _ := url.Parse(resp.Header.Get("Location"))
		return loc.Query().Get("token")
	}
	// Wrong codes spread over fresh password sign-ins still count per user.
	for i := 0; i < 3; i++ {
		postFrom(mux, "192.0.2.70:1", "/2fa/challenge", url.Values{"token": {newChallenge()}, "code": {"000000"}})
	}
	code, _ := identity.GenerateCode(secret, time.Now())
	resp := postFrom(mux, "192.0.2.70:1", "/2fa/challenge", url.Values{"token": {newChallenge()}, "code": {code}})
	if resp.StatusCode != http.StatusTooManyRequests {
		t.Fatalf("expected 429 after per-user 2FA limit, got %d", resp.StatusCode)
	}
}

func TestRateLimit_Disabled(t *testing.T) {
	mux, _ := rateLimitedMux(t, RateLimitConfig{Disabled: true, PerAccount: 1})
	for i := 0; i < 5; i++ {
		if resp := postFrom(mux, "192.0.2.80:1", "/login", url.Values{"email": {"victim@example.com"}, "password": {"wrong-password"}}); resp.StatusCode != http.StatusUnauthorized {
			t.Fatalf("attempt %d: expected 401 with limiting disabled, got %d", i+1, resp.StatusCode)
		}
	}
}

func TestAttemptLimiter_WindowExpiry(t *testing.T) {
	store := state.NewMemory()
	now := time.Unix(1_700_000_000, 0)
	store.SetClock(func() time.Time { return now })
	l := newAttemptLimiter(store, "test", 1, time.Minute)
	ctx := context.Background()
	l.hit(ctx, "k")
	if b, wait, err := l.blocked(ctx, "k"); err != nil || !b || wait != time.Minute {
		t.Fatalf("expected blocked for a minute, got %v %v %v", b, wait, err)
	}
	now = now.Add(time.Minute)
	if b, _, _ := l.blocked(ctx, "k"); b {
		t.Fatal("expected window to expire")
	}
}
