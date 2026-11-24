package agentruntime

import (
	"bytes"
	"context"
	"fmt"
	"os/exec"
	"path/filepath"
	"strings"
	"time"

	"github.com/krewire/krewire/pkg/sec"
)

// TaskRequest defines the input parameters for executing an isolated agent task.
type TaskRequest struct {
	TaskID          string            `json:"task_id"`
	TenantID        string            `json:"tenant_id"`
	AgentID         string            `json:"agent_id"`
	Profile         ProfileType       `json:"profile"`
	WorkspaceRoot   string            `json:"workspace_root"`
	TargetDirectory string            `json:"target_directory"`
	Command         []string          `json:"command"`
	Env             map[string]string `json:"env,omitempty"`
	ApprovalSignal  *ApprovalSignal   `json:"approval_signal,omitempty"`
}

// TaskResult contains the output and execution metrics of an agent task.
type TaskResult struct {
	ExitCode int           `json:"exit_code"`
	Stdout   string        `json:"stdout"`
	Stderr   string        `json:"stderr"`
	Duration time.Duration `json:"duration"`
}

// Runner coordinates policy-governed execution of AI agent tasks.
type Runner struct {
	logger   *AuditLogger
	profiles map[ProfileType]ExecutionProfile
}

// NewRunner creates a new isolated agent runtime runner.
func NewRunner(logger *AuditLogger) *Runner {
	if logger == nil {
		logger = NewAuditLogger()
	}
	return &Runner{
		logger: logger,
		profiles: map[ProfileType]ExecutionProfile{
			ProfileReadOnlyInspection: DefaultReadOnlyProfile(),
			ProfileBuildTest:          DefaultBuildTestProfile(),
			ProfileApprovedWrite:      DefaultApprovedWriteProfile(),
		},
	}
}

// Logger returns the audit logger instance.
func (r *Runner) Logger() *AuditLogger {
	return r.logger
}

// Execute validates policy boundaries and executes the agent task within an isolated sandbox.
func (r *Runner) Execute(ctx context.Context, req TaskRequest) (*TaskResult, error) {
	start := time.Now().UTC()
	record := TaskRecord{
		TaskID:          req.TaskID,
		TenantID:        req.TenantID,
		AgentID:         req.AgentID,
		Profile:         req.Profile,
		Command:         req.Command,
		TargetDirectory: req.TargetDirectory,
		Timestamp:       start,
	}

	if len(req.Command) == 0 {
		record.PolicyDecision = DecisionDeny
		record.Status = "rejected"
		record.Error = "empty command vector"
		r.logger.Record(record)
		return nil, fmt.Errorf("empty command vector")
	}

	// 1. Resolve Profile
	profile, exists := r.profiles[req.Profile]
	if !exists {
		profile = DefaultReadOnlyProfile()
	}

	// 2. Validate Tenant Isolation Boundary
	// The workspace root must be scoped to the tenant ID
	cleanRoot := filepath.Clean(req.WorkspaceRoot)
	if !strings.Contains(cleanRoot, req.TenantID) {
		record.PolicyDecision = DecisionDeny
		record.Status = "rejected"
		record.Error = ErrCrossTenantAccessForbidden.Error()
		r.logger.Record(record)
		return nil, ErrCrossTenantAccessForbidden
	}

	// 3. Validate Workspace Boundary via SafePath
	targetDir := req.TargetDirectory
	if targetDir == "" {
		targetDir = cleanRoot
	} else {
		targetDir = filepath.Clean(targetDir)
	}

	rel, err := filepath.Rel(cleanRoot, targetDir)
	if err != nil || strings.HasPrefix(rel, "..") || strings.HasPrefix(targetDir, "..") {
		record.PolicyDecision = DecisionDeny
		record.Status = "rejected"
		record.Error = ErrWorkspaceEscape.Error()
		r.logger.Record(record)
		return nil, ErrWorkspaceEscape
	}

	safeDir, err := sec.SafePath(cleanRoot, targetDir)
	if err != nil {
		record.PolicyDecision = DecisionDeny
		record.Status = "rejected"
		record.Error = ErrWorkspaceEscape.Error()
		r.logger.Record(record)
		return nil, ErrWorkspaceEscape
	}

	// 4. Validate Binary Allowlist
	bin := filepath.Base(req.Command[0])
	allowed := false
	for _, b := range profile.AllowedBinaries {
		if bin == b {
			allowed = true
			break
		}
	}
	if !allowed {
		record.PolicyDecision = DecisionDeny
		record.Status = "rejected"
		record.Error = ErrCommandDisallowed.Error()
		r.logger.Record(record)
		return nil, ErrCommandDisallowed
	}

	// 5. Check Approval Signal for Privileged Write Operations
	if profile.RequiresApproval {
		if req.ApprovalSignal == nil || !req.ApprovalSignal.IsValid() {
			record.PolicyDecision = DecisionRequireApproval
			record.Status = "rejected"
			record.Error = ErrApprovalRequired.Error()
			r.logger.Record(record)
			return nil, ErrApprovalRequired
		}
		record.ApproverID = req.ApprovalSignal.ApproverID
	}

	record.PolicyDecision = DecisionAllow

	// 6. Enforce Timeout Context
	timeout := profile.MaxTimeout
	if timeout <= 0 {
		timeout = 30 * time.Second
	}
	taskCtx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()

	// 7. Vectorized Process Execution with Scrubbed Environment
	cmd := exec.CommandContext(taskCtx, req.Command[0], req.Command[1:]...)
	cmd.Dir = safeDir

	// Build minimal, scrubbed environment
	env := []string{
		"AGENT_TASK_ID=" + req.TaskID,
		"AGENT_ID=" + req.AgentID,
		"TENANT_ID=" + req.TenantID,
		"PATH=/usr/local/go/bin:/usr/local/bin:/usr/bin:/bin",
	}
	for k, v := range req.Env {
		// Never pass environment variables matching sensitive patterns
		if isSensitiveKey(k) {
			continue
		}
		env = append(env, fmt.Sprintf("%s=%s", k, v))
	}
	cmd.Env = env

	var stdout, stderr bytes.Buffer
	cmd.Stdout = &stdout
	cmd.Stderr = &stderr

	runErr := cmd.Run()
	duration := time.Since(start)
	record.Duration = duration

	res := &TaskResult{
		Stdout:   stdout.String(),
		Stderr:   stderr.String(),
		Duration: duration,
	}

	if runErr != nil {
		if taskCtx.Err() == context.DeadlineExceeded {
			record.Status = "timed_out"
			record.ExitCode = 124
			record.Error = "task execution deadline exceeded"
			res.ExitCode = 124
			r.logger.Record(record)
			return res, ErrResourceLimitExceeded
		}
		if exitErr, ok := runErr.(*exec.ExitError); ok {
			res.ExitCode = exitErr.ExitCode()
		} else {
			res.ExitCode = 1
		}
		record.Status = "failed"
		record.ExitCode = res.ExitCode
		record.Error = runErr.Error()
		r.logger.Record(record)
		return res, runErr
	}

	record.Status = "completed"
	record.ExitCode = 0
	r.logger.Record(record)
	return res, nil
}

func isSensitiveKey(k string) bool {
	upper := strings.ToUpper(k)
	for _, p := range SensitivePatterns {
		if strings.Contains(upper, p) {
			return true
		}
	}
	return false
}
