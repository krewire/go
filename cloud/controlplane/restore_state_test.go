package controlplane

import (
	"database/sql"
	"path/filepath"
	"testing"
	"time"

	_ "pkg.krewire.com/go/data/db/sqlite"
)

func testRestoreState(t *testing.T, store Store) {
	t.Helper()
	ten := store.CreateTenant("Restore", "pro")
	proj, err := store.CreateProject(ten.ID, "Shop", "shop", "app", map[string]string{"A": "1"})
	if err != nil {
		t.Fatal(err)
	}
	idle, err := store.CreateProject(ten.ID, "Idle", "idle", "app", nil)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := store.CreateDeployment(ten.ID, idle.ID, "c1"); err != nil {
		t.Fatal(err)
	}

	if targets, err := store.ListRestoreTargets(); err != nil || len(targets) != 0 {
		t.Fatalf("nothing has run yet, got %+v (%v)", targets, err)
	}

	d1, _ := store.CreateDeployment(ten.ID, proj.ID, "c1")
	if err := store.SetDeploymentArtifact(d1.ID, "/src/.krewire/dist/d1/shop", "aa"); err != nil {
		t.Fatal(err)
	}
	prev, err := store.ActivateDeployment(d1.ID, 20001, "https://shop.krewire.dev")
	if err != nil || prev != "" {
		t.Fatalf("first activation: prev=%q err=%v", prev, err)
	}

	targets, err := store.ListRestoreTargets()
	if err != nil || len(targets) != 1 {
		t.Fatalf("expected one restore target, got %+v (%v)", targets, err)
	}
	got := targets[0]
	if got.Project.ID != proj.ID || got.Project.DesiredState != DesiredRunning || got.Project.ActiveDeploymentID != d1.ID ||
		got.Project.Env["A"] != "1" || got.Deployment.ArtifactPath != "/src/.krewire/dist/d1/shop" ||
		got.Deployment.ArtifactSHA256 != "aa" || got.Deployment.Port != 20001 {
		t.Fatalf("unexpected restore target: %+v", got)
	}

	// A newer deployment supersedes the first one, which becomes stopped.
	d2, _ := store.CreateDeployment(ten.ID, proj.ID, "c2")
	_ = store.SetDeploymentArtifact(d2.ID, "/src/.krewire/dist/d2/shop", "bb")
	prev, err = store.ActivateDeployment(d2.ID, 20002, "")
	if err != nil || prev != d1.ID {
		t.Fatalf("second activation: prev=%q err=%v", prev, err)
	}
	if old, _ := store.GetDeployment(ten.ID, d1.ID); old.Status != StatusStopped {
		t.Fatalf("superseded deployment should be stopped, got %s", old.Status)
	}
	targets, _ = store.ListRestoreTargets()
	if len(targets) != 1 || targets[0].Deployment.ID != d2.ID || targets[0].Deployment.Port != 20002 {
		t.Fatalf("restore target should be the newer deployment: %+v", targets)
	}
	if p, _ := store.GetProject(ten.ID, proj.ID); p.ActivePort != 20002 {
		t.Fatalf("project active port = %d", p.ActivePort)
	}

	// A failed active deployment is not restored again and clears the port.
	if err := store.FailDeployment(d2.ID, "artifact missing"); err != nil {
		t.Fatal(err)
	}
	failed, _ := store.GetDeployment(ten.ID, d2.ID)
	if failed.Status != StatusFailed || failed.FailureReason != "artifact missing" || failed.ExitCode != 1 {
		t.Fatalf("unexpected failed deployment: %+v", failed)
	}
	if p, _ := store.GetProject(ten.ID, proj.ID); p.ActivePort != 0 || p.DesiredState != DesiredRunning {
		t.Fatalf("failed active deployment should clear the port only: %+v", p)
	}
	if targets, _ := store.ListRestoreTargets(); len(targets) != 0 {
		t.Fatalf("a failed deployment must not be restored: %+v", targets)
	}

	if _, err := store.ActivateDeployment("dep_missing", 1, ""); err != ErrDeploymentNotFound {
		t.Fatalf("expected ErrDeploymentNotFound, got %v", err)
	}
	if err := store.FailDeployment("dep_missing", "x"); err != ErrDeploymentNotFound {
		t.Fatalf("expected ErrDeploymentNotFound, got %v", err)
	}
	if err := store.SetDeploymentArtifact("dep_missing", "x", "y"); err != ErrDeploymentNotFound {
		t.Fatalf("expected ErrDeploymentNotFound, got %v", err)
	}
}

func TestMemoryStore_RestoreState(t *testing.T) {
	testRestoreState(t, NewMemoryStore())
}

func TestSQLiteStore_RestoreState(t *testing.T) {
	store, err := NewSQLiteStore(filepath.Join(t.TempDir(), "restore.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()
	testRestoreState(t, store)
}

// The restore state must survive reopening the database.
func TestSQLiteStore_RestoreStatePersists(t *testing.T) {
	path := filepath.Join(t.TempDir(), "persist.db")
	store, err := NewSQLiteStore(path)
	if err != nil {
		t.Fatal(err)
	}
	ten := store.CreateTenant("P", "free")
	proj, _ := store.CreateProject(ten.ID, "P", "p", "app", nil)
	dep, _ := store.CreateDeployment(ten.ID, proj.ID, "c")
	_ = store.SetDeploymentArtifact(dep.ID, "/a/b", "cc")
	if _, err := store.ActivateDeployment(dep.ID, 20005, "https://p.krewire.dev"); err != nil {
		t.Fatal(err)
	}
	_ = store.Close()

	reopened, err := NewSQLiteStore(path)
	if err != nil {
		t.Fatal(err)
	}
	defer reopened.Close()
	targets, err := reopened.ListRestoreTargets()
	if err != nil || len(targets) != 1 || targets[0].Deployment.ArtifactPath != "/a/b" || targets[0].Project.ActiveDeploymentID != dep.ID {
		t.Fatalf("restore state lost on reopen: %+v (%v)", targets, err)
	}
}

// A database created before restore support has no artifact or desired-state
// columns. Opening it must add them, keep existing rows readable, and turn
// each project's latest running deployment into a restore target without an
// artifact (restore then marks it failed instead of guessing a binary).
func TestSQLiteStore_MigratesRestoreStateColumns(t *testing.T) {
	path := filepath.Join(t.TempDir(), "legacy-restore.db")
	legacy, err := sql.Open("sqlite", path)
	if err != nil {
		t.Fatal(err)
	}
	now := time.Now().UTC()
	earlier := now.Add(-time.Hour)
	_, err = legacy.Exec(`
		CREATE TABLE tenants (
			id TEXT PRIMARY KEY, name TEXT NOT NULL, plan TEXT NOT NULL,
			memory_limit_mb INTEGER NOT NULL, max_projects INTEGER NOT NULL,
			max_bandwidth_gb INTEGER NOT NULL DEFAULT 100, created_at TIMESTAMP NOT NULL);
		CREATE TABLE projects (
			id TEXT PRIMARY KEY, tenant_id TEXT NOT NULL REFERENCES tenants(id) ON DELETE CASCADE,
			name TEXT NOT NULL, slug TEXT NOT NULL, kind TEXT NOT NULL,
			git_repo TEXT NOT NULL DEFAULT '', git_branch TEXT NOT NULL DEFAULT '',
			build_cmd TEXT NOT NULL DEFAULT '', run_cmd TEXT NOT NULL DEFAULT '',
			env TEXT NOT NULL DEFAULT '{}', custom_domain TEXT NOT NULL DEFAULT '',
			active_port INTEGER NOT NULL DEFAULT 0,
			created_at TIMESTAMP NOT NULL, updated_at TIMESTAMP NOT NULL,
			UNIQUE(tenant_id, slug));
		CREATE TABLE deployments (
			id TEXT PRIMARY KEY, project_id TEXT NOT NULL REFERENCES projects(id) ON DELETE CASCADE,
			tenant_id TEXT NOT NULL REFERENCES tenants(id) ON DELETE CASCADE,
			commit_sha TEXT NOT NULL DEFAULT '', status TEXT NOT NULL,
			port INTEGER NOT NULL DEFAULT 0, url TEXT NOT NULL DEFAULT '',
			exit_code INTEGER NOT NULL DEFAULT 0, started_at TIMESTAMP NOT NULL, finished_at TIMESTAMP);
		CREATE TABLE deployment_logs (
			id INTEGER PRIMARY KEY AUTOINCREMENT,
			deployment_id TEXT NOT NULL REFERENCES deployments(id) ON DELETE CASCADE,
			message TEXT NOT NULL, timestamp TIMESTAMP NOT NULL);
	`)
	if err != nil {
		t.Fatalf("create legacy schema: %v", err)
	}
	seed := []struct {
		q    string
		args []any
	}{
		{`INSERT INTO tenants VALUES ('ten_old', 'Old', 'free', 512, 5, 100, ?)`, []any{earlier}},
		{`INSERT INTO projects (id, tenant_id, name, slug, kind, env, active_port, created_at, updated_at) VALUES ('prj_run', 'ten_old', 'Run', 'run', 'app', '{"K":"v"}', 20010, ?, ?)`, []any{earlier, earlier}},
		{`INSERT INTO projects (id, tenant_id, name, slug, kind, created_at, updated_at) VALUES ('prj_fail', 'ten_old', 'Fail', 'fail', 'app', ?, ?)`, []any{earlier, earlier}},
		{`INSERT INTO deployments VALUES ('dep_old_run', 'prj_run', 'ten_old', 'a', 'running', 20009, 'u', 0, ?, ?)`, []any{earlier, earlier}},
		{`INSERT INTO deployments VALUES ('dep_new_run', 'prj_run', 'ten_old', 'b', 'running', 20010, 'u', 0, ?, ?)`, []any{now, now}},
		{`INSERT INTO deployments VALUES ('dep_failed', 'prj_fail', 'ten_old', 'c', 'failed', 0, '', 1, ?, ?)`, []any{now, now}},
		{`INSERT INTO deployment_logs (deployment_id, message, timestamp) VALUES ('dep_new_run', 'hello', ?)`, []any{now}},
	}
	for _, s := range seed {
		if _, err := legacy.Exec(s.q, s.args...); err != nil {
			t.Fatalf("seed %q: %v", s.q, err)
		}
	}
	_ = legacy.Close()

	store, err := NewSQLiteStore(path)
	if err != nil {
		t.Fatalf("open legacy db: %v", err)
	}

	p, err := store.GetProject("ten_old", "prj_run")
	if err != nil || p.ActiveDeploymentID != "dep_new_run" || p.DesiredState != DesiredRunning || p.Env["K"] != "v" {
		t.Fatalf("legacy project after migration: %+v (%v)", p, err)
	}
	if p, _ := store.GetProject("ten_old", "prj_fail"); p.ActiveDeploymentID != "" || p.DesiredState != DesiredUnset {
		t.Fatalf("a project without a running deployment must not be marked running: %+v", p)
	}
	dep, err := store.GetDeployment("ten_old", "dep_new_run")
	if err != nil || dep.ArtifactPath != "" || dep.FailureReason != "" || len(dep.Logs) != 1 {
		t.Fatalf("legacy deployment after migration: %+v (%v)", dep, err)
	}
	targets, err := store.ListRestoreTargets()
	if err != nil || len(targets) != 1 || targets[0].Deployment.ID != "dep_new_run" || targets[0].Deployment.ArtifactPath != "" {
		t.Fatalf("legacy restore targets: %+v (%v)", targets, err)
	}
	_ = store.Close()

	// Reopening must not run the backfill again: a deployment marked failed
	// by restore stays failed and is not reactivated.
	store, err = NewSQLiteStore(path)
	if err != nil {
		t.Fatal(err)
	}
	if err := store.FailDeployment("dep_new_run", "not recorded"); err != nil {
		t.Fatal(err)
	}
	_ = store.Close()
	store, err = NewSQLiteStore(path)
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()
	if targets, _ := store.ListRestoreTargets(); len(targets) != 0 {
		t.Fatalf("migration must be idempotent, got targets %+v", targets)
	}
}
