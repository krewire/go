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

func TestSQLiteStore_AppendDeploymentLogsBatch(t *testing.T) {
	store, err := NewSQLiteStore(":memory:")
	if err != nil {
		t.Fatalf("NewSQLiteStore :memory:: %v", err)
	}
	defer store.Close()

	tenant := store.CreateTenant("Batch Corp", "pro")
	proj, err := store.CreateProject(tenant.ID, "Batch App", "batch-app", "app", nil)
	if err != nil {
		t.Fatalf("CreateProject: %v", err)
	}
	dep, err := store.CreateDeployment(tenant.ID, proj.ID, "sha_batch")
	if err != nil {
		t.Fatalf("CreateDeployment: %v", err)
	}

	lines := make([]string, 250)
	for i := range lines {
		lines[i] = "log line " + string(rune('a'+i%26))
	}

	if err := store.AppendDeploymentLog(dep.ID, "single line"); err != nil {
		t.Fatalf("AppendDeploymentLog: %v", err)
	}
	if err := store.AppendDeploymentLogs(dep.ID, lines); err != nil {
		t.Fatalf("AppendDeploymentLogs: %v", err)
	}
	if err := store.AppendDeploymentLogs(dep.ID, nil); err != nil {
		t.Fatalf("AppendDeploymentLogs(nil) must be a no-op: %v", err)
	}

	got, err := store.GetDeployment(tenant.ID, dep.ID)
	if err != nil {
		t.Fatalf("GetDeployment: %v", err)
	}
	if len(got.Logs) != len(lines)+1 {
		t.Fatalf("expected %d persisted lines, got %d", len(lines)+1, len(got.Logs))
	}
	if got.Logs[0] != "single line" {
		t.Errorf("expected oldest line first, got %q", got.Logs[0])
	}
	if got.Logs[len(got.Logs)-1] != lines[len(lines)-1] {
		t.Errorf("expected newest line last, got %q", got.Logs[len(got.Logs)-1])
	}

	if err := store.AppendDeploymentLogs("dep_missing", lines); !errors.Is(err, ErrDeploymentNotFound) {
		t.Fatalf("expected ErrDeploymentNotFound for unknown deployment, got %v", err)
	}
}

func BenchmarkSQLiteStore_AppendDeploymentLogs(b *testing.B) {
	store, err := NewSQLiteStore(":memory:")
	if err != nil {
		b.Fatalf("NewSQLiteStore :memory:: %v", err)
	}
	defer store.Close()

	tenant := store.CreateTenant("Bench Corp", "pro")
	proj, err := store.CreateProject(tenant.ID, "Bench App", "bench-app", "app", nil)
	if err != nil {
		b.Fatalf("CreateProject: %v", err)
	}
	dep, err := store.CreateDeployment(tenant.ID, proj.ID, "sha_bench")
	if err != nil {
		b.Fatalf("CreateDeployment: %v", err)
	}

	lines := make([]string, DefaultLogBatchSize)
	for i := range lines {
		lines[i] = "benchmark log line"
	}

	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		if err := store.AppendDeploymentLogs(dep.ID, lines); err != nil {
			b.Fatalf("AppendDeploymentLogs: %v", err)
		}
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

func TestSQLiteStore_DeploymentLogsPaginationAndLimits(t *testing.T) {
	store, err := NewSQLiteStore(":memory:")
	if err != nil {
		t.Fatalf("NewSQLiteStore :memory:: %v", err)
	}
	defer store.Close()

	tenant := store.CreateTenant("Paginated Corp", "pro")
	proj, err := store.CreateProject(tenant.ID, "Worker App", "worker-app", "worker", nil)
	if err != nil {
		t.Fatalf("CreateProject: %v", err)
	}

	dep, err := store.CreateDeployment(tenant.ID, proj.ID, "sha_pagination_123")
	if err != nil {
		t.Fatalf("CreateDeployment: %v", err)
	}

	// Insert 25 log lines
	const totalLines = 25
	lines := make([]string, totalLines)
	for i := 0; i < totalLines; i++ {
		lines[i] = "log message line " + string(rune('A'+i))
	}
	if err := store.AppendDeploymentLogs(dep.ID, lines); err != nil {
		t.Fatalf("AppendDeploymentLogs: %v", err)
	}

	// 1. Page 1: limit 10, offset 0
	page1, err := store.GetDeploymentLogs(tenant.ID, dep.ID, LogQueryOptions{
		Limit:  10,
		Offset: 0,
	})
	if err != nil {
		t.Fatalf("GetDeploymentLogs page 1: %v", err)
	}
	if page1.Total != totalLines {
		t.Errorf("expected total %d, got %d", totalLines, page1.Total)
	}
	if len(page1.Logs) != 10 || len(page1.Records) != 10 {
		t.Fatalf("expected 10 logs in page 1, got %d", len(page1.Logs))
	}
	if !page1.HasMore {
		t.Errorf("expected has_more=true on page 1")
	}
	if page1.Logs[0] != lines[0] || page1.Logs[9] != lines[9] {
		t.Errorf("page 1 unexpected log content: first=%q, last=%q", page1.Logs[0], page1.Logs[9])
	}

	// 2. Page 2: limit 10, offset 10
	page2, err := store.GetDeploymentLogs(tenant.ID, dep.ID, LogQueryOptions{
		Limit:  10,
		Offset: 10,
	})
	if err != nil {
		t.Fatalf("GetDeploymentLogs page 2: %v", err)
	}
	if len(page2.Logs) != 10 {
		t.Fatalf("expected 10 logs in page 2, got %d", len(page2.Logs))
	}
	if !page2.HasMore {
		t.Errorf("expected has_more=true on page 2")
	}
	if page2.Logs[0] != lines[10] || page2.Logs[9] != lines[19] {
		t.Errorf("page 2 unexpected log content: first=%q, last=%q", page2.Logs[0], page2.Logs[9])
	}

	// 3. Page 3: limit 10, offset 20 (only 5 remaining)
	page3, err := store.GetDeploymentLogs(tenant.ID, dep.ID, LogQueryOptions{
		Limit:  10,
		Offset: 20,
	})
	if err != nil {
		t.Fatalf("GetDeploymentLogs page 3: %v", err)
	}
	if len(page3.Logs) != 5 {
		t.Fatalf("expected 5 logs in page 3, got %d", len(page3.Logs))
	}
	if page3.HasMore {
		t.Errorf("expected has_more=false on page 3")
	}
	if page3.Logs[4] != lines[24] {
		t.Errorf("page 3 unexpected last log: %q", page3.Logs[4])
	}

	// 4. Test after_id streaming/chunking
	lastIDOnPage1 := page1.Records[len(page1.Records)-1].ID
	afterQuery, err := store.GetDeploymentLogs(tenant.ID, dep.ID, LogQueryOptions{
		AfterID: lastIDOnPage1,
		Limit:   5,
	})
	if err != nil {
		t.Fatalf("GetDeploymentLogs with AfterID: %v", err)
	}
	if len(afterQuery.Records) != 5 {
		t.Fatalf("expected 5 records after ID %d, got %d", lastIDOnPage1, len(afterQuery.Records))
	}
	if afterQuery.Records[0].ID <= lastIDOnPage1 {
		t.Errorf("first record ID %d should be > %d", afterQuery.Records[0].ID, lastIDOnPage1)
	}

	// 5. Test default limits on GetDeployment: default limit capped at DefaultDeploymentLogsLimit
	fetchedDep, err := store.GetDeployment(tenant.ID, dep.ID)
	if err != nil {
		t.Fatalf("GetDeployment: %v", err)
	}
	if len(fetchedDep.Logs) != totalLines {
		t.Errorf("expected %d logs in GetDeployment, got %d", totalLines, len(fetchedDep.Logs))
	}
}
