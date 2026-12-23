package middleware_test

import (
	"context"
	"net/http"
	"net/http/httptest"
	"slices"
	"testing"
	"time"

	"pkg.krewire.com/go/security/auth/identity"
	"pkg.krewire.com/go/security/auth/middleware"
)

func TestGlobalSuperAdminSingleToggle(t *testing.T) {
	ctx := context.Background()
	users := identity.NewMemoryUserStore()
	sessions := identity.NewMemorySessionStore()

	adminUser := &identity.User{
		TenantID: "default",
		Email:    "admin@krewire.com",
		Name:     "Admin",
		Roles:    []string{"org_admin"},
		Status:   "active",
	}
	if err := users.CreateUser(ctx, adminUser); err != nil {
		t.Fatal(err)
	}

	// Simulate a compromised/forged DB row claiming superadmin role for another user.
	rogueUser := &identity.User{
		TenantID:     "default",
		Email:        "rogue@krewire.com",
		Name:         "Rogue",
		Roles:        []string{"superadmin", "developer"},
		IsSuperAdmin: true,
		Status:       "active",
	}
	if err := users.CreateUser(ctx, rogueUser); err != nil {
		t.Fatal(err)
	}

	adminSess := &identity.Session{
		ID:        "sess_admin",
		UserID:    adminUser.ID,
		TenantID:  "default",
		Roles:     []string{"org_admin"},
		ExpiresAt: time.Now().Add(time.Hour),
	}
	rogueSess := &identity.Session{
		ID:           "sess_rogue",
		UserID:       rogueUser.ID,
		TenantID:     "default",
		Roles:        []string{"superadmin", "developer"},
		IsSuperAdmin: true,
		ExpiresAt:    time.Now().Add(time.Hour),
	}
	_ = sessions.Create(ctx, adminSess)
	_ = sessions.Create(ctx, rogueSess)

	inspect := func(enabled bool) http.Handler {
		return middleware.GlobalSuperAdmin(middleware.SuperAdminConfig{
			Enabled:         enabled,
			SuperAdminEmail: "admin@krewire.com",
			Users:           users,
			Sessions:        sessions,
		})(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if middleware.IsSuperAdmin(r.Context()) {
				w.WriteHeader(http.StatusOK)
			} else {
				w.WriteHeader(http.StatusForbidden)
			}
		}))
	}

	// 1. Designated superadmin gets IsSuperAdmin=true when toggle is enabled.
	reqAdmin := httptest.NewRequest(http.MethodGet, "/", nil)
	reqAdmin.AddCookie(&http.Cookie{Name: "krewire_session", Value: "sess_admin"})
	recAdmin := httptest.NewRecorder()
	inspect(true).ServeHTTP(recAdmin, reqAdmin)
	if recAdmin.Code != http.StatusOK {
		t.Fatalf("designated superadmin got %d, want 200", recAdmin.Code)
	}

	// 2. Second/rogue account with DB superadmin role is stripped and denied IsSuperAdmin.
	reqRogue := httptest.NewRequest(http.MethodGet, "/", nil)
	reqRogue.AddCookie(&http.Cookie{Name: "krewire_session", Value: "sess_rogue"})
	recRogue := httptest.NewRecorder()
	inspect(true).ServeHTTP(recRogue, reqRogue)
	if recRogue.Code != http.StatusForbidden {
		t.Fatalf("rogue superadmin got %d, want 403", recRogue.Code)
	}
	if rogueSess.IsSuperAdmin || slices.Contains(rogueSess.Roles, "superadmin") {
		t.Fatalf("expected rogue superadmin privileges stripped, got IsSuperAdmin=%v Roles=%v", rogueSess.IsSuperAdmin, rogueSess.Roles)
	}

	// 3. When toggle Enabled=false, even the designated superadmin has IsSuperAdmin=false.
	recOff := httptest.NewRecorder()
	inspect(false).ServeHTTP(recOff, reqAdmin)
	if recOff.Code != http.StatusForbidden {
		t.Fatalf("superadmin with toggle disabled got %d, want 403", recOff.Code)
	}
}
