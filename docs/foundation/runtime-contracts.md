---
title: "Phase 1 Contracts: Structured Concurrency, Fault Boundaries, Hermetic Builds"
description: "Normative requirements for runtime/supervisor, runtime/pool, runtime/governor, workgraph/cas, workgraph/hermetic and lifecycle/handoff (issue #171)."
date: "2026-12-11"
---

# Phase 1 Contracts (#171)

The key words MUST, MUST NOT, SHOULD and MAY are normative. Each rule has an
ID that tests reference. Baselines come from the
[feasibility report](./runtime-feasibility-report.md).

## 1. Task supervision trees (`runtime/supervisor`)

| ID | Rule |
| :--- | :--- |
| SUP-1 | Every supervised task runs under a `Group`. A `Group` owns a context derived from its parent; tasks receive that context. |
| SUP-2 | Cancelling a parent context MUST cancel every descendant group and task. A child group MUST NOT outlive its parent: `Wait` on a parent returns only after all descendants have returned. |
| SUP-3 | The first task failure (error or trapped panic) cancels the group's context (fail-fast). Siblings observe `ctx.Done()`; `Wait` returns the first failure joined with later ones. |
| SUP-4 | `Go` after the group's context is done MUST NOT start the task; it returns the cancellation cause. |
| SUP-5 | A task that ignores cancellation is a contract violation; `Wait` blocks on it by design (no goroutine is abandoned). Leak tests enforce `runtime.NumGoroutine()` returning to baseline. |
| SUP-6 | `lifecycle.Supervisor` (module start/stop) is unchanged; `runtime/supervisor` supervises goroutine task trees inside a module. |

## 2. Bounded worker pools (`runtime/pool`)

A pool has a fixed number of workers (`Workers ≥ 1`) and a bounded FIFO queue
(`Queue ≥ 0`). Workers are started once and live until `Close`; no goroutine is
created per task.

| ID | Policy | Behaviour when all workers are busy and the queue is full |
| :--- | :--- | :--- |
| POOL-B | `Block` (default) | `Submit` waits for queue space until its context is done, then returns `ctx.Err()`. |
| POOL-R | `Reject` | `Submit` returns `ErrFull` immediately; the task is not queued. |
| POOL-S | `Shed` | The **oldest queued** task is dropped and its `Task` result is `ErrShed`; the new task is queued. Newest work wins (useful for latest-state refreshes). |

| ID | Rule |
| :--- | :--- |
| POOL-1 | Every task runs inside the panic boundary (§3); a panicking task MUST NOT kill its worker or the process. |
| POOL-2 | `Submit` after `Close` returns `ErrClosed`. `Close` stops admission, runs already-queued tasks, and waits for all workers to exit. |
| POOL-3 | Task context is the `Submit` context; a task whose context is done before it starts is skipped with `ctx.Err()`. |
| POOL-4 | The pool exposes counters (submitted, completed, panicked, rejected, shed, queue depth, busy workers) for starvation diagnosis (#176). |
| POOL-5 | Sizing: CPU-bound pools SHOULD use `GOMAXPROCS`; I/O-bound pools MUST be sized by Little's law (workers ≥ arrival rate × latency). The feasibility run shows 256 workers serve 100k × 5 ms requests in 2.8 s versus 0.23 s for 4096. |

`resilience.Bulkhead` remains the primitive for bounding calls to a dependency
without owning goroutines; a pool owns its workers and queue.

## 3. Panic recovery boundaries

| ID | Rule |
| :--- | :--- |
| PANIC-1 | `supervisor.Protect(fn)` runs `fn` and converts a panic into a `*PanicError` carrying the value and the stack (`runtime/debug.Stack`). |
| PANIC-2 | A trapped panic is a task failure: it cancels the owning group (SUP-3) or completes the pool task with the error (POOL-1). |
| PANIC-3 | `runtime.Goexit` inside a task is reported as `ErrGoexit`, not swallowed silently. |
| PANIC-4 | Boundaries MUST NOT recover panics in goroutines the task itself starts; those goroutines MUST be started through the same `Group`. |

## 4. Memory governor (`runtime/governor`)

| ID | Rule |
| :--- | :--- |
| GOV-1 | The governor samples `runtime/metrics` (no stop-the-world `ReadMemStats`) at a fixed interval. |
| GOV-2 | When live heap exceeds `SoftLimit`, it calls `debug.FreeOSMemory()` at most once per `Cooldown` and reports a pressure event. |
| GOV-3 | When `HardLimit` is set, the governor installs it via `debug.SetMemoryLimit` and restores the previous limit on stop. |
| GOV-4 | `UnderPressure()` is readable by admission control (pools with `Reject`/`Shed`). |

## 5. CAS input fingerprinting (`workgraph/cas`)

A build action key is SHA-256 over a canonical, versioned encoding of:

1. **Source tree:** a Merkle root over the input directory. Leaf =
   `SHA-256("blob\x00" || mode || "\x00" || content)` where mode is `x` for
   executable files, `f` otherwise. Directory node =
   `SHA-256("tree\x00" || Σ(kind "\x00" name "\x00" childhash "\n"))` with
   entries sorted by name. Excluded: `.git`, `.krew`, `.krewire`,
   `node_modules`, and symlinks (rejected as non-hermetic).
2. **Dependencies:** digests of `go.mod`, `go.sum` and `go.work` (and its sum)
   in the input tree are part of the tree; the resolved module graph is fixed
   by them.
3. **Compiler flags and environment:** the full argv and the hermetic
   environment (§6) as sorted `KEY=VALUE` pairs.
4. **Toolchain:** `go env GOVERSION`.
5. **Schema:** a key-schema string, bumped on any change to this list.

Content is hashed as bytes, not as a normalized AST: comments, build tags,
`//go:embed` patterns and line numbers (embedded in panics and DWARF) all
change the binary, so an AST hash would allow stale restores.

## 6. Hermetic, bit-for-bit reproducible builds (`workgraph/hermetic`)

| ID | Invariant |
| :--- | :--- |
| HERM-1 | `CGO_ENABLED=0`, explicit `GOOS`/`GOARCH`, `GOTOOLCHAIN=local`, `GOFLAGS` cleared, `GOWORK=off` unless the workspace is an input. |
| HERM-2 | Flags: `-trimpath -buildvcs=false -ldflags=-buildid=`. No timestamps, hostnames, or absolute paths reach the binary. |
| HERM-3 | The environment is an allowlist (`PATH`, `HOME`, `GOCACHE`, `GOMODCACHE`, `GOPROXY`, `GONOSUMDB`, `GOPRIVATE`, `TMPDIR`); everything else is dropped. |
| HERM-4 | Compiling the same input tree with the same key MUST produce byte-identical output regardless of checkout path or build cache state. |
| HERM-5 | Only successful outputs are stored; a failed build is never restored (inherits `workgraph` cache rule). |

## 7. Socket handoff (`lifecycle/handoff`)

| ID | Rule |
| :--- | :--- |
| HAND-1 | Listening sockets are passed by inheritance (`ExtraFiles`, fds 3..n, names in `KREWIRE_HANDOFF_FDS`) or by `SCM_RIGHTS` over a Unix socket. |
| HAND-2 | The successor signals readiness over a Unix socket (fd from `KREWIRE_HANDOFF_READY`) only after it is accepting. The predecessor stops accepting only after readiness. |
| HAND-3 | Readiness timeout or successor exit aborts the handoff; the predecessor keeps serving (no outage on a bad build). |
| HAND-4 | Established keep-alive connections are drained by the predecessor (`http.Server.Shutdown`), not migrated (feasibility §3). |
| HAND-5 | On non-Unix platforms, handoff returns `ErrUnsupported`; callers fall back to stop-then-start. |

## 8. Pillar 2 (Sustainable / S2) resource envelopes

| Resource | Envelope | Enforced by |
| :--- | :--- | :--- |
| Steady-state RSS | 10–30 MB | governor soft/hard limits; measured 12.9–26.7 MiB baseline |
| Goroutines | ≤ Σ pool workers + O(1) per group | POOL design; leak tests |
| CAS disk | default quota 2 GiB, LRU pruning | `cas.Store.Prune` (#176 runbook) |
| Reload latency | < 200 ms target | measured in #174 |
| Dependencies | Go standard library only | all Phase 1 packages import minimal dependency |
