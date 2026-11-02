package controlplane

import (
	"testing"
)

func TestControlplaneStore(t *testing.T) {
	store := NewStore()

	// 1. Create Tenant
	tenant := store.CreateTenant("Acme Corp", "free")
	if tenant.ID == "" || tenant.MaxProjects != 5 {
		t.Fatalf("unexpected tenant: %+v", tenant)
	}

	// 2. Create Project
	proj, err := store.CreateProject(tenant.ID, "My Web App", "my-app", "app", map[string]string{
		"PORT": "8080",
	})
	if err != nil {
		t.Fatalf("failed to create project: %v", err)
	}
	if proj.Slug != "my-app" {
		t.Fatalf("expected slug 'my-app', got %s", proj.Slug)
	}

	// Duplicate slug should fail
	_, err = store.CreateProject(tenant.ID, "Duplicate", "my-app", "app", nil)
	if err != ErrDuplicateSlug {
		t.Fatalf("expected ErrDuplicateSlug, got %v", err)
	}

	// 3. Deployment Lifecycle
	dep, err := store.CreateDeployment(tenant.ID, proj.ID, "abc1234")
	if err != nil {
		t.Fatalf("failed to create deployment: %v", err)
	}
	if dep.Status != StatusQueued {
		t.Fatalf("expected status queued, got %s", dep.Status)
	}

	_ = store.AppendDeploymentLog(dep.ID, "Step 1: Compiling Go binary...")
	_ = store.AppendDeploymentLog(dep.ID, "Step 2: Binary compiled successfully.")

	err = store.UpdateDeploymentStatus(dep.ID, StatusRunning, 9001, "https://my-app.krewire.dev", 0)
	if err != nil {
		t.Fatalf("failed to update deployment status: %v", err)
	}

	updatedDep, err := store.GetDeployment(tenant.ID, dep.ID)
	if err != nil {
		t.Fatalf("failed to get deployment: %v", err)
	}
	if updatedDep.Status != StatusRunning || updatedDep.Port != 9001 {
		t.Fatalf("unexpected updated deployment: %+v", updatedDep)
	}
	if len(updatedDep.Logs) != 2 {
		t.Fatalf("expected 2 log lines, got %d", len(updatedDep.Logs))
	}

	// Project active port should reflect deployment
	p, err := store.GetProject(tenant.ID, proj.ID)
	if err != nil {
		t.Fatalf("failed to get project: %v", err)
	}
	if p.ActivePort != 9001 {
		t.Fatalf("expected project active port 9001, got %d", p.ActivePort)
	}

	// 4. Test Paginated Logs on MemoryStore
	res, err := store.GetDeploymentLogs(tenant.ID, dep.ID, LogQueryOptions{Limit: 1, Offset: 0})
	if err != nil {
		t.Fatalf("GetDeploymentLogs: %v", err)
	}
	if res.Total != 2 || len(res.Logs) != 1 || !res.HasMore {
		t.Fatalf("unexpected pagination result: %+v", res)
	}
	if res.Logs[0] != "Step 1: Compiling Go binary..." {
		t.Errorf("unexpected log in page 1: %q", res.Logs[0])
	}
}
