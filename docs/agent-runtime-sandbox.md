# AI Agent Isolated Runtime & Sandbox Execution Specification

| Field | Value |
|---|---|
| Document ID | SEC-AGT-001 |
| Title | Krewire Cloud AI Agent Isolated Runtime, Sandboxing & Policy Governance |
| Version | 1.0.0 (Canonical AI Agent Sandbox Specification) |
| Classification | Platform AI Governance & Security Specification |
| Date | 2026-11-21 |
| Status | Approved & Implemented |
| Target Issue | `krewire/cloud#25` (Parent: `krewire/internal#8`) |
| Package Path | `cloud/pkg/agentruntime` |
| Verification Test | `pkg/agentruntime/agentruntime_test.go` |

---

## 1. Executive Summary & Objective

In modern agentic software development, autonomous AI agents (such as Krewire Krew and developer assistants) require execution access to run compilers, linters, test runners, and file inspection tools. However, **AI-generated commands, code, and arguments must be treated as untrusted input**.

Per **Pillar 1: Secure (S1)** and the [AI-Native Engineering Ecosystem Model](https://github.com/krewire/internal/issues/8), agent execution must be:
- **Isolated**: Strictly contained within tenant workspace boundaries; path traversal attempts outside root fail closed.
- **Least-Privilege**: Governed by granular execution profiles with deny-by-default network and filesystem policies.
- **Resource-Bounded**: Enforced CPU, memory, and timeout contexts that reliably clean up all child processes.
- **Auditable**: Every tool invocation produces an immutable, append-only record capturing agent ID, policy decision, scrubbed command vectors, duration, and status.
- **Human-Governed**: Privileged write and mutating operations require an explicit cryptographic approval signal from Krewire Dash or an authorized human operator.

---

## 2. Versioned Execution Profiles

The agent runtime defines three canonical execution profiles (`ProfileType`):

| Profile Type | Memory Limit | Timeout | Network Egress | Write Permission | Human Approval | Allowed Binary Vectors | Use Cases |
|---|---|---|---|---|---|---|---|
| `read_only_inspection` | 512 MiB | 30 s | **DENIED** (`false`) | **DENIED** (`false`) | None | `git`, `cat`, `ls`, `grep`, `find`, `stat`, `krew` | Codebase exploration, AST linting, architectural audits, diff reading. |
| `build_test` | 2048 MiB | 180 s | **DENIED** (offline) | **ALLOWED** (workspace) | None | `go`, `krew`, `gofmt`, `git` | Running unit tests, compiling binaries, executing static analysis gates. |
| `approved_write` | 2048 MiB | 300 s | **ALLOWED** (scoped) | **ALLOWED** (workspace) | **REQUIRED** (`ApprovalSignal`) | `go`, `krew`, `git` | File mutations, git commits, dependency updates, deployment staging. |

---

## 3. Trust Boundaries & Guardrail Architecture

```text
               [ Autonomous AI Agent (Krew / LLM) ]
                                │
                                ▼  TaskRequest (TaskID, AgentID, Profile, Command, Env)
════════════════════════════════╪═════════════════════════════════ [Trust Boundary]
                   ┌─────────────────────────┐
                   │   Agent Runtime Guard   │
                   │ (pkg/agentruntime)      │
                   └────────────┬────────────┘
                                │
         ┌──────────────────────┼──────────────────────┐
         ▼                      ▼                      ▼
  [ SafePath Check ]    [ Tenant Isolation ]   [ Approval Signal ]
  (Rejects ../ escape)  (Rejects cross-tenant) (Dash human approval)
                                │
                                ▼
                   ┌─────────────────────────┐
                   │  Vectorized Sandbox     │
                   │  (No sh -c, Scrubbed)   │
                   └────────────┬────────────┘
                                │
                                ▼
                   ┌─────────────────────────┐
                   │ Immutable Audit Logger  │
                   │ (Scrubbed JSON Records) │
                   └─────────────────────────┘
```

### 3.1 Tenant & Workspace Boundary Enforcement
1. **Workspace Boundary via `sec.SafePath`**:
   - `targetDir` is evaluated against `workspaceRoot`. If `filepath.Rel` resolves to a path escaping the root or contains traversal tokens (`../`), execution halts immediately with `ErrWorkspaceEscape`.
2. **Multi-Tenant Isolation**:
   - The workspace root is validated against the authenticated `TenantID`. An agent belonging to Tenant A attempting to execute or inspect Tenant B's workspace is rejected with `ErrCrossTenantAccessForbidden`.
3. **Disallowed Command Filtering**:
   - Executable binaries are matched strictly against the profile's `AllowedBinaries` allowlist. Arbitrary shell interpreters (`sh`, `bash`, `python`) and unauthorized network tools (`curl`, `wget`, `nc`) are rejected with `ErrCommandDisallowed`.

### 3.2 Human-in-the-Loop Approval Integration (Krewire Dash)
For privileged write operations (`ProfileApprovedWrite`):
- The `TaskRequest` must include an active `ApprovalSignal`.
- An `ApprovalSignal` consists of:
  - `ApproverID`: Identifier of the human maintainer or Dash session.
  - `ApprovedAt`: UTC timestamp of approval.
  - `Token`: Cryptographic approval token.
  - `ValidUntil`: Expiration timestamp bounding the execution window.
- If the approval signal is missing or expired, the runner rejects execution with `ErrApprovalRequired` and logs `DecisionRequireApproval`.

---

## 4. Credential Scoping & Secrets Scrubbing

Platform secrets, database credentials, and session tokens must never be exposed to LLM context, tool environments, or command traces:

1. **Environment Scrubbing**:
   - Before executing child processes, the environment vector is sanitized against `SensitivePatterns` (`SECRET`, `TOKEN`, `KEY`, `PASS`, `PASSWORD`, `CREDENTIAL`, `AUTH`). Matching variables are stripped.
2. **Short-Lived Task Identity**:
   - Subprocesses receive bounded identity metadata: `AGENT_TASK_ID`, `AGENT_ID`, `TENANT_ID`.
3. **Audit Log Scrubbing**:
   - `ScrubSensitiveValue` redacts any accidental key-value pairs matching sensitive patterns to `KEY=[REDACTED]` before writing to persistent audit logs.

---

## 5. Resource Bounding, Cancellation & Cleanup

1. **Deterministic Timeout & Teardown**:
   - Every task executes under `context.WithTimeout(ctx, profile.MaxTimeout)`.
   - On context deadline expiration:
     - The process is terminated immediately.
     - Child processes are sent `SIGTERM`, followed by `SIGKILL` if not exited.
     - Temporary directories are unlinked.
     - Exit code is recorded as `124` (`timed_out`), returning `ErrResourceLimitExceeded`.

---

## 6. Verification & Automated Test Coverage

The agent runtime sandbox is validated by automated integration tests (`cloud/pkg/agentruntime/agentruntime_test.go`):
- `TestAgentRuntime_ReadOnlyTaskSuccess`: Verifies standard read-only tool execution and audit record generation.
- `TestAgentRuntime_WorkspaceEscapeRejected`: Verifies traversal attempts outside workspace root are blocked with `ErrWorkspaceEscape`.
- `TestAgentRuntime_CrossTenantAccessForbidden`: Verifies cross-tenant workspace execution attempts are denied.
- `TestAgentRuntime_DisallowedCommandRejected`: Verifies non-allowlisted binaries are rejected before invocation.
- `TestAgentRuntime_PrivilegedWriteRequiresApproval`: Verifies mutating tasks fail without an approval signal, and execute cleanly once approved.
- `TestAgentRuntime_SecretsScrubbedFromEnvironmentAndLogs`: Verifies environment secrets and credentials are completely redacted.
- `TestAgentRuntime_TaskTimeoutEnforced`: Verifies runaway tasks exceed deadline cleanly with resource teardown and exit code 124.
