# Phase 0 · Step 05 — Least-Privilege Process Execution

Status: implemented for the toolchain gate and engine-command paths
(krewire/krewire#164). Requirements REQ-P1…P7 from the
[threat model](process-threat-model.md); launch-site inventory in its §2.

## Contract (`toolchain/sandbox`)

`sandbox.Run(ctx, Spec) Result`:

| Concern | Behaviour |
|---|---|
| argv | `exec.Command(argv[0], argv[1:]...)`; never a shell. A shell string is treated as a program name and fails to start |
| environment | built by `sec.SanitizeChildEnv` from an allowlist (`sec.DefaultAllowlistEnvKeys` + `sandbox.ToolchainEnvKeys` by default) plus explicit `Spec.Env`; allowlisted keys or values that look like credentials are dropped, explicit credential-like overrides are rejected |
| working directory | `Spec.Dir` resolved inside `Spec.Root` with `sec.SafePath(…, WithRejectAbsolute())` and must be an existing directory |
| deadline | `Spec.Timeout` (default 10 min) and the caller's context; on expiry the process group gets SIGTERM, then SIGKILL after `KillGrace` (default 2 s) |
| descendants | Unix: child is a process-group leader; the group is killed when the run ends, including after a clean exit that left background processes |
| output | combined stdout/stderr captured up to `MaxOutput` bytes while streaming (default 64 KiB); `Bytes` counts everything, `Truncated` flags the cut |
| result | `Reason`: `exited`, `signaled`, `timeout`, `cancelled`, `start_error`; `ExitCode` is meaningful only for `exited` |

## Migrated launch sites

| Site | Before | After |
|---|---|---|
| `toolchain/workflow/runner.go` `ExecRunner.RunGate` | `os.Environ()` + gate env, `CombinedOutput` | `sandbox.Run`; gate env parsed as explicit `KEY=VALUE`; timeout reported as `[terminated: timeout]` |
| `toolchain/workflow/workflow.go` `runCommand` (engine-proposed) | full inherited env, `CombinedOutput` | `sandbox.Run` with default allowlist |

## Deliberate exceptions (not migrated)

| Site | Rationale | Owner |
|---|---|---|
| `cloud/apphost/driver.go`, `proc_*.go` | long-running app supervision with its own process-group lifecycle; env comes from the topology (`BaseEnv`); migration needs an env-declaration decision (#162) | core maintainers (cloud module) |
| `workgraph/run.go` `OSExecutor` | executes workspace-manifest tasks authored by the project owner; replaceable via the `Executor` interface | core maintainers (workgraph) |
| `workgraph/affected.go`, `hash.go`, `runtime/build/build.go` | fixed argv (`git`, `go`) run by the host, not by an engine | core maintainers |
| `toolchain/adapter/client.go` `Spawn` | long-lived engine over stdio; env is caller-supplied; no production caller at snapshot | core maintainers (toolchain) |
| krew `core/commands/orchestrator.go`, `run.go` (`sh -c`) | project-author build scripts, local developer context only | krew maintainers |
| krew `core/commands/process.go`, `core/mcp/mcp.go`, `verify.go` | inherit `os.Environ()`; should adopt `sandbox.Run` in krew | krew maintainers |
| `toolchain/mcpclient/transport.go` `newStdio` | long-lived MCP server over stdio pipes, which `sandbox.Run` cannot express; uses `sandbox.StartGroup`/`TerminateGroup`/`KillGroup` with an explicit environment (`PATH` + configured `env`) | core maintainers (toolchain) |

## Tests

`toolchain/sandbox`: inherited sentinel variables absent, explicit injection
present, credential-like override rejected, timeout, cancellation, exit
codes, 1 MiB output bounded to `MaxOutput`, invalid/escaping working
directories, shell strings not interpreted, ten rapid start/cancel cycles,
and grandchild termination on both timeout and clean leader exit (Unix). The
grandchild test fails when group signalling is replaced by direct-child
`Kill`. `toolchain/workflow`: a planted host sentinel is invisible to a gate
and to an engine command; a slow gate reports `timeout`.

## Platform guarantees

| | Linux | macOS | Windows |
|---|---|---|---|
| env allowlist | yes | yes | yes |
| confined working directory (validated before launch; the child then `chdir`s by path) | yes | yes | yes |
| deadline + termination of the direct child | yes | yes | yes |
| termination of descendants | process group; escapes if a descendant calls `setsid`/`setpgid` | same | **no** — stdlib has no Job Objects; only the direct child is killed |
| filesystem isolation | **no** — child reads anything the user can | no | no |
| network isolation | **no** | no | no |

A process group and a working directory are not an OS sandbox.
