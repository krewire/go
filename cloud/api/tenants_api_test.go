package api

import (
	"bytes"
	"context"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"pkg.krewire.com/go/security/auth/identity"
	"pkg.krewire.com/go/security/auth/rbac"
)

func createTestSession(t *testing.T, store identity.SessionStore, id, tenantID string, roles ...string) *identity.Session {
	t.Helper()
	sess := &identity.Session{
		ID:        id,
		TenantID:  tenantID,
		UserID:    "user_" + id,
		Roles:     roles,
		ExpiresAt: time.Now().UTC().Add(time.Hour),
	}
	if err := store.Create(context.Background(), sess); err != nil {
		t.Fatalf("create session: %v", err)
	}
	return sess
}

func TestAPI_CreateTenant_RequiresTenantPermission(t *testing.T) {
	srv, sessionStore, _, store := setupAuthServer(t, false)
	handler := srv.Handler()
	home := store.CreateTenant("Home", "free")

	cases := []struct {
		name string
		role string
		want int
	}{
		{"developer", rbac.RoleDeveloper.Name, http.StatusForbidden},
		{"org_admin", rbac.RoleOrgAdmin.Name, http.StatusForbidden},
		{"viewer", rbac.RoleViewer.Name, http.StatusForbidden},
		{"superadmin", rbac.RoleSuperAdmin.Name, http.StatusCreated},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			sess := createTestSession(t, sessionStore, "sess_tenant_"+tc.name, home.ID, tc.role)
			req := httptest.NewRequest("POST", "/api/v1/tenants", bytes.NewReader([]byte(`{"name":"New Org"}`)))
			req.Header.Set("Authorization", "Bearer "+sess.ID)
			w := httptest.NewRecorder()
			handler.ServeHTTP(w, req)
			if w.Code != tc.want {
				t.Fatalf("expected %d for %s, got %d: %s", tc.want, tc.role, w.Code, w.Body.String())
			}
		})
	}
}

func TestAPI_CreateTenant_UnauthenticatedReturns401(t *testing.T) {
	srv, _, _, _ := setupAuthServer(t, false)
	req := httptest.NewRequest("POST", "/api/v1/tenants", bytes.NewReader([]byte(`{"name":"x"}`)))
	w := httptest.NewRecorder()
	srv.Handler().ServeHTTP(w, req)
	if w.Code != http.StatusUnauthorized {
		t.Fatalf("expected 401, got %d: %s", w.Code, w.Body.String())
	}
}

func TestAPI_CreateTenant_DevSessionCannotCreateTenants(t *testing.T) {
	srv, _, _, _ := setupAuthServer(t, true)
	req := httptest.NewRequest("POST", "/api/v1/tenants", bytes.NewReader([]byte(`{"name":"x"}`)))
	w := httptest.NewRecorder()
	srv.Handler().ServeHTTP(w, req)
	if w.Code != http.StatusForbidden {
		t.Fatalf("expected 403 for implicit developer session, got %d: %s", w.Code, w.Body.String())
	}
}
