package api

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/krewire/services/auth/identity"
	"github.com/krewire/services/auth/rbac"
	"github.com/krewire/services/cloud/billing"
	"github.com/krewire/services/cloud/controlplane"
	"github.com/krewire/services/cloud/gateway"
	"github.com/krewire/services/cloud/runner"
	"github.com/krewire/services/cloud/supervisor"
)

func setupAuthServer(t *testing.T, devAuth bool) (*Server, identity.SessionStore, *identity.TokenService, controlplane.Store) {
	t.Helper()
	store := controlplane.NewStore()
	sessionStore := identity.NewMemorySessionStore()
	tokenStore := identity.NewMemoryTokenStore()
	tokenService := identity.NewTokenService(tokenStore, nil)
	evaluator := rbac.NewEvaluator()

	srv := NewServer(Config{
		Store:        store,
		Builder:      runner.NewBuilder(),
		Supervisor:   supervisor.NewSupervisor(18000),
		Router:       gateway.NewRouter("krewire.dev"),
		Meter:        billing.NewMeter(),
		BaseDomain:   "krewire.dev",
		SessionStore: sessionStore,
		TokenService: tokenService,
		Evaluator:    evaluator,
		DevAuth:      devAuth,
		SourceRoot:   t.TempDir(),
	})
	return srv, sessionStore, tokenService, store
}

func TestAPI_Auth_UnauthenticatedReturns401(t *testing.T) {
	srv, _, _, _ := setupAuthServer(t, false)
	handler := srv.Handler()

	// 1. GET /api/v1/projects without auth -> 401
	{
		req := httptest.NewRequest("GET", "/api/v1/projects?tenant_id=t1", nil)
		w := httptest.NewRecorder()
		handler.ServeHTTP(w, req)
		if w.Code != http.StatusUnauthorized {
			t.Fatalf("expected 401 Unauthorized, got %d: %s", w.Code, w.Body.String())
		}
	}

	// 2. POST /api/v1/projects without auth -> 401
	{
		body := []byte(`{"name":"My App","slug":"my-app","kind":"app"}`)
		req := httptest.NewRequest("POST", "/api/v1/projects", bytes.NewReader(body))
		w := httptest.NewRecorder()
		handler.ServeHTTP(w, req)
		if w.Code != http.StatusUnauthorized {
			t.Fatalf("expected 401 Unauthorized, got %d: %s", w.Code, w.Body.String())
		}
	}

	// 3. POST /api/v1/deploy without auth -> 401
	{
		body := []byte(`{"project_id":"prj_1","commit_sha":"abc"}`)
		req := httptest.NewRequest("POST", "/api/v1/deploy", bytes.NewReader(body))
		w := httptest.NewRecorder()
		handler.ServeHTTP(w, req)
		if w.Code != http.StatusUnauthorized {
			t.Fatalf("expected 401 Unauthorized, got %d: %s", w.Code, w.Body.String())
		}
	}
}

func TestAPI_Auth_DeveloperCanDeployToOwnTenant(t *testing.T) {
	srv, sessionStore, _, store := setupAuthServer(t, false)
	handler := srv.Handler()

	tenant := store.CreateTenant("Nusantara Devs", "pro")

	// Create developer session for tenant
	sess := &identity.Session{
		ID:        "sess_dev1",
		TenantID:  tenant.ID,
		UserID:    "user_dev1",
		Roles:     []string{"developer"},
		ExpiresAt: time.Now().UTC().Add(1 * time.Hour),
	}
	if err := sessionStore.Create(context.Background(), sess); err != nil {
		t.Fatalf("create session: %v", err)
	}

	// 1. Create project
	projBody := []byte(`{"name":"Backend API","slug":"backend-api","kind":"app"}`)
	req := httptest.NewRequest("POST", "/api/v1/projects", bytes.NewReader(projBody))
	req.Header.Set("Authorization", "Bearer "+sess.ID)
	w := httptest.NewRecorder()
	handler.ServeHTTP(w, req)
	if w.Code != http.StatusCreated {
		t.Fatalf("expected 201 Created for developer, got %d: %s", w.Code, w.Body.String())
	}

	var createdProj controlplane.Project
	_ = json.Unmarshal(w.Body.Bytes(), &createdProj)

	// 2. Deploy to own project from the tenant's directory under the source root
	if err := os.MkdirAll(filepath.Join(srv.sourceRoot, tenant.ID, "backend-api"), 0o755); err != nil {
		t.Fatalf("mkdir source: %v", err)
	}
	deployBody, _ := json.Marshal(map[string]any{
		"project_id": createdProj.ID,
		"source_dir": "backend-api",
		"commit_sha": "git_sha_xyz",
	})
	req = httptest.NewRequest("POST", "/api/v1/deploy", bytes.NewReader(deployBody))
	req.Header.Set("Authorization", "Bearer "+sess.ID)
	w = httptest.NewRecorder()
	handler.ServeHTTP(w, req)
	if w.Code != http.StatusAccepted {
		t.Fatalf("expected 202 Accepted for deployment, got %d: %s", w.Code, w.Body.String())
	}

	// The build runs in the background; wait for it to finish so it does not
	// race the temporary source directory's cleanup.
	var dep controlplane.Deployment
	_ = json.Unmarshal(w.Body.Bytes(), &dep)
	waitForDeploymentDone(t, store, tenant.ID, dep.ID)
}

func waitForDeploymentDone(t *testing.T, store controlplane.Store, tenantID, depID string) {
	t.Helper()
	deadline := time.Now().Add(90 * time.Second)
	for time.Now().Before(deadline) {
		d, err := store.GetDeployment(tenantID, depID)
		if err == nil && (d.Status == controlplane.StatusRunning || d.Status == controlplane.StatusFailed) {
			return
		}
		time.Sleep(20 * time.Millisecond)
	}
	t.Fatalf("deployment %s did not finish", depID)
}

func TestAPI_Auth_TenantMismatchReturns403Forbidden(t *testing.T) {
	srv, sessionStore, _, store := setupAuthServer(t, false)
	handler := srv.Handler()

	tenantAlpha := store.CreateTenant("Tenant Alpha", "free")
	tenantBeta := store.CreateTenant("Tenant Beta", "free")

	// User belongs to Alpha
	sessAlpha := &identity.Session{
		ID:        "sess_alpha",
		TenantID:  tenantAlpha.ID,
		UserID:    "user_alpha",
		Roles:     []string{"developer"},
		ExpiresAt: time.Now().UTC().Add(1 * time.Hour),
	}
	if err := sessionStore.Create(context.Background(), sessAlpha); err != nil {
		t.Fatalf("create session: %v", err)
	}

	// Project created in Beta
	projBeta, err := store.CreateProject(tenantBeta.ID, "Beta App", "beta-app", "app", nil)
	if err != nil {
		t.Fatalf("create project in beta: %v", err)
	}

	// 1. Alpha user attempts to query Beta projects -> 403 Forbidden
	{
		req := httptest.NewRequest("GET", "/api/v1/projects?tenant_id="+tenantBeta.ID, nil)
		req.Header.Set("Authorization", "Bearer "+sessAlpha.ID)
		w := httptest.NewRecorder()
		handler.ServeHTTP(w, req)
		if w.Code != http.StatusForbidden {
			t.Fatalf("expected 403 Forbidden for cross-tenant query, got %d: %s", w.Code, w.Body.String())
		}
	}

	// 2. Alpha user attempts to deploy Beta project -> 403 Forbidden
	{
		deployBody, _ := json.Marshal(map[string]any{
			"tenant_id":  tenantBeta.ID,
			"project_id": projBeta.ID,
			"commit_sha": "123",
		})
		req := httptest.NewRequest("POST", "/api/v1/deploy", bytes.NewReader(deployBody))
		req.Header.Set("Authorization", "Bearer "+sessAlpha.ID)
		w := httptest.NewRecorder()
		handler.ServeHTTP(w, req)
		if w.Code != http.StatusForbidden {
			t.Fatalf("expected 403 Forbidden for cross-tenant deploy, got %d: %s", w.Code, w.Body.String())
		}
	}
}

func TestAPI_Auth_ViewerRoleDeployReturns403Forbidden(t *testing.T) {
	srv, sessionStore, _, store := setupAuthServer(t, false)
	handler := srv.Handler()

	tenant := store.CreateTenant("Viewer Org", "free")
	proj, _ := store.CreateProject(tenant.ID, "Viewer App", "viewer-app", "app", nil)

	// User belongs to tenant but only has viewer role
	sessViewer := &identity.Session{
		ID:        "sess_viewer",
		TenantID:  tenant.ID,
		UserID:    "user_viewer",
		Roles:     []string{"viewer"},
		ExpiresAt: time.Now().UTC().Add(1 * time.Hour),
	}
	if err := sessionStore.Create(context.Background(), sessViewer); err != nil {
		t.Fatalf("create session: %v", err)
	}

	// 1. Viewer can read projects -> 200 OK
	{
		req := httptest.NewRequest("GET", "/api/v1/projects", nil)
		req.Header.Set("Authorization", "Bearer "+sessViewer.ID)
		w := httptest.NewRecorder()
		handler.ServeHTTP(w, req)
		if w.Code != http.StatusOK {
			t.Fatalf("expected 200 OK for viewer list projects, got %d: %s", w.Code, w.Body.String())
		}
	}

	// 2. Viewer attempts to create project -> 403 Forbidden
	{
		body := []byte(`{"name":"New App","slug":"new-app","kind":"app"}`)
		req := httptest.NewRequest("POST", "/api/v1/projects", bytes.NewReader(body))
		req.Header.Set("Authorization", "Bearer "+sessViewer.ID)
		w := httptest.NewRecorder()
		handler.ServeHTTP(w, req)
		if w.Code != http.StatusForbidden {
			t.Fatalf("expected 403 Forbidden for viewer create project, got %d: %s", w.Code, w.Body.String())
		}
	}

	// 3. Viewer attempts deploy -> 403 Forbidden
	{
		deployBody, _ := json.Marshal(map[string]any{
			"project_id": proj.ID,
			"commit_sha": "abc",
		})
		req := httptest.NewRequest("POST", "/api/v1/deploy", bytes.NewReader(deployBody))
		req.Header.Set("Authorization", "Bearer "+sessViewer.ID)
		w := httptest.NewRecorder()
		handler.ServeHTTP(w, req)
		if w.Code != http.StatusForbidden {
			t.Fatalf("expected 403 Forbidden for viewer deploy, got %d: %s", w.Code, w.Body.String())
		}
	}
}

func TestAPI_Auth_DevAuthBypass(t *testing.T) {
	srv, _, _, _ := setupAuthServer(t, true) // devAuth = true
	handler := srv.Handler()

	// Unauthenticated request should be permitted with pre-seeded dev session
	body := []byte(`{"name":"Dev App","slug":"dev-app","kind":"app"}`)
	req := httptest.NewRequest("POST", "/api/v1/projects", bytes.NewReader(body))
	w := httptest.NewRecorder()
	handler.ServeHTTP(w, req)
	if w.Code != http.StatusCreated {
		t.Fatalf("expected 201 Created under dev-auth bypass, got %d: %s", w.Code, w.Body.String())
	}
}

func TestAPI_Auth_PATBearerSupport(t *testing.T) {
	srv, _, tokenService, store := setupAuthServer(t, false)
	handler := srv.Handler()

	tenant := store.CreateTenant("PAT Org", "pro")

	// Issue PAT
	plain, tok, err := tokenService.Generate(context.Background(), "pat_user", tenant.ID, []string{"developer"}, 24*time.Hour)
	if err != nil {
		t.Fatalf("issue PAT: %v", err)
	}
	if tok == nil || plain == "" {
		t.Fatalf("expected issued PAT")
	}

	// Request with PAT header
	body := []byte(`{"name":"PAT App","slug":"pat-app","kind":"app"}`)
	req := httptest.NewRequest("POST", "/api/v1/projects", bytes.NewReader(body))
	req.Header.Set("Authorization", "Bearer "+plain)
	w := httptest.NewRecorder()
	handler.ServeHTTP(w, req)
	if w.Code != http.StatusCreated {
		t.Fatalf("expected 201 Created with valid PAT, got %d: %s", w.Code, w.Body.String())
	}
}
