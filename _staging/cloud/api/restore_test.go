package api

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/krewire/services/cloud/billing"
	"github.com/krewire/services/cloud/controlplane"
	"github.com/krewire/services/cloud/gateway"
	"github.com/krewire/services/cloud/runner"
	"github.com/krewire/services/cloud/supervisor"

	_ "github.com/krewire/hub/sqlite"
)

// cloudNode is one server process: the store, supervisor, router, and API
// server that main wires together. Restarting means stopping one node and
// starting another on the same database.
type cloudNode struct {
	srv    *Server
	store  *controlplane.SQLiteStore
	sup    *supervisor.Supervisor
	router *gateway.Router
}

func startNode(t *testing.T, dbPath, sourceRoot string, startPort int) *cloudNode {
	t.Helper()
	store, err := controlplane.NewSQLiteStore(dbPath)
	if err != nil {
		t.Fatalf("open store: %v", err)
	}
	n := &cloudNode{
		store:  store,
		sup:    supervisor.NewSupervisor(startPort),
		router: gateway.NewRouterWithOptions(gateway.RouterOptions{BaseDomain: "krewire.dev", DisableRateLimit: true}),
	}
	n.srv = NewServer(Config{
		Store:      store,
		Builder:    runner.NewBuilder(),
		Supervisor: n.sup,
		Router:     n.router,
		Meter:      billing.NewMeter(),
		BaseDomain: "krewire.dev",
		SourceRoot: sourceRoot,
	})
	t.Cleanup(n.stop)
	return n
}

// stop is what main does on SIGTERM: drain workloads, close the router and
// the store. It never touches deployment records.
func (n *cloudNode) stop() {
	n.sup.DrainAll(5 * time.Second)
	n.router.Close()
	_ = n.store.Close()
}

// get sends a request for host through the node's gateway.
func (n *cloudNode) get(host string) (int, string) {
	req := httptest.NewRequest("GET", "http://"+host+"/", nil)
	w := httptest.NewRecorder()
	n.router.ServeHTTP(w, req)
	return w.Code, w.Body.String()
}

// writeWorkload writes a tiny Go web server that reports one project
// variable and one server variable, so tests can check the environment.
func writeWorkload(t *testing.T, dir string) {
	t.Helper()
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	files := map[string]string{
		"go.mod": "module restoreapp\n\ngo 1.27.1\n",
		"main.go": `package main

import (
	"fmt"
	"net/http"
	"os"
)

func main() {
	http.HandleFunc("/", func(w http.ResponseWriter, r *http.Request) {
		fmt.Fprintf(w, "greeting=%s secret=%s", os.Getenv("GREETING"), os.Getenv("CLOUD_WEBHOOK_SECRET"))
	})
	_ = http.ListenAndServe("127.0.0.1:"+os.Getenv("PORT"), nil)
}
`,
	}
	for name, body := range files {
		if err := os.WriteFile(filepath.Join(dir, name), []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
	}
}

// deployAndWait creates a project with a workload and deploys it.
func deployAndWait(t *testing.T, n *cloudNode, sourceRoot string, tenant *controlplane.Tenant, slug string) (*controlplane.Project, *controlplane.Deployment) {
	t.Helper()
	proj, err := n.store.CreateProject(tenant.ID, slug, slug, "app", map[string]string{"GREETING": "hello-" + slug})
	if err != nil {
		t.Fatal(err)
	}
	src := filepath.Join(sourceRoot, tenant.ID, slug)
	writeWorkload(t, src)
	dep, err := n.srv.executeDeploy(context.Background(), proj, src, "c0ffee", apiProvenance())
	if err != nil {
		t.Fatal(err)
	}
	return proj, waitDeployment(t, n.store, tenant.ID, dep.ID)
}

func waitDeployment(t *testing.T, store controlplane.Store, tenantID, depID string) *controlplane.Deployment {
	t.Helper()
	deadline := time.Now().Add(60 * time.Second)
	for time.Now().Before(deadline) {
		d, err := store.GetDeployment(tenantID, depID)
		if err == nil && (d.Status == controlplane.StatusRunning || d.Status == controlplane.StatusFailed) {
			if d.Status != controlplane.StatusRunning {
				t.Fatalf("deployment failed: %s %v", d.FailureReason, d.Logs)
			}
			return d
		}
		time.Sleep(50 * time.Millisecond)
	}
	t.Fatalf("deployment %s did not finish", depID)
	return nil
}

func portClosed(port int) bool {
	c, err := net.DialTimeout("tcp", fmt.Sprintf("127.0.0.1:%d", port), 500*time.Millisecond)
	if err != nil {
		return true
	}
	_ = c.Close()
	return false
}

func TestRestore_RestartBringsBackRouteAndProcess(t *testing.T) {
	t.Setenv("CLOUD_WEBHOOK_SECRET", "server-only")
	dir := t.TempDir()
	dbPath := filepath.Join(dir, "cloud.db")
	sourceRoot := filepath.Join(dir, "src")

	first := startNode(t, dbPath, sourceRoot, 26000)
	tenant := first.store.CreateTenant("Restore Corp", "pro")
	proj, dep := deployAndWait(t, first, sourceRoot, tenant, "shop")

	if dep.ArtifactPath == "" || dep.ArtifactSHA256 == "" ||
		filepath.Base(filepath.Dir(dep.ArtifactPath)) != dep.ID {
		t.Fatalf("artifact not recorded per deployment: path=%q sha=%q", dep.ArtifactPath, dep.ArtifactSHA256)
	}
	code, body := first.get("shop.krewire.dev")
	if code != http.StatusOK || body != "greeting=hello-shop secret=" {
		t.Fatalf("before restart: %d %q", code, body)
	}
	oldPort := dep.Port

	// Graceful shutdown stops the workload but keeps the desired state.
	first.stop()
	if !portClosed(oldPort) {
		t.Fatalf("workload on port %d still running after shutdown", oldPort)
	}

	// Occupy the old port so the restored workload must move.
	if ln, err := net.Listen("tcp", fmt.Sprintf("127.0.0.1:%d", oldPort)); err == nil {
		defer ln.Close()
	}

	second := startNode(t, dbPath, sourceRoot, oldPort-1)
	if d, _ := second.store.GetDeployment(tenant.ID, dep.ID); d.Status != controlplane.StatusRunning {
		t.Fatalf("shutdown must keep the deployment running, got %s", d.Status)
	}
	if code, _ := second.get("shop.krewire.dev"); code != http.StatusNotFound {
		t.Fatalf("route should not exist before restore, got %d", code)
	}

	results := second.srv.RestoreWorkloads(context.Background())
	if len(results) != 1 || !results[0].Restored || results[0].DeploymentID != dep.ID {
		t.Fatalf("unexpected restore results: %+v", results)
	}
	newPort := results[0].Port
	if newPort == oldPort {
		t.Fatalf("restored workload reused the occupied port %d", oldPort)
	}

	code, body = second.get("shop.krewire.dev")
	if code != http.StatusOK || body != "greeting=hello-shop secret=" {
		t.Fatalf("after restore (env must be the project's, not the server's): %d %q", code, body)
	}
	if owner := second.router.Owner("shop.krewire.dev"); owner != proj.ID {
		t.Fatalf("restored route owner = %q, want %q", owner, proj.ID)
	}
	inst, ok := second.sup.HealthyInstance(proj.ID)
	if !ok || inst.Port != newPort || inst.PID <= 0 {
		t.Fatalf("restored instance: %+v (ok=%v)", inst, ok)
	}
	d, _ := second.store.GetDeployment(tenant.ID, dep.ID)
	p, _ := second.store.GetProject(tenant.ID, proj.ID)
	if d.Status != controlplane.StatusRunning || d.Port != newPort || p.ActivePort != newPort {
		t.Fatalf("store not updated with the new port: dep=%+v project=%+v", d, p)
	}

	// Running restore again is a no-op for a project that already runs.
	again := second.srv.RestoreWorkloads(context.Background())
	if len(again) != 1 || !again[0].Skipped {
		t.Fatalf("second restore should skip: %+v", again)
	}
}

func TestRestore_MissingOrCorruptArtifactFailsWithoutRoute(t *testing.T) {
	dir := t.TempDir()
	dbPath := filepath.Join(dir, "cloud.db")
	sourceRoot := filepath.Join(dir, "src")

	first := startNode(t, dbPath, sourceRoot, 26200)
	tenant := first.store.CreateTenant("Broken Corp", "pro")
	_, missing := deployAndWait(t, first, sourceRoot, tenant, "gone")
	_, corrupt := deployAndWait(t, first, sourceRoot, tenant, "corrupt")
	first.stop()

	if err := os.Remove(missing.ArtifactPath); err != nil {
		t.Fatal(err)
	}
	f, err := os.OpenFile(corrupt.ArtifactPath, os.O_APPEND|os.O_WRONLY, 0)
	if err != nil {
		t.Fatal(err)
	}
	_, _ = f.Write([]byte("tampered"))
	_ = f.Close()

	second := startNode(t, dbPath, sourceRoot, 26300)
	results := second.srv.RestoreWorkloads(context.Background())
	if len(results) != 2 {
		t.Fatalf("expected two results, got %+v", results)
	}
	want := map[string]error{missing.ID: errArtifactMissing, corrupt.ID: errArtifactDigest}
	for _, r := range results {
		if r.Restored || r.Skipped || r.Reason != want[r.DeploymentID].Error() {
			t.Fatalf("unexpected result %+v", r)
		}
		d, _ := second.store.GetDeployment(tenant.ID, r.DeploymentID)
		if d.Status != controlplane.StatusFailed || d.FailureReason != r.Reason {
			t.Fatalf("deployment not marked failed with reason: %+v", d)
		}
		if !strings.Contains(strings.Join(d.Logs, "\n"), "Restore after server restart failed") {
			t.Fatalf("failure not logged: %v", d.Logs)
		}
		if _, ok := second.sup.HealthyInstance(r.ProjectID); ok {
			t.Fatal("no workload may run for a failed restore")
		}
	}
	for _, host := range []string{"gone.krewire.dev", "corrupt.krewire.dev"} {
		if code, _ := second.get(host); code != http.StatusNotFound {
			t.Fatalf("%s must have no route, got %d", host, code)
		}
	}

	// A failed restore is not retried on the next start.
	second.stop()
	third := startNode(t, dbPath, sourceRoot, 26400)
	if r := third.srv.RestoreWorkloads(context.Background()); len(r) != 0 {
		t.Fatalf("failed deployments must not be restored again: %+v", r)
	}
}

func TestRestore_RespectsRouteOwnership(t *testing.T) {
	dir := t.TempDir()
	dbPath := filepath.Join(dir, "cloud.db")
	sourceRoot := filepath.Join(dir, "src")

	first := startNode(t, dbPath, sourceRoot, 26500)
	tenant := first.store.CreateTenant("Owner Corp", "pro")
	_, dep := deployAndWait(t, first, sourceRoot, tenant, "taken")
	first.stop()

	second := startNode(t, dbPath, sourceRoot, 26600)
	other := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		_, _ = io.WriteString(w, "other project")
	}))
	defer other.Close()
	otherPort := other.Listener.Addr().(*net.TCPAddr).Port
	if err := second.router.RegisterOwned("prj_other", otherPort, "taken.krewire.dev"); err != nil {
		t.Fatal(err)
	}

	results := second.srv.RestoreWorkloads(context.Background())
	if len(results) != 1 || results[0].Restored || !strings.Contains(results[0].Reason, "routed to another project") {
		t.Fatalf("restore must refuse a host owned by another project: %+v", results)
	}
	if code, body := second.get("taken.krewire.dev"); code != http.StatusOK || body != "other project" {
		t.Fatalf("existing route was modified: %d %q", code, body)
	}
	if owner := second.router.Owner("taken.krewire.dev"); owner != "prj_other" {
		t.Fatalf("owner changed to %q", owner)
	}
	if d, _ := second.store.GetDeployment(tenant.ID, dep.ID); d.Status != controlplane.StatusFailed {
		t.Fatalf("deployment should be failed, got %+v", d)
	}
	if _, ok := second.sup.HealthyInstance(results[0].ProjectID); ok {
		t.Fatal("no workload may run when the route cannot be claimed")
	}
}

// A database written before restore support records no artifact; restore
// marks the deployment failed instead of guessing a binary.
func TestRestore_LegacyDeploymentWithoutArtifact(t *testing.T) {
	dir := t.TempDir()
	dbPath := filepath.Join(dir, "legacy.db")
	db, err := sql.Open("sqlite", dbPath)
	if err != nil {
		t.Fatal(err)
	}
	now := time.Now().UTC()
	for _, q := range []string{
		`CREATE TABLE tenants (id TEXT PRIMARY KEY, name TEXT NOT NULL, plan TEXT NOT NULL, memory_limit_mb INTEGER NOT NULL, max_projects INTEGER NOT NULL, max_bandwidth_gb INTEGER NOT NULL DEFAULT 100, created_at TIMESTAMP NOT NULL)`,
		`CREATE TABLE projects (id TEXT PRIMARY KEY, tenant_id TEXT NOT NULL, name TEXT NOT NULL, slug TEXT NOT NULL, kind TEXT NOT NULL, git_repo TEXT NOT NULL DEFAULT '', git_branch TEXT NOT NULL DEFAULT '', build_cmd TEXT NOT NULL DEFAULT '', run_cmd TEXT NOT NULL DEFAULT '', env TEXT NOT NULL DEFAULT '{}', custom_domain TEXT NOT NULL DEFAULT '', active_port INTEGER NOT NULL DEFAULT 0, created_at TIMESTAMP NOT NULL, updated_at TIMESTAMP NOT NULL, UNIQUE(tenant_id, slug))`,
		`CREATE TABLE deployments (id TEXT PRIMARY KEY, project_id TEXT NOT NULL, tenant_id TEXT NOT NULL, commit_sha TEXT NOT NULL DEFAULT '', status TEXT NOT NULL, port INTEGER NOT NULL DEFAULT 0, url TEXT NOT NULL DEFAULT '', exit_code INTEGER NOT NULL DEFAULT 0, started_at TIMESTAMP NOT NULL, finished_at TIMESTAMP)`,
	} {
		if _, err := db.Exec(q); err != nil {
			t.Fatal(err)
		}
	}
	for _, q := range []string{
		`INSERT INTO tenants VALUES ('ten_l', 'L', 'free', 512, 5, 100, ?)`,
		`INSERT INTO projects (id, tenant_id, name, slug, kind, active_port, created_at, updated_at) VALUES ('prj_l', 'ten_l', 'L', 'legacy', 'app', 20001, ?, ?)`,
		`INSERT INTO deployments VALUES ('dep_l', 'prj_l', 'ten_l', 'x', 'running', 20001, 'u', 0, ?, ?)`,
	} {
		args := []any{now}
		if strings.Count(q, "?") == 2 {
			args = append(args, now)
		}
		if _, err := db.Exec(q, args...); err != nil {
			t.Fatal(err)
		}
	}
	_ = db.Close()

	n := startNode(t, dbPath, filepath.Join(dir, "src"), 26700)
	results := n.srv.RestoreWorkloads(context.Background())
	if len(results) != 1 || results[0].Restored || results[0].Reason != errArtifactNotRecorded.Error() {
		t.Fatalf("unexpected legacy restore: %+v", results)
	}
	d, _ := n.store.GetDeployment("ten_l", "dep_l")
	p, _ := n.store.GetProject("ten_l", "prj_l")
	if d.Status != controlplane.StatusFailed || p.ActivePort != 0 {
		t.Fatalf("legacy deployment should be failed with no port: dep=%+v project=%+v", d, p)
	}
}

// A redeploy builds into its own artifact directory, so the active
// deployment's binary is never overwritten; once the new deployment is
// active, the superseded artifact is removed.
func TestDeploy_ArtifactPerDeployment(t *testing.T) {
	dir := t.TempDir()
	sourceRoot := filepath.Join(dir, "src")
	n := startNode(t, filepath.Join(dir, "cloud.db"), sourceRoot, 26800)
	tenant := n.store.CreateTenant("Redeploy", "pro")
	proj, first := deployAndWait(t, n, sourceRoot, tenant, "redeploy")

	src := filepath.Join(sourceRoot, tenant.ID, "redeploy")
	dep, err := n.srv.executeDeploy(context.Background(), proj, src, "c0ffee2", apiProvenance())
	if err != nil {
		t.Fatal(err)
	}
	second := waitDeployment(t, n.store, tenant.ID, dep.ID)
	if second.ArtifactPath == first.ArtifactPath {
		t.Fatalf("redeploy reused artifact path %s", first.ArtifactPath)
	}
	if err := verifyArtifact(second.ArtifactPath, second.ArtifactSHA256); err != nil {
		t.Fatalf("new artifact: %v", err)
	}
	if _, err := os.Stat(filepath.Dir(first.ArtifactPath)); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("superseded artifact directory should be removed, stat err=%v", err)
	}
	old, _ := n.store.GetDeployment(tenant.ID, first.ID)
	p, _ := n.store.GetProject(tenant.ID, proj.ID)
	if old.Status != controlplane.StatusStopped || p.ActiveDeploymentID != second.ID {
		t.Fatalf("superseded deployment %s, active %s", old.Status, p.ActiveDeploymentID)
	}
}
