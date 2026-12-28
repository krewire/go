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

	var events []middleware.RogueSuperAdminEvent
	inspect := func(enabled bool) http.Handler {
		return middleware.GlobalSuperAdmin(middleware.SuperAdminConfig{
			Enabled:         enabled,
			SuperAdminEmail: "admin@krewire.com",
			Users:           users,
			Sessions:        sessions,
			OnRogueDetected: func(ev middleware.RogueSuperAdminEvent) {
				events = append(events, ev)
			},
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

	// 2. Rogue account with DB superadmin role is stripped, suspended, session revoked, and rejected.
	reqRogue := httptest.NewRequest(http.MethodGet, "/", nil)
	reqRogue.AddCookie(&http.Cookie{Name: "krewire_session", Value: "sess_rogue"})
	recRogue := httptest.NewRecorder()
	inspect(true).ServeHTTP(recRogue, reqRogue)
	if recRogue.Code != http.StatusForbidden {
		t.Fatalf("rogue superadmin got %d, want 403", recRogue.Code)
	}
	if len(events) != 1 || events[0].Email != "rogue@krewire.com" {
		t.Fatalf("expected 1 rogue event for rogue@krewire.com, got %+v", events)
	}
	updatedRogue, _ := users.GetUserByID(ctx, rogueUser.ID)
	if updatedRogue.Status != "suspended" || updatedRogue.IsSuperAdmin || slices.Contains(updatedRogue.Roles, "superadmin") {
		t.Fatalf("rogue user not quarantined: %+v", updatedRogue)
	}
	if _, err := sessions.Get(ctx, "sess_rogue"); err == nil {
		t.Fatal("expected rogue session to be revoked")
	}

	// 3. When toggle Enabled=false, even the designated superadmin has IsSuperAdmin=false.
	recOff := httptest.NewRecorder()
	inspect(false).ServeHTTP(recOff, reqAdmin)
	if recOff.Code != http.StatusForbidden {
		t.Fatalf("superadmin with toggle disabled got %d, want 403", recOff.Code)
	}
}

func TestQuarantineRogueSuperAdminsScan(t *testing.T) {
	ctx := context.Background()
	users := identity.NewMemoryUserStore()
	sessions := identity.NewMemorySessionStore()

	legit := &identity.User{TenantID: "default", Email: "admin@krewire.com", IsSuperAdmin: true, Roles: []string{"superadmin"}, Status: "active"}
	rogue := &identity.User{TenantID: "t2", Email: "intruder@krewire.com", IsSuperAdmin: true, Roles: []string{"superadmin", "developer"}, Status: "active"}
	_ = users.CreateUser(ctx, legit)
	_ = users.CreateUser(ctx, rogue)
	_ = sessions.Create(ctx, &identity.Session{ID: "s_rogue", UserID: rogue.ID, ExpiresAt: time.Now().Add(time.Hour)})

	events, err := middleware.QuarantineRogueSuperAdmins(ctx, users, sessions, "admin@krewire.com", nil)
	if err != nil {
		t.Fatalf("QuarantineRogueSuperAdmins: %v", err)
	}
	if len(events) != 1 || events[0].Email != "intruder@krewire.com" {
		t.Fatalf("events = %+v, want 1 event for intruder@krewire.com", events)
	}
	gotLegit, _ := users.GetUserByID(ctx, legit.ID)
	if gotLegit.Status != "active" || !gotLegit.IsSuperAdmin {
		t.Fatalf("legit superadmin altered: %+v", gotLegit)
	}
	gotRogue, _ := users.GetUserByID(ctx, rogue.ID)
	if gotRogue.Status != "suspended" || gotRogue.IsSuperAdmin || slices.Contains(gotRogue.Roles, "superadmin") {
		t.Fatalf("rogue superadmin not quarantined: %+v", gotRogue)
	}
	if _, err := sessions.Get(ctx, "s_rogue"); err == nil {
		t.Fatal("expected rogue session revoked by startup scan")
	}
}

func TestPermanentHashedSuperAdminLicense(t *testing.T) {
	ctx := context.Background()
	users := identity.NewMemoryUserStore()
	sessions := identity.NewMemorySessionStore()

	appKey, signingKey, err := identity.GenerateLicenseKeyPair()
	if err != nil {
		t.Fatalf("GenerateLicenseKeyPair: %v", err)
	}
	otherKey, _, err := identity.GenerateLicenseKeyPair()
	if err != nil {
		t.Fatalf("GenerateLicenseKeyPair: %v", err)
	}
	plain, err := identity.SignLicense("admin@krewire.com", identity.TierPlatform, signingKey)
	if err != nil {
		t.Fatalf("SignLicense: %v", err)
	}
	adminUser := &identity.User{
		TenantID:     "default",
		Email:        "admin@krewire.com",
		IsSuperAdmin: true,
		Status:       "active",
	}
	_ = users.CreateUser(ctx, adminUser)
	_ = sessions.Create(ctx, &identity.Session{ID: "s_admin", UserID: adminUser.ID, ExpiresAt: time.Now().Add(time.Hour)})

	makeHandler := func(appKey, key string) http.Handler {
		return middleware.GlobalSuperAdmin(middleware.SuperAdminConfig{
			Enabled:         true,
			SuperAdminEmail: "admin@krewire.com",
			AppKey:          appKey,
			LicenseKey:      key,
			RequireLicense:  true,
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

	req := httptest.NewRequest(http.MethodGet, "/", nil)
	req.AddCookie(&http.Cookie{Name: "krewire_session", Value: "s_admin"})

	// 1. Valid permanent license for matching APP_KEY succeeds.
	recOK := httptest.NewRecorder()
	makeHandler(appKey, plain).ServeHTTP(recOK, req)
	if recOK.Code != http.StatusOK {
		t.Fatalf("valid permanent license got %d, want 200", recOK.Code)
	}

	// 2. Wrong APP_KEY rejects even with the same license key.
	recWrongSys := httptest.NewRecorder()
	makeHandler(otherKey, plain).ServeHTTP(recWrongSys, req)
	if recWrongSys.Code != http.StatusForbidden {
		t.Fatalf("wrong APP_KEY got %d, want 403", recWrongSys.Code)
	}

	// 3. Forged/wrong license key rejects.
	recForged := httptest.NewRecorder()
	makeHandler(appKey, "krw_lic_forged").ServeHTTP(recForged, req)
	if recForged.Code != http.StatusForbidden {
		t.Fatalf("forged license got %d, want 403", recForged.Code)
	}
}
