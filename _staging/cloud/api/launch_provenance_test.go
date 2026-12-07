package api

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/krewire/services/auth/audit"
	"github.com/krewire/services/auth/identity"
	"github.com/krewire/services/auth/rbac"
	"github.com/krewire/services/cloud/controlplane"
	"github.com/krewire/services/cloud/supervisor"
)

func TestBuildProvenance(t *testing.T) {
	sess := &identity.Session{ID: "sess_1", UserID: "usr_1", TenantID: "ten_1"}

	p, err := buildProvenance(nil, sess)
	if err != nil || p.Origin != controlplane.OriginAPI || p.ActorID != "usr_1" || p.SessionID != "sess_1" {
		t.Fatalf("default provenance = %+v, %v", p, err)
	}

	approved := &provenanceReq{Origin: "agent", TaskID: "task-1", AgentID: "krew", AgentRunID: "run-1", ApprovalID: "appr-1", ApprovalDecision: "approved", ApprovedBy: "usr_2"}
	if p, err := buildProvenance(approved, sess); err != nil || p.ActorID != "usr_1" || p.AgentRunID != "run-1" {
		t.Fatalf("approved agent launch = %+v, %v", p, err)
	}

	cases := []struct {
		name string
		req  provenanceReq
		want error
	}{
		{"unknown origin", provenanceReq{Origin: "cron"}, ErrInvalidProvenance},
		{"server-only origin", provenanceReq{Origin: controlplane.OriginGitWebhook}, ErrInvalidProvenance},
		{"agent without approval", provenanceReq{Origin: "agent", TaskID: "t", AgentRunID: "r"}, ErrAgentApprovalRequired},
		{"agent with rejected approval", provenanceReq{Origin: "agent", TaskID: "t", AgentRunID: "r", ApprovalID: "a", ApprovalDecision: "rejected"}, ErrAgentApprovalRequired},
		{"agent without task", provenanceReq{Origin: "agent", AgentRunID: "r", ApprovalID: "a", ApprovalDecision: "approved"}, ErrAgentApprovalRequired},
		{"agent disguised as toolchain", provenanceReq{Origin: "toolchain", AgentRunID: "r"}, ErrInvalidProvenance},
		{"control characters", provenanceReq{Origin: "toolchain", TaskID: "a\nb"}, ErrInvalidProvenance},
	}
	for _, c := range cases {
		if _, err := buildProvenance(&c.req, sess); !errors.Is(err, c.want) {
			t.Errorf("%s: err = %v, want %v", c.name, err, c.want)
		}
	}
}

// launchEvents returns the workload launch audit events of a tenant.
func launchEvents(t *testing.T, ledger *audit.MemoryLedger, tenantID string) []*audit.Event {
	t.Helper()
	events, err := ledger.Query(context.Background(), audit.Filter{TenantID: tenantID, Action: AuditActionWorkloadLaunch})
	if err != nil {
		t.Fatal(err)
	}
	return events
}

func postDeploy(t *testing.T, h http.Handler, pat string, body map[string]any) *httptest.ResponseRecorder {
	t.Helper()
	raw, _ := json.Marshal(body)
	req := httptest.NewRequest("POST", "/api/v1/deploy", bytes.NewReader(raw))
	req.Header.Set("Authorization", "Bearer "+pat)
	req.Header.Set("Content-Type", "application/json")
	w := httptest.NewRecorder()
	h.ServeHTTP(w, req)
	return w
}

func waitRunning(t *testing.T, store controlplane.Store, tenantID, depID string) *controlplane.Deployment {
	t.Helper()
	deadline := time.Now().Add(90 * time.Second)
	for time.Now().Before(deadline) {
		d, _ := store.GetDeployment(tenantID, depID)
		if d != nil && d.Status == controlplane.StatusRunning {
			return d
		}
		if d != nil && d.Status == controlplane.StatusFailed {
			t.Fatalf("deployment failed: %s %v", d.FailureReason, d.Logs)
		}
		time.Sleep(100 * time.Millisecond)
	}
	t.Fatalf("deployment %s did not reach running", depID)
	return nil
}

// TestLaunchProvenance_AgentAndToolchainShareOnePolicy checks that human,
// toolchain and agent launches go through the same authorization, admission
// and audit path, are distinguishable in the audit record, and that an
// agent cannot launch without an approval or for an untrusted tenant.
func TestLaunchProvenance_AgentAndToolchainShareOnePolicy(t *testing.T) {
	srv, tokens, _, _, store, ledger := setupE2EEnvironment(t)
	defer srv.supervisor.DrainAll(time.Second)
	h := srv.Handler()
	ctx := context.Background()

	tenant := store.CreateTenant("Agentic Corp", "pro")
	pat, _, err := tokens.Generate(ctx, "usr_dev", tenant.ID, []string{rbac.RoleDeveloper.Name}, time.Hour)
	if err != nil {
		t.Fatal(err)
	}
	proj, err := store.CreateProject(tenant.ID, "svc", "prov-svc", "app", nil)
	if err != nil {
		t.Fatal(err)
	}
	src := filepath.Join(srv.sourceRoot, tenant.ID, "svc")
	writeWorkload(t, src)
	deploy := func(prov map[string]any) *httptest.ResponseRecorder {
		body := map[string]any{"project_id": proj.ID, "source_dir": src, "commit_sha": "c1"}
		if prov != nil {
			body["provenance"] = prov
		}
		return postDeploy(t, h, pat, body)
	}

	// 1. An agent launch without an approval is refused before anything runs.
	if w := deploy(map[string]any{"origin": "agent", "task_id": "task-7", "agent_run_id": "run-1"}); w.Code != http.StatusForbidden {
		t.Fatalf("agent launch without approval: %d %s", w.Code, w.Body)
	}
	if ev := launchEvents(t, ledger, tenant.ID); len(ev) != 0 {
		t.Fatalf("refused provenance produced launch events: %+v", ev)
	}

	// 2. A toolchain launch and an approved agent launch both succeed.
	w := deploy(map[string]any{"origin": "toolchain", "client": "krew/0.4.0", "task_id": "task-7"})
	if w.Code != http.StatusAccepted {
		t.Fatalf("toolchain launch: %d %s", w.Code, w.Body)
	}
	var toolDep controlplane.Deployment
	_ = json.NewDecoder(w.Body).Decode(&toolDep)
	waitRunning(t, store, tenant.ID, toolDep.ID)

	w = deploy(map[string]any{
		"origin": "agent", "client": "krew/0.4.0", "task_id": "task-7", "agent_id": "krew-agent",
		"agent_run_id": "run-2", "approval_id": "appr-9", "approval_decision": "approved", "approved_by": "usr_lead",
		"policy_context": map[string]string{"policy": "deploy-v1"},
		// Server-owned fields are ignored when a client sends them.
		"actor_id": "usr_spoofed", "isolation_profile": "none",
	})
	if w.Code != http.StatusAccepted {
		t.Fatalf("approved agent launch: %d %s", w.Code, w.Body)
	}
	var agentDep controlplane.Deployment
	_ = json.NewDecoder(w.Body).Decode(&agentDep)
	running := waitRunning(t, store, tenant.ID, agentDep.ID)

	p := running.Provenance
	if p == nil || p.Origin != controlplane.OriginAgent || p.ActorID != "usr_dev" || p.AgentRunID != "run-2" ||
		p.ApprovalID != "appr-9" || p.IsolationProfile != string(supervisor.ProfileHostProcess) || p.IsolationMode != string(supervisor.IsolationModeTrustedOnly) {
		t.Fatalf("stored agent provenance = %+v", p)
	}
	inst, err := srv.supervisor.GetInstance(agentDep.ID)
	if err != nil || inst.Labels["origin"] != "agent" || inst.Labels["agent_run_id"] != "run-2" || inst.Profile != supervisor.ProfileHostProcess {
		t.Fatalf("instance labels = %+v (%v)", inst, err)
	}

	events := launchEvents(t, ledger, tenant.ID)
	origins := map[string]*audit.Event{}
	for _, e := range events {
		origins[e.Metadata["origin"].(string)] = e
	}
	if len(events) != 2 || origins["toolchain"] == nil || origins["agent"] == nil {
		t.Fatalf("launch events = %+v", events)
	}
	ag := origins["agent"]
	if ag.ActorID != "usr_dev" || ag.Status != "success" || ag.TargetID != agentDep.ID ||
		ag.Metadata["agent_run_id"] != "run-2" || ag.Metadata["approval_id"] != "appr-9" ||
		ag.Metadata["isolation_profile"] != string(supervisor.ProfileHostProcess) {
		t.Fatalf("agent launch event = %+v", ag)
	}
	if origins["toolchain"].Metadata["agent_run_id"] != nil {
		t.Fatalf("toolchain event carries agent fields: %+v", origins["toolchain"])
	}

	// 3. Usage is observable through the API for the tenant that owns it.
	req := httptest.NewRequest("GET", "/api/v1/deployments/"+agentDep.ID+"/usage", nil)
	req.Header.Set("Authorization", "Bearer "+pat)
	uw := httptest.NewRecorder()
	h.ServeHTTP(uw, req)
	var u supervisor.Usage
	if uw.Code != http.StatusOK || json.NewDecoder(uw.Body).Decode(&u) != nil || u.Profile != supervisor.ProfileHostProcess || u.PID == 0 {
		t.Fatalf("usage: %d %s", uw.Code, uw.Body)
	}

	// 4. The same approved agent cannot launch for an untrusted tenant:
	// approval does not override the isolation policy. The refusal is audited.
	if err := store.SetTenantTrusted(tenant.ID, false); err != nil {
		t.Fatal(err)
	}
	w = deploy(map[string]any{"origin": "agent", "task_id": "task-8", "agent_run_id": "run-3", "approval_id": "appr-10", "approval_decision": "approved"})
	if w.Code != http.StatusForbidden {
		t.Fatalf("agent launch for untrusted tenant: %d %s", w.Code, w.Body)
	}
	var denied *audit.Event
	for _, e := range launchEvents(t, ledger, tenant.ID) {
		if e.Status == "denied" {
			denied = e
		}
	}
	if denied == nil || denied.Metadata["agent_run_id"] != "run-3" || denied.Metadata["reason"] == nil {
		t.Fatalf("denied agent launch not audited: %+v", denied)
	}
}

// TestLaunchProvenance_StrictModeWithoutSandboxFailsClosed checks that a
// supervisor switched to strict_enforced without a verified sandbox refuses
// every launch, trusted or not, instead of falling back to host processes.
func TestLaunchProvenance_StrictModeWithoutSandboxFailsClosed(t *testing.T) {
	srv, tokens, _, _, store, _ := setupE2EEnvironment(t)
	srv.supervisor.SetIsolationMode(supervisor.IsolationModeStrictEnforced)
	tenant := store.CreateTenant("Trusted Corp", "pro")
	pat, _, _ := tokens.Generate(context.Background(), "usr_dev", tenant.ID, []string{rbac.RoleDeveloper.Name}, time.Hour)
	proj, _ := store.CreateProject(tenant.ID, "svc", "strict-svc", "app", nil)
	src := filepath.Join(srv.sourceRoot, tenant.ID, "svc")
	if err := os.MkdirAll(src, 0o755); err != nil {
		t.Fatal(err)
	}
	w := postDeploy(t, srv.Handler(), pat, map[string]any{"project_id": proj.ID, "source_dir": src})
	if w.Code != http.StatusServiceUnavailable {
		t.Fatalf("strict_enforced without sandbox: %d %s", w.Code, w.Body)
	}
}
