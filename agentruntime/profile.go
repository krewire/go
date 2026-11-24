package agentruntime

import (
	"errors"
	"time"
)

var (
	ErrWorkspaceEscape            = errors.New("command target is outside the authorized workspace boundary")
	ErrCrossTenantAccessForbidden = errors.New("cross-tenant workspace access is forbidden")
	ErrApprovalRequired           = errors.New("privileged write operation requires an approved authorization signal")
	ErrInvalidApprovalSignal      = errors.New("authorization approval signal is invalid or expired")
	ErrCommandDisallowed          = errors.New("command is not permitted under the active execution profile")
	ErrResourceLimitExceeded      = errors.New("task execution exceeded resource limits")
)

// ProfileType identifies an agent runtime execution sandbox profile.
type ProfileType string

const (
	// ProfileReadOnlyInspection is strictly read-only with zero network egress.
	ProfileReadOnlyInspection ProfileType = "read_only_inspection"

	// ProfileBuildTest allows builds and tests within the workspace with resource caps.
	ProfileBuildTest ProfileType = "build_test"

	// ProfileApprovedWrite allows mutating operations requiring explicit human/Dash approval.
	ProfileApprovedWrite ProfileType = "approved_write"
)

// ExecutionProfile defines resource caps, permissions, and network access policies
// for an AI engineering agent task.
type ExecutionProfile struct {
	Type             ProfileType   `json:"type"`
	MaxMemoryMB      int64         `json:"max_memory_mb"`
	MaxTimeout       time.Duration `json:"max_timeout"`
	AllowNetwork     bool          `json:"allow_network"`
	AllowWrite       bool          `json:"allow_write"`
	RequiresApproval bool          `json:"requires_approval"`
	AllowedBinaries  []string      `json:"allowed_binaries"`
}

// DefaultReadOnlyProfile returns the standard read-only inspection profile.
func DefaultReadOnlyProfile() ExecutionProfile {
	return ExecutionProfile{
		Type:             ProfileReadOnlyInspection,
		MaxMemoryMB:      512,
		MaxTimeout:       30 * time.Second,
		AllowNetwork:     false,
		AllowWrite:       false,
		RequiresApproval: false,
		AllowedBinaries:  []string{"git", "cat", "ls", "grep", "find", "stat", "kiw"},
	}
}

// DefaultBuildTestProfile returns the build and test execution profile.
func DefaultBuildTestProfile() ExecutionProfile {
	return ExecutionProfile{
		Type:             ProfileBuildTest,
		MaxMemoryMB:      2048,
		MaxTimeout:       180 * time.Second,
		AllowNetwork:     false, // Default offline builds; no outbound network egress
		AllowWrite:       true,
		RequiresApproval: false,
		AllowedBinaries:  []string{"go", "kiw", "gofmt", "git"},
	}
}

// DefaultApprovedWriteProfile returns the privileged mutating operation profile.
func DefaultApprovedWriteProfile() ExecutionProfile {
	return ExecutionProfile{
		Type:             ProfileApprovedWrite,
		MaxMemoryMB:      2048,
		MaxTimeout:       300 * time.Second,
		AllowNetwork:     true,
		AllowWrite:       true,
		RequiresApproval: true,
		AllowedBinaries:  []string{"go", "kiw", "git"},
	}
}
