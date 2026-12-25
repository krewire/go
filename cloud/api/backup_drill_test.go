package api

import (
	"context"
	"database/sql"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"testing"
	"time"

	_ "pkg.krewire.com/go/data/db/sqlite"
)

// TestDisasterRecovery_OnlineBackupAndRestoreDrill verifies the complete
// operational disaster recovery lifecycle:
// 1. Primary node provisions tenant, project, and active running deployment.
// 2. An online point-in-time backup is snapshot via SQLite VACUUM INTO.
// 3. Catastrophic disaster simulation: primary node stops and primary DB is destroyed.
// 4. Recovery drill: restore node boots from the snapshot backup.
// 5. RestoreWorkloads executes, verifies artifacts, reallocates ports, and binds routes.
// 6. Restored workloads successfully serve traffic with HTTP 200 OK.
func TestDisasterRecovery_OnlineBackupAndRestoreDrill(t *testing.T) {
	tempDir := t.TempDir()
	primaryDB := filepath.Join(tempDir, "primary.db")
	backupDB := filepath.Join(tempDir, "backup_snapshot.db")
	sourceRoot := filepath.Join(tempDir, "src")
	if err := os.MkdirAll(sourceRoot, 0755); err != nil {
		t.Fatal(err)
	}

	// Phase 1: Primary Node operational state
	primary := startNode(t, primaryDB, sourceRoot, 28000)
	ten := primary.store.CreateTenant("Acme Corp", "pro")
	proj, dep := deployAndWait(t, primary, sourceRoot, ten, "shop")

	// Verify primary is serving
	code, body := primary.get("shop.krewire.dev")
	if code != http.StatusOK || body != "greeting=hello-shop secret=" {
		t.Fatalf("primary health check failed: code=%d body=%q", code, body)
	}

	// Phase 2: Online Point-in-Time Backup using VACUUM INTO
	rawDB, err := sql.Open("sqlite", primaryDB)
	if err != nil {
		t.Fatalf("open primary db for backup: %v", err)
	}
	// Run VACUUM INTO to take a consistent snapshot without locking write transactions
	_, err = rawDB.Exec(fmt.Sprintf("VACUUM INTO '%s'", backupDB))
	_ = rawDB.Close()
	if err != nil {
		t.Fatalf("execute online backup VACUUM INTO: %v", err)
	}

	// Verify backup snapshot exists on disk
	fi, err := os.Stat(backupDB)
	if err != nil || fi.Size() == 0 {
		t.Fatalf("backup file missing or empty: %v", err)
	}

	// Phase 3: Catastrophic Failure Simulation
	// Stop primary node and destroy primary database
	primary.stop()
	if err := os.Remove(primaryDB); err != nil {
		t.Fatalf("destroy primary db: %v", err)
	}

	// Phase 4 & 5: Disaster Recovery Reconstruction Drill
	// Boot a fresh recovery node strictly using the restored backupDB
	recoveryNode := startNode(t, backupDB, sourceRoot, 29000)
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()

	results := recoveryNode.srv.RestoreWorkloads(ctx)
	if len(results) != 1 {
		t.Fatalf("expected 1 restored workload, got %d", len(results))
	}
	r := results[0]
	if !r.Restored || r.ProjectID != proj.ID || r.DeploymentID != dep.ID || r.Port <= 0 {
		t.Fatalf("unexpected recovery drill result: %+v", r)
	}

	// Phase 6: Post-Recovery Functional Verification
	// Restored node should immediately route traffic to the reconstructed workload
	code, body = recoveryNode.get("shop.krewire.dev")
	if code != http.StatusOK || body != "greeting=hello-shop secret=" {
		t.Fatalf("restored workload response check failed: code=%d body=%q", code, body)
	}
}

// TestDisasterRecovery_DegradedModeAndMissingDependency verifies behavior when
// external dependencies are unavailable or artifacts fail validation.
func TestDisasterRecovery_DegradedModeAndMissingDependency(t *testing.T) {
	tempDir := t.TempDir()
	dbPath := filepath.Join(tempDir, "degraded.db")
	sourceRoot := filepath.Join(tempDir, "src")
	_ = os.MkdirAll(sourceRoot, 0755)

	node := startNode(t, dbPath, sourceRoot, 29500)
	ten := node.store.CreateTenant("Degraded Org", "free")
	proj, _ := node.store.CreateProject(ten.ID, "Missing", "missing", "app", nil)

	// Create deployment record with missing artifact
	d, _ := node.store.CreateDeployment(ten.ID, proj.ID, "c_missing")
	_ = node.store.SetDeploymentArtifact(d.ID, filepath.Join(tempDir, "nonexistent_binary"), "deadbeef")
	_, _ = node.store.ActivateDeployment(d.ID, 29501, "missing.krewire.dev")

	// Restore should gracefully fail-closed without crashing the node
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()

	results := node.srv.RestoreWorkloads(ctx)
	if len(results) != 1 || results[0].Restored {
		t.Fatalf("missing artifact must fail restore, got: %+v", results)
	}

	// Gateway should return 404 (not routed) rather than 500 panic or dangling route
	code, _ := node.get("missing.krewire.dev")
	if code != http.StatusNotFound {
		t.Fatalf("unrestored route should return 404 Not Found, got %d", code)
	}
}
