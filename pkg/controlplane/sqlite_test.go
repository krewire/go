package controlplane

import (
	"errors"
	"path/filepath"
	"testing"
)

func TestSQLiteStore_CRUDLifecycle(t *testing.T) {
	dbPath := filepath.Join(t.TempDir(), "test_cloud.db")
	store, err := NewSQLiteStore(dbPath)
	if err != nil {
		t.Fatalf("NewSQLiteStore: %v", err)
	}
	defer store.Close()

	// 1. Create and Get Tenant
	tenant := store.CreateTenant("Nusantara Tech", "free")
	if tenant.ID == "" || tenant.MaxProjects != 5 {
		t.Fatalf("unexpected tenant created: %+v", tenant)
	}

	fetchedTenant, err := store.GetTenant(tenant.ID)
	if err != nil {
		t.Fatalf("GetTenant: %v", err)
	}
	if fetchedTenant.Name != "Nusantara Tech" || fetchedTenant.Plan != "free" {
		t.Errorf("unexpected tenant retrieved: %+v", fetchedTenant)
	}

	// 2. Create and Get Project
	proj, err := store.CreateProject(tenant.ID, "Cloud Gateway", "gateway", "service", map[string]string{
		"ENV": "production",
	})
	if err != nil {
		t.Fatalf("CreateProject: %v", err)
	}
	if proj.Slug != "gateway" || proj.Env["ENV"] != "production" {
		t.Errorf("unexpected project created: %+v", proj)
	}

	// Duplicate slug should fail with ErrDuplicateSlug
	_, err = store.CreateProject(tenant.ID, "Gateway 2", "gateway", "service", nil)
	if !errors.Is(err, ErrDuplicateSlug) {
		t.Fatalf("expected ErrDuplicateSlug, got %v", err)
	}

	// Get Project by Slug
	slugProj, err := store.GetProjectBySlug("gateway")
	if err != nil {
		t.Fatalf("GetProjectBySlug: %v", err)
	}
	if slugProj.ID != proj.ID {
		t.Errorf("expected project ID %q, got %q", proj.ID, slugProj.ID)
	}

	// List Projects
	projects := store.ListProjects(tenant.ID)
	if len(projects) != 1 || projects[0].ID != proj.ID {
		t.Fatalf("expected 1 project, got %d", len(projects))
	}

	// 3. Deployments Lifecycle
	dep, err := store.CreateDeployment(tenant.ID, proj.ID, "git_sha_789")
	if err != nil {
		t.Fatalf("CreateDeployment: %v", err)
	}
	if dep.Status != StatusQueued {
		t.Errorf("expected status queued, got %s", dep.Status)
	}

	if err := store.AppendDeploymentLog(dep.ID, "Compiling service binary..."); err != nil {
		t.Fatalf("AppendDeploymentLog: %v", err)
	}
	if err := store.AppendDeploymentLog(dep.ID, "Running process on port 8081"); err != nil {
		t.Fatalf("AppendDeploymentLog: %v", err)
	}

	err = store.UpdateDeploymentStatus(dep.ID, StatusRunning, 8081, "https://gateway.nusantara.dev", 0)
	if err != nil {
		t.Fatalf("UpdateDeploymentStatus: %v", err)
	}

	depUpdated, err := store.GetDeployment(tenant.ID, dep.ID)
	if err != nil {
		t.Fatalf("GetDeployment: %v", err)
	}
	if depUpdated.Status != StatusRunning || depUpdated.Port != 8081 {
		t.Errorf("unexpected deployment after update: %+v", depUpdated)
	}
	if len(depUpdated.Logs) != 2 {
		t.Errorf("expected 2 log lines, got %d", len(depUpdated.Logs))
	}

	// Verify project active port was updated
	projUpdated, err := store.GetProject(tenant.ID, proj.ID)
	if err != nil {
		t.Fatalf("GetProject: %v", err)
	}
	if projUpdated.ActivePort != 8081 {
		t.Errorf("expected project active_port 8081, got %d", projUpdated.ActivePort)
	}
}

func TestSQLiteStore_RestartPersistence(t *testing.T) {
	dbPath := filepath.Join(t.TempDir(), "persist.db")

	// Session 1: Populate store
	store1, err := NewSQLiteStore(dbPath)
	if err != nil {
		t.Fatalf("open store 1: %v", err)
	}

	tenant := store1.CreateTenant("Persistent Org", "pro")
	proj, err := store1.CreateProject(tenant.ID, "API Backend", "api-backend", "app", map[string]string{
		"DB_HOST": "postgres.internal",
	})
	if err != nil {
		t.Fatalf("create project: %v", err)
	}
	dep, err := store1.CreateDeployment(tenant.ID, proj.ID, "commit_001")
	if err != nil {
		t.Fatalf("create deployment: %v", err)
	}
	_ = store1.AppendDeploymentLog(dep.ID, "Log message before restart")
	_ = store1.UpdateDeploymentStatus(dep.ID, StatusRunning, 9090, "https://api.persist.org", 0)

	// Close database connection cleanly
	if err := store1.Close(); err != nil {
		t.Fatalf("close store 1: %v", err)
	}

	// Session 2: Re-open from disk and assert all records remain intact
	store2, err := NewSQLiteStore(dbPath)
	if err != nil {
		t.Fatalf("open store 2: %v", err)
	}
	defer store2.Close()

	t2, err := store2.GetTenant(tenant.ID)
	if err != nil {
		t.Fatalf("GetTenant after restart: %v", err)
	}
	if t2.Name != "Persistent Org" || t2.Plan != "pro" || t2.MaxProjects != 25 {
		t.Errorf("unexpected tenant after restart: %+v", t2)
	}

	p2, err := store2.GetProject(tenant.ID, proj.ID)
	if err != nil {
		t.Fatalf("GetProject after restart: %v", err)
	}
	if p2.Slug != "api-backend" || p2.ActivePort != 9090 || p2.Env["DB_HOST"] != "postgres.internal" {
		t.Errorf("unexpected project after restart: %+v", p2)
	}

	d2, err := store2.GetDeployment(tenant.ID, dep.ID)
	if err != nil {
		t.Fatalf("GetDeployment after restart: %v", err)
	}
	if d2.Status != StatusRunning || d2.Port != 9090 || len(d2.Logs) != 1 || d2.Logs[0] != "Log message before restart" {
		t.Errorf("unexpected deployment after restart: %+v", d2)
	}
}

func TestSQLiteStore_QuotaEnforcement(t *testing.T) {
	store, err := NewSQLiteStore(":memory:")
	if err != nil {
		t.Fatalf("NewSQLiteStore :memory:: %v", err)
	}
	defer store.Close()

	tenant := store.CreateTenant("Quota Tester", "free") // MaxProjects = 5

	for i := 1; i <= 5; i++ {
		slug := "app-" + string(rune('a'+i-1))
		_, err := store.CreateProject(tenant.ID, "App "+slug, slug, "app", nil)
		if err != nil {
			t.Fatalf("project %d failed: %v", i, err)
		}
	}

	// 6th project should exceed quota
	_, err = store.CreateProject(tenant.ID, "Exceeded", "app-overflow", "app", nil)
	if !errors.Is(err, ErrQuotaExceeded) {
		t.Fatalf("expected ErrQuotaExceeded, got: %v", err)
	}
}
