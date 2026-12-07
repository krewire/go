# `agentruntime` — Policy-Governed AI Agent Execution Sandbox

**Import path:** `github.com/krewire/services/cloud/agentruntime`  
**Source directory:** `cloud/agentruntime/`

## Purpose & PaaS Role

`agentruntime` provides a policy-governed execution sandbox for autonomous AI engineering agents operating against tenant workspaces. Rather than giving an agent unrestricted shell access, `agentruntime` forces every command invocation through a deterministic admission pipeline:

1. Resolve an explicit `ExecutionProfile` (read-only inspection, offline build/test, or human-approved write).
2. Verify tenant isolation and workspace path confinement using `sec.SafePath`.
3. Enforce a per-profile binary allowlist.
4. Require a valid `ApprovalSignal` before executing mutating `approved_write` commands.
5. Run the command with a scrubbed environment and bounded timeout, recording an immutable, secret-redacted `TaskRecord` in `AuditLogger`.

For the higher-level architecture and Dash approval flow, see [AI Agent Isolated Runtime & Sandboxing](../agent-runtime-sandbox.md).

## Architectural Position

- **Layer:** Layer 4 (PaaS subsystem).
- **Dependencies (`go.mod`):** Pure Go standard library plus `github.com/krewire/krewire/sec` (Layer 2) for `SafePath` traversal guards and `sec.ApprovalSignal`.
- **Layering rules (`conformance/layering_test.go`):** `agentruntime` is a leaf subsystem and must **never** import `github.com/krewire/services/cloud/api`, `cmd`, or `internal`.
- **Lateral decoupling:** `ApprovalSignal` is type-aliased to `sec.ApprovalSignal` (`type ApprovalSignal = sec.ApprovalSignal`) so `agentruntime` validates approvals from Krewire Dash without importing `github.com/krewire/dash`.

## Core Concepts & APIs

### Execution Profiles (`profile.go`)

`ProfileType` defines three sandbox tiers, each with a canonical constructor:

- `ProfileReadOnlyInspection` (`"read_only_inspection"`) — `DefaultReadOnlyProfile()`:
  - `MaxMemoryMB: 512`, `MaxTimeout: 30s`, `AllowNetwork: false`, `AllowWrite: false`, `RequiresApproval: false`
  - `AllowedBinaries`: `git`, `cat`, `ls`, `grep`, `find`, `stat`, `kiw`
- `ProfileBuildTest` (`"build_test"`) — `DefaultBuildTestProfile()`:
  - `MaxMemoryMB: 2048`, `MaxTimeout: 180s`, `AllowNetwork: false` (offline builds), `AllowWrite: true`, `RequiresApproval: false`
  - `AllowedBinaries`: `go`, `kiw`, `gofmt`, `git`
- `ProfileApprovedWrite` (`"approved_write"`) — `DefaultApprovedWriteProfile()`:
  - `MaxMemoryMB: 2048`, `MaxTimeout: 300s`, `AllowNetwork: true`, `AllowWrite: true`, `RequiresApproval: true`
  - `AllowedBinaries`: `go`, `kiw`, `git`

### Policy Enforcement & Execution (`runner.go`)

- `Runner` (`NewRunner(logger *AuditLogger) *Runner`): Holds the profile registry and an `*AuditLogger`. Calling `NewRunner(nil)` initializes a default `NewAuditLogger()`.
- `(*Runner).Execute(ctx context.Context, req TaskRequest) (*TaskResult, error)`:
  - Rejects empty `req.Command` vectors.
  - Falls back to `DefaultReadOnlyProfile()` if `req.Profile` is unknown.
  - **Tenant isolation:** Checks that `filepath.Clean(req.WorkspaceRoot)` contains `req.TenantID`; otherwise returns `ErrCrossTenantAccessForbidden`.
  - **Workspace confinement:** Validates `req.TargetDirectory` against `WorkspaceRoot` via `filepath.Rel` and `sec.SafePath`; escapes return `ErrWorkspaceEscape`.
  - **Binary allowlist:** Checks `filepath.Base(req.Command[0])` against `profile.AllowedBinaries`; disallowed binaries return `ErrCommandDisallowed`.
  - **Approval gate:** When `profile.RequiresApproval` is true, `req.ApprovalSignal` must be non-nil and `IsValid()` must return true; otherwise returns `ErrApprovalRequired` with `DecisionRequireApproval`.
  - **Scrubbed environment:** Passes only `AGENT_TASK_ID`, `AGENT_ID`, `TENANT_ID`, `PATH=/usr/local/go/bin:/usr/local/bin:/usr/bin:/bin`, and caller `req.Env` entries whose keys do not match `SensitivePatterns`.
  - **Timeout handling:** Returns `ErrResourceLimitExceeded` with exit code `124` if `profile.MaxTimeout` elapses.

### Audit Trail & Secret Scrubbing (`audit.go`)

- `PolicyDecision`: `DecisionAllow` (`"allow"`), `DecisionDeny` (`"deny"`), `DecisionRequireApproval` (`"require_approval"`).
- `AuditLogger` (`NewAuditLogger()`): Thread-safe append-only store of `TaskRecord` entries. `Record(rec TaskRecord)` runs `ScrubSensitiveValue` over every argument in `rec.Command`. `Records()` returns a defensive copy.
- `SensitivePatterns`: `SECRET`, `TOKEN`, `KEY`, `PASS`, `PASSWORD`, `CREDENTIAL`, `AUTH`.
- `ScrubSensitiveValue(v string) string`: Redacts `KEY=value` arguments whose key contains any `SensitivePatterns` substring to `KEY=[REDACTED]`.

### Sentinel Errors

- `ErrWorkspaceEscape`
- `ErrCrossTenantAccessForbidden`
- `ErrApprovalRequired`
- `ErrInvalidApprovalSignal`
- `ErrCommandDisallowed`
- `ErrResourceLimitExceeded`

## Realistic Usage Example

```go
package main

import (
	"context"
	"fmt"
	"log"

	"github.com/krewire/services/cloud/agentruntime"
)

func main() {
	logger := agentruntime.NewAuditLogger()
	runner := agentruntime.NewRunner(logger)

	res, err := runner.Execute(context.Background(), agentruntime.TaskRequest{
		TaskID:          "task_001",
		TenantID:        "ten_acme",
		AgentID:         "agent_reviewer",
		Profile:         agentruntime.ProfileReadOnlyInspection,
		WorkspaceRoot:   "/var/lib/krewire/workspaces/ten_acme/my-app",
		TargetDirectory: "/var/lib/krewire/workspaces/ten_acme/my-app",
		Command:         []string{"git", "status", "--short"},
	})
	if err != nil {
		log.Fatalf("agent execution failed: %v", err)
	}

	fmt.Printf("exit=%d duration=%s\n%s", res.ExitCode, res.Duration, res.Stdout)
	fmt.Printf("audit entries recorded: %d\n", len(runner.Logger().Records()))
}
```

## Verification

```bash
cd /home/krewire/workspace/krewire/cloud/agentruntime
gofmt -l .
go vet ./...
go test -v ./...
CGO_ENABLED=0 go build ./...
```
