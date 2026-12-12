# Phase 0 · Step 01 — Process-Escape Threat Model

Status: draft for maintainer review (krewire/krewire#160). Builds on the
drift baseline (`drift-baseline.md`, F8/F9). Snapshot: core
`9cdcaa9e`, krew `3e0d6048`. Every threat cites a code path or is marked
**hypothetical**.

## 1. Scope and model

**Protected assets.** A1 host credentials in the environment (cloud keys,
`GITHUB_TOKEN`, approval HMAC secret); A2 files outside the workspace root
(`~/.ssh`, `~/.gitconfig`, other checkouts); A3 workspace integrity (only
authorized mutations); A4 host availability (CPU, memory, process table);
A5 evidence integrity (reports and ledgers must not carry secrets or lie).

**Trust boundaries.** B1 engine/agent → host toolchain (tool calls proposed
by an LLM engine, `toolchain/contract`); B2 host → child process
(`exec.Cmd`); B3 child → grandchildren; B4 child output → terminal, logs,
evidence (`model.VerificationEvidence`, `contract.ExecutionRecord`);
B5 workspace path → host filesystem.

**Attacker capabilities.** X1 a malicious or confused engine proposes tool
calls (paths, argv) within the protocol; X2 an untrusted dependency or test
in the workspace runs code when a gate executes (`go test`, `go generate`);
X3 a local process races the host on the workspace filesystem (symlink
swap). Out of scope: a host already compromised, kernel exploits.

**Execution contexts.** C1 local developer (`krew` commands), C2 CI runners
(GitHub Actions, ephemeral VM), C3 agent workflow (`toolchain/workflow.Run`
driving an engine).

## 2. Inventory

### 2.1 Process launch sites (core)

| Site | Trust of argv | Env | Dir | Lifecycle |
|---|---|---|---|---|
| `toolchain/workflow/runner.go` `ExecRunner.RunGate` | declared gate (project context) | `os.Environ()` + gate env | root | `CommandContext`, no group kill, `CombinedOutput` |
| `toolchain/workflow/workflow.go` `runCommand` | **engine-proposed**, policy-authorized | inherited (nil `Env`) | root | `CommandContext`, no group kill, `CombinedOutput` |
| `toolchain/adapter/client.go` `Spawn` | `KREW_ENGINE` operator config | caller-supplied | inherited cwd | `CommandContext`; no production caller at snapshot |
| `workgraph/run.go` `OSExecutor.Exec` | workspace manifest tasks | inherited | `req.Dir` | `CommandContext`, unbounded buffer |
| `workgraph/affected.go`, `workgraph/hash.go` | fixed (`git`, `go env`) | inherited | dir | `CommandContext` |
| `cloud/apphost/driver.go` + `proc_unix.go` | app manifest | `spec.Env` from `BaseEnv` = `os.Environ()` (`orchestrator.go:77`) | `run.Dir` | process group (`Setpgid`), SIGTERM→SIGKILL, `WaitDelay` |
| `cloud/apphost/probe.go` | app manifest probe | `env` | `p.Exec.Dir` | `CommandContext` |
| `cloud/apphost/container.go` | fixed container CLI | inherited | — | `Command`, stop by name |
| `runtime/build/build.go` | fixed `go build` (wasm) | `os.Environ()` + GOOS/GOARCH | — | no timeout |
| `internal/conformance/harness.go`, `env.go` | fixture binaries | `os.Environ()` | fixture dir | `Process.Kill` (orphaned code, F6) |

### 2.2 Process launch sites (krew)

69 `exec.Command*` call sites (`grep -rn 'exec\.Command' --include=*.go`,
non-test). Classes:
- **Fixed developer tools** (`go`, `gofmt`, `git`) with fixed or user-typed
  argv: `core/commands/{build_binary,dev,deploy,fmt,test,vet,update,release,ws,ws_multirepo,seed,migrate_go,doctor_checks,ui}.go`,
  `core/scaffold/*.go`, `core/release/qualify.go`, `core/multirepo/topology.go`.
- **Gate execution with ambient env**: `core/mcp/mcp.go:533`,
  `core/commands/verify.go:148` (`append(os.Environ(), "CGO_ENABLED=0")`).
  Gate definitions are fixed in code, not engine-supplied.
- **Shell interpolation**: `core/commands/orchestrator.go:30-32`
  (`sh -c` / `cmd /C` for project build dependencies),
  `core/commands/run.go:281-283` (`sh -c` with `quoteShellArg`).
- **Long-lived child**: `core/commands/process.go` `restartApp`/`stopChild`
  — full `os.Environ()`, SIGINT to the direct child only, no group, no
  deadline on `Wait`.
- **Plugins**: `core/cli/plugin_dispatch.go:79`, `core/commands/plugin_lifecycle.go:204`.

### 2.3 Agent-controlled workspace mutation

| Site | Validation | Mutation |
|---|---|---|
| `toolchain/workflow/runner.go` `applyFile` (called from `stages.go:107`) | `sec.SafePath` in `toolchain/policy/policy.go` `Authorize` | `os.ReadFile/MkdirAll/WriteFile/Remove` on `filepath.Join(root, path)` |
| `sec/safepath.go` `SafeWorkspace` | `os.Root` (descriptor-relative) | not used by any production caller at snapshot |

No krew site applies engine-proposed file mutations at snapshot (`core/mcp`
writes only its own ledger directory).

## 3. Threats

Control status: **E** enforced, **P** partial, **Pl** planned, **A** absent.

| ID | Threat | Code path | Current control (status) | Gap | Sev | Requirement |
|---|---|---|---|---|---|---|
| TM1 | Engine-proposed command reads ambient credentials (A1) | `workflow.go` `runCommand` (nil `Env`) | policy allowlist of argv (P); `sec.SanitizeChildEnv` exists but unused (A at site) | child inherits all host env incl. approval secret if exported | H | REQ-P1, REQ-P2 |
| TM2 | Gate subprocess (X2) reads ambient credentials | `runner.go:52`, krew `mcp.go:533`, `verify.go:148` | none (A) | `os.Environ()` passed through | H | REQ-P1 |
| TM3 | Lexical/absolute path traversal on write/delete (A2) | `applyFile` | `sec.SafePath` check (E for lexical) | I/O uses a different resolution than the check | M | REQ-F1 |
| TM4 | Symlink swap between check and write (X3) | `policy.go` check → `runner.go` `os.WriteFile` | none (A) | TOCTOU; `os.WriteFile` follows symlinks | H | REQ-F1, REQ-F2 |
| TM5 | Partial write corrupts target on failure (A3) | `applyFile` `os.WriteFile` | none (A) | non-atomic | M | REQ-F3 |
| TM6 | Host path disclosure in records (A5) | `stages.go:109` `rec.Output = err.Error()` | none (A) | `*PathError` carries absolute host path | L | REQ-F4 |
| TM7 | Grandchild survives timeout/cancel (A4) | `runner.go`, `workflow.go`, `workgraph/run.go`, krew `process.go` | `CommandContext` kills direct child only (P); `cloud/apphost` uses process groups (E for that site) | descendants and pipe holders outlive the gate | H | REQ-P3 |
| TM8 | Unbounded output exhausts memory (A4) | `CombinedOutput` in `runner.go`, `workflow.go`; `bytes.Buffer` in `workgraph/run.go` | truncation after capture (P) | whole output buffered before `Redact` truncates | M | REQ-P4 |
| TM9 | Unbounded duration (A4) | `runtime/build/build.go`, krew `process.go` `Wait` | `ExecRunner.Timeout` default 10 min (E there) | other sites lack deadlines | M | REQ-P5 |
| TM10 | Secret reaches a sink before redaction (A5) | `runner.go` `CombinedOutput` → `policy.Redact` | post-hoc `Redact` (P); `sec.MaskingWriter` exists, unused | raw output resident in memory; streamed sinks (krew `Stdout = os.Stdout`) unmasked | H | REQ-S1, REQ-S2 |
| TM11 | Secret persisted in evidence/command string (A5) | `runner.go` `ev.Command = join(g.Env, g.Argv)` | none (A) | env assignments copied verbatim into evidence | M | REQ-S3 |
| TM12 | Shell injection via interpolated strings | krew `orchestrator.go:30`, `run.go:281` | quoting for extra args in `run.go` (P) | `sh -c` with project-supplied strings; trust is the project author (C1 only) | M | REQ-P6 (documented exception) |
| TM13 | Unintended network access by child | all launch sites | policy `AllowNetwork` gates the `fetch` tool only (P) | children have full host network; no portable stdlib control | M | REQ-N1 (documented limitation) |
| TM14 | Working directory outside workspace | `workgraph/run.go` `req.Dir`, `apphost` `run.Dir` | none (A) | dir not validated against a root | M | REQ-P7 |
| TM15 | Engine binary replaced or hostile (**hypothetical**) | `adapter.Spawn` | operator-configured argv (P) | not exercised in production code at snapshot | L | out of Phase 0 |

## 4. Platform guarantees and limits

| Control | Linux | macOS | Windows |
|---|---|---|---|
| `os.Root` (`SafeWorkspace`) | descriptor-relative; symlinks followed only while they stay inside the root, absolute symlinks refused; bind mounts and `/proc` are **not** blocked; `Root.Chmod/Chown/Chtimes` race (per `go doc os.Root`) | same as Linux | handle-relative; reserved device names (`NUL`, `COM1`) refused. `GOOS=js`: TOCTOU-vulnerable, no guarantee |
| Process group kill (`Setpgid` + `kill(-pgid)`) | yes; a descendant that calls `setsid`/`setpgid` escapes the group | same | no POSIX groups; Go stdlib offers only direct-child `Kill`; Job Objects need `syscall`/`x/sys` and are not used |
| Env allowlist | complete for `execve` | complete | complete (`CreateProcess` env block) |
| Network isolation | not available in stdlib without namespaces/privileges | not available | not available |

A process group and a working directory are **not** an OS sandbox: a child
can read any file the user can read, open sockets, and leave its group.
Phase 0 controls reduce ambient privilege and bound lifetime; they do not
provide isolation. Stronger isolation (namespaces, containers) is out of
scope and must not be claimed.

## 5. Requirements (input to #163, #164, #165)

- **REQ-F1** Agent-proposed reads/writes/deletes go through `sec.SafeWorkspace`
  (`os.Root`); no `os.*` path I/O on untrusted targets. (#163)
- **REQ-F2** Symlinks inside the root that point outside are refused for read,
  write and delete; a symlink swap during the operation cannot redirect it. (#163)
- **REQ-F3** Writes are atomic: exclusive temp create + root-relative rename;
  failure leaves the previous content and no temp file. (#163)
- **REQ-F4** Errors returned to records are typed (`errors.Is`) and contain only
  workspace-relative paths. (#163)
- **REQ-P1** Constrained execution builds the child env from an explicit
  allowlist plus declared values (`sec.SanitizeChildEnv`); nothing else is
  inherited by default. (#164)
- **REQ-P2** The approval secret and resolved secrets never enter a child env
  unless explicitly declared for that command. (#164/#165)
- **REQ-P3** On Unix the child runs in its own process group; timeout and
  cancellation signal the group (TERM, then KILL after a grace period) and
  the supervisor reaps the child. On Windows only the direct child is
  guaranteed; this is documented. (#164)
- **REQ-P4** Captured output is bounded while streaming (not after). (#164)
- **REQ-P5** Every constrained execution has a deadline; results carry a
  structured termination reason (exited, timeout, cancelled, start-error). (#164)
- **REQ-P6** Shell interpolation is not used for constrained execution;
  existing `sh -c` sites in krew are deliberate exceptions owned by the krew
  maintainers (project-author-trusted, C1 only). (#164)
- **REQ-P7** The working directory is validated against the workspace root
  before launch. (#164)
- **REQ-S1** Output passes through a streaming masker before any sink
  (buffer, terminal, evidence). (#165)
- **REQ-S2** The masker handles secrets split across writes, overlapping
  secrets (longest first), and flushes deterministically on close. (#165)
- **REQ-S3** Evidence `Command` fields record env keys, never values. (#165)
- **REQ-N1** Network restriction is a documented limitation; policy
  `AllowNetwork=false` does not imply the child lacks network. (#164 docs)

## 6. Threat-to-test matrix (high severity)

| Threat | Adversarial case | Expected | Test (added by) |
|---|---|---|---|
| TM1/TM2 | parent sets `KREW_SENTINEL_SECRET=…`; child prints its env | sentinel absent from output and child env | `toolchain/workflow` sandbox tests (#164) |
| TM4 | link `ws/out → /outside`; request write `out/x` | `ErrPathTraversal`, outside sentinel unchanged | `sec` SafeWorkspace adversarial tests (#163) |
| TM4 | swap directory for symlink in a loop while writing | no write lands outside root | `sec` race test (#163) |
| TM7 | child spawns a sleeping grandchild that writes a pid file; gate times out | grandchild no longer alive after return (Unix) | `toolchain/workflow` supervisor test (#164) |
| TM10 | child prints a declared secret split across two writes with a sleep between | no sink observes the raw value | `sec` masker + runner tests (#165) |
| TM3 | `../x`, `/etc/x`, `C:\x`, `\\host\share\x` | rejected or confined | `sec` tests (#163) |
