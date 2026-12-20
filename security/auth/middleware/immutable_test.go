package middleware_test

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"pkg.krewire.com/go/security/auth/identity"
	"pkg.krewire.com/go/security/auth/middleware"
)

func TestImmutableSuperadminGuard(t *testing.T) {
	ctx := context.Background()
	users := identity.NewMemoryUserStore()
	sessions := identity.NewMemorySessionStore()

	super := &identity.User{
		TenantID: "default",
		Email:    "admin@krewire.com",
		Roles:    []string{"superadmin"},
		Status:   "active",
	}
	_ = users.CreateUser(ctx, super)

	superSess := &identity.Session{
		ID:        "sess_super",
		UserID:    super.ID,
		TenantID:  "default",
		Roles:     []string{"superadmin"},
		ExpiresAt: time.Now().Add(time.Hour),
	}
	_ = sessions.Create(ctx, superSess)

	okHandler := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusOK)
	})
	guarded := middleware.ImmutableSuperadminGuard(sessions, users, "admin@krewire.com")(okHandler)

	// 1. Login & logout remain allowed for superadmin (both direct and /v1/auth prefixed).
	for _, path := range []string{"/login", "/logout", "/2fa/challenge", "/v1/auth/login", "/v1/auth/logout", "/v1/auth/2fa/challenge"} {
		req := httptest.NewRequest(http.MethodPost, path, strings.NewReader("email=admin@krewire.com"))
		req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
		rec := httptest.NewRecorder()
		guarded.ServeHTTP(rec, req)
		if rec.Code != http.StatusOK {
			t.Fatalf("expected %s to be allowed, got %d", path, rec.Code)
		}
	}

	// 2. Forgot-password targeting protected email is blocked.
	reqForgot := httptest.NewRequest(http.MethodPost, "/forgot-password", strings.NewReader("email=admin@krewire.com"))
	reqForgot.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	recForgot := httptest.NewRecorder()
	guarded.ServeHTTP(recForgot, reqForgot)
	if recForgot.Code != http.StatusForbidden {
		t.Fatalf("expected 403 for superadmin /forgot-password, got %d", recForgot.Code)
	}

	// 3. Authenticated superadmin mutation (e.g. /2fa/setup or /api/v1/users) is blocked.
	reqMFA := httptest.NewRequest(http.MethodPost, "/2fa/setup", nil)
	reqMFA.Header.Set("Authorization", "Bearer "+superSess.ID)
	recMFA := httptest.NewRecorder()
	guarded.ServeHTTP(recMFA, reqMFA)
	if recMFA.Code != http.StatusForbidden {
		t.Fatalf("expected 403 for superadmin /2fa/setup, got %d", recMFA.Code)
	}

	// 4. Regular user /forgot-password passes through with intact body.
	reqReg := httptest.NewRequest(http.MethodPost, "/forgot-password", strings.NewReader("email=user@krewire.com"))
	reqReg.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	recReg := httptest.NewRecorder()
	guarded.ServeHTTP(recReg, reqReg)
	if recReg.Code != http.StatusOK {
		t.Fatalf("expected 200 for regular user /forgot-password, got %d", recReg.Code)
	}
}
