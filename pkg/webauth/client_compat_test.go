package webauth

import (
	"context"
	"io"
	"net/http"
	"net/http/cookiejar"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"

	"github.com/krewire/auth/pkg/identity"
	kauth "github.com/krewire/krewire/pkg/auth"
)

// TestCoreClientCompatibility drives the daemon routes the way products do
// through github.com/krewire/krewire/pkg/auth: browser redirects to
// LoginURL/LogoutURL and server-side VerifySession against /api/userinfo.
func TestCoreClientCompatibility(t *testing.T) {
	users := identity.NewMemoryUserStore()
	sessions := identity.NewMemorySessionStore()
	h := NewHandler(Config{UserStore: users, SessionStore: sessions, LoginRedirect: "/account"})
	mux := http.NewServeMux()
	h.RegisterRoutes(mux)
	srv := httptest.NewServer(mux)
	defer srv.Close()

	hash, _ := identity.HashPassword("CorrectHorse1!")
	_ = users.CreateUser(context.Background(), &identity.User{Email: "client@example.com", Name: "C", PasswordHash: hash, Roles: []string{"developer"}})

	client := kauth.NewClient(srv.URL, kauth.WithCacheTTL(0))
	jar, _ := cookiejar.New(nil)
	browser := &http.Client{Jar: jar, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}

	// 1. Browser follows LoginURL, submits the rendered form (CSRF token and
	// same-origin Origin header, as a real browser would send).
	resp, err := browser.Get(client.LoginURL("/after"))
	if err != nil || resp.StatusCode != http.StatusOK {
		t.Fatalf("GET LoginURL: %v %v", resp.StatusCode, err)
	}
	page, _ := io.ReadAll(resp.Body)
	resp.Body.Close()
	form := url.Values{
		"csrf_token": {hiddenField(string(page), "csrf_token")},
		"return_to":  {hiddenField(string(page), "return_to")},
		"email":      {"client@example.com"},
		"password":   {"CorrectHorse1!"},
	}
	req, _ := http.NewRequest(http.MethodPost, srv.URL+"/login", strings.NewReader(form.Encode()))
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	req.Header.Set("Origin", srv.URL)
	resp, err = browser.Do(req)
	if err != nil || resp.StatusCode != http.StatusSeeOther || resp.Header.Get("Location") != "/after" {
		t.Fatalf("POST /login: %v %v %q", resp.StatusCode, err, resp.Header.Get("Location"))
	}
	resp.Body.Close()
	srvURL, _ := url.Parse(srv.URL)
	var token string
	for _, c := range jar.Cookies(srvURL) {
		if c.Name == "krewire_session" {
			token = c.Value
		}
	}
	if token == "" {
		t.Fatal("no session cookie after sign-in")
	}

	// 2. Product verifies the session server-side.
	user, err := client.VerifySession(context.Background(), token)
	if err != nil || user.Email != "client@example.com" || user.SessionID != token {
		t.Fatalf("VerifySession: %+v %v", user, err)
	}

	// 3. LogoutURL (GET) shows a confirmation and keeps the session.
	resp, err = browser.Get(client.LogoutURL("/bye"))
	if err != nil || resp.StatusCode != http.StatusOK {
		t.Fatalf("GET LogoutURL: %v %v", resp.StatusCode, err)
	}
	page, _ = io.ReadAll(resp.Body)
	resp.Body.Close()
	if _, err := client.VerifySession(context.Background(), token); err != nil {
		t.Fatalf("GET logout must not end the session: %v", err)
	}

	// 4. Confirming POSTs with the CSRF token and ends the session.
	form = url.Values{"csrf_token": {hiddenField(string(page), "csrf_token")}, "return_to": {hiddenField(string(page), "return_to")}}
	req, _ = http.NewRequest(http.MethodPost, srv.URL+"/logout", strings.NewReader(form.Encode()))
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	req.Header.Set("Origin", srv.URL)
	resp, err = browser.Do(req)
	if err != nil || resp.StatusCode != http.StatusSeeOther || resp.Header.Get("Location") != "/bye" {
		t.Fatalf("POST /logout: %v %v", resp.StatusCode, err)
	}
	resp.Body.Close()
	if _, err := client.VerifySession(context.Background(), token); err == nil {
		t.Fatal("session still valid after logout")
	}
}
