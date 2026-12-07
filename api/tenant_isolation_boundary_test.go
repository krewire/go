package api

import (
	"bytes"
	"context"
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

// TestTenantIsolation_UntrustedTenantRejectedInHostMode verifies that an untrusted
// tenant cannot deploy workloads in host process mode under the default trusted_only
// isolation policy (ref cloud#26).
func TestTenantIsolation_UntrustedTenantRejectedInHostMode(t *testing.T) {
	tempDir := t.TempDir()
	dbPath := filepath.Join(tempDir, "isolation.db")
	sourceRoot := filepath.Join(tempDir, "src")
	_ = os.MkdirAll(sourceRoot, 0755)
	writeWorkload(t, sourceRoot)

	node := startNode(t, dbPath, sourceRoot, 31000)

	// Create tenant and mark explicitly untrusted
	ten := node.store.CreateTenant("Untrusted Corp", "free")
	if err := node.store.SetTenantTrusted(ten.ID, false); err != nil {
		t.Fatalf("set tenant untrusted: %v", err)
	}

	trusted, err := node.store.IsTenantTrusted(ten.ID)
	if err != nil || trusted {
		t.Fatalf("expected tenant to be untrusted, got %v (%v)", trusted, err)
	}

	proj, err := node.store.CreateProject(ten.ID, "UntrustedApp", "untrusted-app", "app", nil)
	if err != nil {
		t.Fatalf("create project: %v", err)
	}

	src := filepath.Join(sourceRoot, ten.ID, "untrusted-app")
	writeWorkload(t, src)

	// Attempt deployment: must fail closed with ErrUntrustedTenantDeploymentRejected
	_, err = node.srv.executeDeploy(context.Background(), proj, src, "commit_untrusted", apiProvenance())
	if err != supervisor.ErrUntrustedTenantDeploymentRejected {
		t.Fatalf("expected ErrUntrustedTenantDeploymentRejected, got: %v", err)
	}

	// Now mark tenant as trusted
	if err := node.store.SetTenantTrusted(ten.ID, true); err != nil {
		t.Fatalf("set tenant trusted: %v", err)
	}

	// Deployment should now succeed
	dep, err := node.srv.executeDeploy(context.Background(), proj, src, "commit_trusted", apiProvenance())
	if err != nil {
		t.Fatalf("deployment for trusted tenant failed: %v", err)
	}
	waitDeployment(t, node.store, ten.ID, dep.ID)

	code, body := node.get("untrusted-app.krewire.dev")
	if code != http.StatusOK || body != "greeting= secret=" {
		t.Fatalf("expected 200 OK after trust grant, got %d %q", code, body)
	}
}

// TestTenantIsolation_PermissiveDevModeAllowsUntrusted verifies that local
// development mode permits untrusted tenants with explicit warning.
func TestTenantIsolation_PermissiveDevModeAllowsUntrusted(t *testing.T) {
	tempDir := t.TempDir()
	dbPath := filepath.Join(tempDir, "dev_isolation.db")
	sourceRoot := filepath.Join(tempDir, "src")
	_ = os.MkdirAll(sourceRoot, 0755)

	node := startNode(t, dbPath, sourceRoot, 32000)
	node.sup.SetIsolationMode(supervisor.IsolationModePermissiveDev)

	ten := node.store.CreateTenant("Dev Untrusted", "free")
	_ = node.store.SetTenantTrusted(ten.ID, false)

	proj, _ := node.store.CreateProject(ten.ID, "DevApp", "dev-app", "app", map[string]string{"GREETING": "dev-hello"})
	src := filepath.Join(sourceRoot, ten.ID, "dev-app")
	writeWorkload(t, src)

	dep, err := node.srv.executeDeploy(context.Background(), proj, src, "commit_dev", apiProvenance())
	if err != nil {
		t.Fatalf("permissive dev mode should allow deployment, got: %v", err)
	}
	waitDeployment(t, node.store, ten.ID, dep.ID)

	code, body := node.get("dev-app.krewire.dev")
	if code != http.StatusOK || body != "greeting=dev-hello secret=" {
		t.Fatalf("expected 200 OK in permissive dev mode, got %d %q", code, body)
	}
}

// TestTenantIsolation_RestoreSkipsUntrustedTenant verifies that restore logic
// skips workloads belonging to untrusted tenants.
func TestTenantIsolation_RestoreSkipsUntrustedTenant(t *testing.T) {
	tempDir := t.TempDir()
	dbPath := filepath.Join(tempDir, "restore_isolation.db")
	sourceRoot := filepath.Join(tempDir, "src")
	_ = os.MkdirAll(sourceRoot, 0755)

	node := startNode(t, dbPath, sourceRoot, 33000)
	ten := node.store.CreateTenant("Restore Untrusted", "free")
	proj, _ := node.store.CreateProject(ten.ID, "App", "app-iso", "app", nil)
	d, _ := node.store.CreateDeployment(ten.ID, proj.ID, "c1")
	_ = node.store.SetDeploymentArtifact(d.ID, "/bin/true", "sha")
	_, _ = node.store.ActivateDeployment(d.ID, 33001, "app-iso.krewire.dev")

	// Mark tenant untrusted
	_ = node.store.SetTenantTrusted(ten.ID, false)

	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()

	results := node.srv.RestoreWorkloads(ctx)
	if len(results) != 1 {
		t.Fatalf("expected 1 result, got %d", len(results))
	}
	if !results[0].Skipped || !strings.Contains(results[0].Reason, "cannot run in host process mode") {
		t.Fatalf("restore target should be skipped for untrusted tenant: %+v", results[0])
	}
}

// TestTenantIsolation_APITrustEndpointEnforcesRBAC verifies that only superadmins
// can mutate the tenant trust posture.
func TestTenantIsolation_APITrustEndpointEnforcesRBAC(t *testing.T) {
	srv, sessionStore, _, store := setupAuthServer(t, false)
	handler := srv.Handler()
	home := store.CreateTenant("Home", "free")
	targetTenant := store.CreateTenant("Target Org", "free")

	cases := []struct {
		name string
		role string
		want int
	}{
		{"developer", rbac.RoleDeveloper.Name, http.StatusForbidden},
		{"org_admin", rbac.RoleOrgAdmin.Name, http.StatusForbidden},
		{"viewer", rbac.RoleViewer.Name, http.StatusForbidden},
		{"superadmin", rbac.RoleSuperAdmin.Name, http.StatusOK},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			sess := createTestSession(t, sessionStore, "sess_trust_"+tc.name, home.ID, tc.role)
			req := httptest.NewRequest("PUT", "/api/v1/tenants/"+targetTenant.ID+"/trust", bytes.NewReader([]byte(`{"trusted":false}`)))
			req.Header.Set("Authorization", "Bearer "+sess.ID)
			w := httptest.NewRecorder()
			handler.ServeHTTP(w, req)
			if w.Code != tc.want {
				t.Fatalf("expected %d for %s, got %d: %s", tc.want, tc.role, w.Code, w.Body.String())
			}
		})
	}

	// Verify the trust status was updated by the superadmin call
	trusted, err := store.IsTenantTrusted(targetTenant.ID)
	if err != nil || trusted {
		t.Fatalf("target tenant should now be untrusted, got %v (%v)", trusted, err)
	}
}

// apiProvenance is the provenance of a plain API launch in tests.
func apiProvenance() *controlplane.LaunchProvenance {
	return &controlplane.LaunchProvenance{Origin: controlplane.OriginAPI}
}
