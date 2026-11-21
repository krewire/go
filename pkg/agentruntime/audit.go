package agentruntime

import (
	"strings"
	"sync"
	"time"
)

// PolicyDecision records the policy enforcement verdict for an agent action.
type PolicyDecision string

const (
	DecisionAllow           PolicyDecision = "allow"
	DecisionDeny            PolicyDecision = "deny"
	DecisionRequireApproval PolicyDecision = "require_approval"
)

// ApprovalSignal represents an explicit human or control surface authorization
// signal (e.g. from Krewire Dash) approving a privileged write operation.
type ApprovalSignal struct {
	ApproverID string    `json:"approver_id"`
	ApprovedAt time.Time `json:"approved_at"`
	Token      string    `json:"token"`
	Scope      string    `json:"scope"`
	ValidUntil time.Time `json:"valid_until"`
}

// IsValid checks whether the approval signal is active and unexpired.
func (s *ApprovalSignal) IsValid() bool {
	if s == nil || s.ApproverID == "" || s.Token == "" {
		return false
	}
	if !s.ValidUntil.IsZero() && time.Now().UTC().After(s.ValidUntil) {
		return false
	}
	return true
}

// TaskRecord represents an immutable audit entry for an executed agent task.
type TaskRecord struct {
	TaskID          string         `json:"task_id"`
	TenantID        string         `json:"tenant_id"`
	AgentID         string         `json:"agent_id"`
	Profile         ProfileType    `json:"profile"`
	Command         []string       `json:"command"`
	TargetDirectory string         `json:"target_directory"`
	PolicyDecision  PolicyDecision `json:"policy_decision"`
	ApproverID      string         `json:"approver_id,omitempty"`
	ExitCode        int            `json:"exit_code"`
	Duration        time.Duration  `json:"duration"`
	Timestamp       time.Time      `json:"timestamp"`
	Status          string         `json:"status"` // completed, failed, timed_out, rejected
	Error           string         `json:"error,omitempty"`
}

// AuditLogger records append-only execution records.
type AuditLogger struct {
	mu      sync.RWMutex
	records []TaskRecord
}

// NewAuditLogger initializes a new thread-safe audit logger.
func NewAuditLogger() *AuditLogger {
	return &AuditLogger{
		records: make([]TaskRecord, 0),
	}
}

// Record appends an audit record after scrubbing secrets.
func (l *AuditLogger) Record(rec TaskRecord) {
	l.mu.Lock()
	defer l.mu.Unlock()

	// Scrub sensitive arguments before recording
	scrubbedCmd := make([]string, len(rec.Command))
	for i, arg := range rec.Command {
		scrubbedCmd[i] = ScrubSensitiveValue(arg)
	}
	rec.Command = scrubbedCmd

	l.records = append(l.records, rec)
}

// Records returns a slice copy of all audit records.
func (l *AuditLogger) Records() []TaskRecord {
	l.mu.RLock()
	defer l.mu.RUnlock()
	out := make([]TaskRecord, len(l.records))
	copy(out, l.records)
	return out
}

// SensitivePatterns contains keywords indicating sensitive credentials.
var SensitivePatterns = []string{
	"SECRET", "TOKEN", "KEY", "PASS", "PASSWORD", "CREDENTIAL", "AUTH",
}

// ScrubSensitiveValue redacts sensitive information.
func ScrubSensitiveValue(v string) string {
	upper := strings.ToUpper(v)
	for _, pattern := range SensitivePatterns {
		if strings.Contains(upper, pattern) && strings.Contains(v, "=") {
			parts := strings.SplitN(v, "=", 2)
			return parts[0] + "=[REDACTED]"
		}
	}
	return v
}
