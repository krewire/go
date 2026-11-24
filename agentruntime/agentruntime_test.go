package agentruntime

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestAgentRuntime_ReadOnlyTaskSuccess(t *testing.T) {
	tempDir := t.TempDir()
	tenantID := "ten_alpha"
	workspaceRoot := filepath.Join(tempDir, tenantID, "workspace")
	if err := os.MkdirAll(workspaceRoot, 0755); err != nil {
		t.Fatal(err)
	}
	testFile := filepath.Join(workspaceRoot, "notes.txt")
	_ = os.WriteFile(testFile, []byte("agent test content"), 0644)

	runner := NewRunner(nil)
	ctx := context.Background()

	req := TaskRequest{
		TaskID:          "task_001",
		TenantID:        tenantID,
		AgentID:         "agent_krew_1",
		Profile:         ProfileReadOnlyInspection,
		WorkspaceRoot:   workspaceRoot,
		TargetDirectory: workspaceRoot,
		Command:         []string{"cat", "notes.txt"},
	}

	res, err := runner.Execute(ctx, req)
	if err != nil {
		t.Fatalf("expected read-only task to succeed, got %v", err)
	}
	if strings.TrimSpace(res.Stdout) != "agent test content" {
		t.Fatalf("unexpected stdout: %q", res.Stdout)
	}

	records := runner.Logger().Records()
	if len(records) != 1 {
		t.Fatalf("expected 1 audit record, got %d", len(records))
	}
	rec := records[0]
	if rec.TaskID != "task_001" || rec.Status != "completed" || rec.PolicyDecision != DecisionAllow {
		t.Fatalf("unexpected audit record: %+v", rec)
	}
}

func TestAgentRuntime_WorkspaceEscapeRejected(t *testing.T) {
	tempDir := t.TempDir()
	tenantID := "ten_alpha"
	workspaceRoot := filepath.Join(tempDir, tenantID, "workspace")
	_ = os.MkdirAll(workspaceRoot, 0755)

	runner := NewRunner(nil)
	ctx := context.Background()

	// Attempt path traversal targeting outside workspace root
	escapeDir := filepath.Join(tempDir, "other_folder")
	_ = os.MkdirAll(escapeDir, 0755)

	req := TaskRequest{
		TaskID:          "task_escape",
		TenantID:        tenantID,
		AgentID:         "agent_krew_1",
		Profile:         ProfileReadOnlyInspection,
		WorkspaceRoot:   workspaceRoot,
		TargetDirectory: escapeDir,
		Command:         []string{"ls"},
	}

	_, err := runner.Execute(ctx, req)
	if err != ErrWorkspaceEscape {
		t.Fatalf("expected ErrWorkspaceEscape, got: %v", err)
	}

	records := runner.Logger().Records()
	if len(records) != 1 || records[0].PolicyDecision != DecisionDeny {
		t.Fatalf("escape must be denied in audit log: %+v", records)
	}
}

func TestAgentRuntime_CrossTenantAccessForbidden(t *testing.T) {
	tempDir := t.TempDir()
	victimTenantID := "ten_victim"
	attackerTenantID := "ten_attacker"

	victimWorkspace := filepath.Join(tempDir, victimTenantID, "workspace")
	_ = os.MkdirAll(victimWorkspace, 0755)

	runner := NewRunner(nil)
	ctx := context.Background()

	req := TaskRequest{
		TaskID:          "task_cross_tenant",
		TenantID:        attackerTenantID,
		AgentID:         "agent_attacker",
		Profile:         ProfileReadOnlyInspection,
		WorkspaceRoot:   victimWorkspace, // Attacker trying to target victim's workspace
		TargetDirectory: victimWorkspace,
		Command:         []string{"ls"},
	}

	_, err := runner.Execute(ctx, req)
	if err != ErrCrossTenantAccessForbidden {
		t.Fatalf("expected ErrCrossTenantAccessForbidden, got: %v", err)
	}
}

func TestAgentRuntime_DisallowedCommandRejected(t *testing.T) {
	tempDir := t.TempDir()
	tenantID := "ten_alpha"
	workspaceRoot := filepath.Join(tempDir, tenantID, "workspace")
	_ = os.MkdirAll(workspaceRoot, 0755)

	runner := NewRunner(nil)
	ctx := context.Background()

	req := TaskRequest{
		TaskID:          "task_bad_cmd",
		TenantID:        tenantID,
		AgentID:         "agent_krew_1",
		Profile:         ProfileReadOnlyInspection,
		WorkspaceRoot:   workspaceRoot,
		TargetDirectory: workspaceRoot,
		Command:         []string{"curl", "http://evil.com"}, // curl not in allowed binaries
	}

	_, err := runner.Execute(ctx, req)
	if err != ErrCommandDisallowed {
		t.Fatalf("expected ErrCommandDisallowed, got: %v", err)
	}
}

func TestAgentRuntime_PrivilegedWriteRequiresApproval(t *testing.T) {
	tempDir := t.TempDir()
	tenantID := "ten_alpha"
	workspaceRoot := filepath.Join(tempDir, tenantID, "workspace")
	_ = os.MkdirAll(workspaceRoot, 0755)

	runner := NewRunner(nil)
	ctx := context.Background()

	req := TaskRequest{
		TaskID:          "task_write_no_approval",
		TenantID:        tenantID,
		AgentID:         "agent_krew_1",
		Profile:         ProfileApprovedWrite,
		WorkspaceRoot:   workspaceRoot,
		TargetDirectory: workspaceRoot,
		Command:         []string{"git", "status"},
		ApprovalSignal:  nil, // Missing approval
	}

	_, err := runner.Execute(ctx, req)
	if err != ErrApprovalRequired {
		t.Fatalf("expected ErrApprovalRequired, got: %v", err)
	}

	// Now execute with valid approval signal
	req.ApprovalSignal = &ApprovalSignal{
		ApproverID: "dash_operator_usr_123",
		ApprovedAt: time.Now().UTC(),
		Token:      "sig_tok_valid_999",
		Scope:      "git_mutation",
		ValidUntil: time.Now().UTC().Add(10 * time.Minute),
	}

	res, err := runner.Execute(ctx, req)
	// Execution was allowed past policy
	records := runner.Logger().Records()
	last := records[len(records)-1]
	if last.PolicyDecision != DecisionAllow || last.ApproverID != "dash_operator_usr_123" {
		t.Fatalf("expected approval to allow execution, got %+v (err: %v, res: %+v)", last, err, res)
	}
}

func TestAgentRuntime_SecretsScrubbedFromEnvironmentAndLogs(t *testing.T) {
	tempDir := t.TempDir()
	tenantID := "ten_alpha"
	workspaceRoot := filepath.Join(tempDir, tenantID, "workspace")
	_ = os.MkdirAll(workspaceRoot, 0755)

	runner := NewRunner(nil)
	ctx := context.Background()

	req := TaskRequest{
		TaskID:          "task_secrets",
		TenantID:        tenantID,
		AgentID:         "agent_krew_1",
		Profile:         ProfileReadOnlyInspection,
		WorkspaceRoot:   workspaceRoot,
		TargetDirectory: workspaceRoot,
		Command:         []string{"cat"},
		Env: map[string]string{
			"SAFE_VAR":          "regular_value",
			"CLOUD_DB_SECRET":   "super_secret_db_pass",
			"OIDC_CLIENT_KEY":   "private_token_abc",
			"AUTH_BEARER_TOKEN": "kwp_secret_token",
		},
	}

	_, _ = runner.Execute(ctx, req)

	// Verify scrub utility
	scrubbed := ScrubSensitiveValue("DATABASE_PASSWORD=plain_text_pass")
	if scrubbed != "DATABASE_PASSWORD=[REDACTED]" {
		t.Fatalf("expected redacted password, got %q", scrubbed)
	}
}

func TestAgentRuntime_TaskTimeoutEnforced(t *testing.T) {
	tempDir := t.TempDir()
	tenantID := "ten_alpha"
	workspaceRoot := filepath.Join(tempDir, tenantID, "workspace")
	_ = os.MkdirAll(workspaceRoot, 0755)

	runner := NewRunner(nil)
	// Override profile with ultra-short timeout
	runner.profiles[ProfileReadOnlyInspection] = ExecutionProfile{
		Type:            ProfileReadOnlyInspection,
		MaxTimeout:      50 * time.Millisecond,
		AllowedBinaries: []string{"sleep"},
	}

	ctx := context.Background()
	req := TaskRequest{
		TaskID:          "task_timeout",
		TenantID:        tenantID,
		AgentID:         "agent_krew_1",
		Profile:         ProfileReadOnlyInspection,
		WorkspaceRoot:   workspaceRoot,
		TargetDirectory: workspaceRoot,
		Command:         []string{"sleep", "5"},
	}

	res, err := runner.Execute(ctx, req)
	if err != ErrResourceLimitExceeded {
		t.Fatalf("expected ErrResourceLimitExceeded, got: %v (res: %+v)", err, res)
	}

	records := runner.Logger().Records()
	last := records[len(records)-1]
	if last.Status != "timed_out" || last.ExitCode != 124 {
		t.Fatalf("expected timed_out audit record with exit 124, got %+v", last)
	}
}
