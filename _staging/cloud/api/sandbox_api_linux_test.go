//go:build linux

package api

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/krewire/services/auth/rbac"
	"github.com/krewire/services/cloud/controlplane"
	"github.com/krewire/services/cloud/supervisor"
)

// TestStrictEnforced_UntrustedTenantRunsSandboxed deploys an untrusted
// tenant's workload through the public API in strict_enforced mode: it is
// admitted only because it runs in the namespace sandbox, and a source tree
// that tries to read outside itself is refused at build time.
func TestStrictEnforced_UntrustedTenantRunsSandboxed(t *testing.T) {
	srv, tokens, _, _, store, ledger := setupE2EEnvironment(t)
	p := supervisor.DefaultSandboxPolicy()
	p.CgroupRoot = os.Getenv("KREWIRE_TEST_CGROUP_ROOT")
	iso := supervisor.Isolation{Mode: supervisor.IsolationModeStrictEnforced, Sandbox: &p}
	if os.Geteuid() == 0 {
		iso.RunAs, iso.UID, iso.GID = true, 10001, 10001
	}
	if err := srv.supervisor.SetIsolation(iso); err != nil {
		if os.Getenv("KREWIRE_REQUIRE_SANDBOX") == "1" {
			t.Fatalf("sandbox preflight failed: %v", err)
		}
		t.Skipf("sandbox unavailable: %v", err)
	}
	defer srv.supervisor.DrainAll(2 * time.Second)
	h := srv.Handler()

	tenant := store.CreateTenant("Untrusted Inc", "free")
	if err := store.SetTenantTrusted(tenant.ID, false); err != nil {
		t.Fatal(err)
	}
	pat, _, _ := tokens.Generate(context.Background(), "usr_u", tenant.ID, []string{rbac.RoleDeveloper.Name}, time.Hour)
	proj, _ := store.CreateProject(tenant.ID, "svc", "sandboxed-svc", "app", nil)
	src := filepath.Join(srv.sourceRoot, tenant.ID, "svc")
	writeWorkload(t, src)

	w := postDeploy(t, h, pat, map[string]any{"project_id": proj.ID, "source_dir": src, "provenance": map[string]any{"origin": "toolchain", "task_id": "t-1"}})
	if w.Code != http.StatusAccepted {
		t.Fatalf("deploy: %d %s", w.Code, w.Body)
	}
	var dep controlplane.Deployment
	_ = json.NewDecoder(w.Body).Decode(&dep)
	running := waitRunning(t, store, tenant.ID, dep.ID)
	if running.Provenance.IsolationProfile != string(supervisor.ProfileNamespaceSandbox) {
		t.Fatalf("provenance profile = %q", running.Provenance.IsolationProfile)
	}
	resp, err := http.Get(fmt.Sprintf("http://127.0.0.1:%d/healthz", running.Port))
	if err != nil || resp.StatusCode != http.StatusOK {
		t.Fatalf("sandboxed workload not reachable through ingress: %v", err)
	}
	resp.Body.Close()

	req := httptest.NewRequest("GET", "/api/v1/deployments/"+dep.ID+"/usage", nil)
	req.Header.Set("Authorization", "Bearer "+pat)
	uw := httptest.NewRecorder()
	h.ServeHTTP(uw, req)
	var u supervisor.Usage
	if json.NewDecoder(uw.Body).Decode(&u) != nil || u.Profile != supervisor.ProfileNamespaceSandbox ||
		u.MemoryLimitBytes != p.MemoryMB<<20 || u.PIDsLimit != p.PIDs || u.MemoryCurrentBytes == 0 {
		t.Fatalf("usage: %d %s", uw.Code, uw.Body)
	}

	// A source tree escaping through a symlink is refused before building.
	if err := os.Symlink("/etc/passwd", filepath.Join(src, "leak.go")); err != nil {
		t.Fatal(err)
	}
	w = postDeploy(t, h, pat, map[string]any{"project_id": proj.ID, "source_dir": src})
	_ = json.NewDecoder(w.Body).Decode(&dep)
	deadline := time.Now().Add(30 * time.Second)
	for time.Now().Before(deadline) {
		d, _ := store.GetDeployment(tenant.ID, dep.ID)
		if d != nil && d.Status == controlplane.StatusFailed {
			if !strings.Contains(d.FailureReason, "outside the build directory") {
				t.Fatalf("failure reason = %q", d.FailureReason)
			}
			break
		}
		if d != nil && d.Status == controlplane.StatusRunning {
			t.Fatal("escaping source tree was built and deployed")
		}
		time.Sleep(100 * time.Millisecond)
	}

	if len(launchEvents(t, ledger, tenant.ID)) != 2 {
		t.Fatal("sandboxed launches not audited")
	}
}
