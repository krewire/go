package webauth

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	kweb "github.com/krewire/krewire/web"
	"github.com/krewire/services/auth/identity"
)

func TestWebAuth_StaticAssetsAndDesignSystemCompliance(t *testing.T) {
	userStore := identity.NewMemoryUserStore()
	sessionStore := identity.NewMemorySessionStore()
	resetStore := identity.NewMemoryResetTokenStore()
	h := NewHandler(Config{
		BrandName:       "Krewire ID",
		UserStore:       userStore,
		SessionStore:    sessionStore,
		ResetTokenStore: resetStore,
	})
	router := kweb.NewRouter()
	h.RegisterRoutes(router)

	// 1. Verify canonical stylesheet
	recCSS := httptest.NewRecorder()
	reqCSS := httptest.NewRequest(http.MethodGet, "/static/krewire.css", nil)
	router.ServeHTTP(recCSS, reqCSS)
	if recCSS.Code != http.StatusOK {
		t.Fatalf("expected /static/krewire.css to return 200, got %d", recCSS.Code)
	}
	if ct := recCSS.Header().Get("Content-Type"); !strings.Contains(ct, "text/css") {
		t.Errorf("expected text/css Content-Type, got %q", ct)
	}
	css := recCSS.Body.String()
	for _, token := range []string{":root", ".container", ".flex"} {
		if !strings.Contains(css, token) {
			t.Errorf("expected canonical stylesheet to define %q", token)
		}
	}

	// 2. Verify SVG & ICO favicons
	recSVG := httptest.NewRecorder()
	reqSVG := httptest.NewRequest(http.MethodGet, "/favicon.svg", nil)
	router.ServeHTTP(recSVG, reqSVG)
	if recSVG.Code != http.StatusOK {
		t.Fatalf("expected /favicon.svg to return 200, got %d", recSVG.Code)
	}
	if ct := recSVG.Header().Get("Content-Type"); !strings.Contains(ct, "image/svg+xml") {
		t.Errorf("expected image/svg+xml Content-Type, got %q", ct)
	}

	recICO := httptest.NewRecorder()
	reqICO := httptest.NewRequest(http.MethodGet, "/favicon.ico", nil)
	router.ServeHTTP(recICO, reqICO)
	if recICO.Code != http.StatusOK {
		t.Fatalf("expected /favicon.ico to return 200, got %d", recICO.Code)
	}
	if ct := recICO.Header().Get("Content-Type"); !strings.Contains(ct, "image/x-icon") {
		t.Errorf("expected image/x-icon Content-Type, got %q", ct)
	}

	// Create dummy user and session for authenticated views
	user, session := signedInSession(t, userStore, sessionStore)
	resetToken, _ := resetStore.CreateToken(context.Background(), user.ID, user.Email, time.Hour)

	if err := h.putChallenge(context.Background(), "test_chal", &PendingChallenge{
		UserID:    user.ID,
		ReturnTo:  "/account",
		ExpiresAt: time.Now().Add(5 * time.Minute),
	}); err != nil {
		t.Fatalf("putChallenge: %v", err)
	}

	// 3. Verify zero custom <style> tags and 100% Krewire UI compliance across ALL web views
	routesToTest := []struct {
		path          string
		authenticated bool
	}{
		{"/login", false},
		{"/register", false},
		{"/forgot-password", false},
		{"/reset-password?token=" + resetToken, false},
		{"/2fa/challenge?token=test_chal", false},
		{"/2fa/setup", true},
		{"/logout", true},
		{"/account", true},
	}

	for _, tc := range routesToTest {
		t.Run(tc.path, func(t *testing.T) {
			rec := httptest.NewRecorder()
			req := httptest.NewRequest(http.MethodGet, tc.path, nil)
			if tc.authenticated {
				req.AddCookie(&http.Cookie{
					Name:  "krewire_session",
					Value: session.ID,
				})
			}
			router.ServeHTTP(rec, req)
			if rec.Code != http.StatusOK {
				t.Fatalf("expected %s to return 200, got %d", tc.path, rec.Code)
			}
			body := rec.Body.String()
			if strings.Contains(body, "<style>") || strings.Contains(body, "<style ") {
				t.Errorf("expected ZERO <style> tags on %s, found custom inline styles", tc.path)
			}
			if !strings.Contains(body, "/static/krewire.css") {
				t.Errorf("expected link to canonical /static/krewire.css bundle on %s", tc.path)
			}
			if !strings.Contains(body, "brand-logo-svg") {
				t.Errorf("expected official Krewire SVG bird logo vector on %s", tc.path)
			}
			if strings.Contains(body, "◈") {
				t.Errorf("expected legacy diamond symbol '◈' to be completely removed on %s", tc.path)
			}
			if strings.Contains(body, "Dogfooding Krewire UI") {
				t.Errorf("expected vanity text 'Dogfooding Krewire UI' to be removed on %s", tc.path)
			}
			if !strings.Contains(body, "brand-badge") {
				t.Errorf("expected Krewire green/cyan brand-badge on %s", tc.path)
			}
		})
	}
}
