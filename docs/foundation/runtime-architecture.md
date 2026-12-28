---
title: "Phase 1 Architecture: Worker Pools, Merkle CAS, Zero-Downtime Socket Handoff"
description: "Interfaces, storage layout, protocols and 3S review for Phase 1 (issue #172)."
date: "2026-12-11"
---

# Phase 1 Architecture (#172)

Normative rules are in [contracts.md](./runtime-contracts.md); measured inputs in
[feasibility-report.md](./runtime-feasibility-report.md).

## 1. Placement and layering

| Package | Module | Role | Imports |
| :--- | :--- | :--- | :--- |
| `runtime/supervisor` | `runtime` | task trees, panic boundary | stdlib |
| `runtime/pool` | `runtime` | bounded worker pool | stdlib, `runtime/supervisor` |
| `runtime/governor` | `runtime` | heap monitoring, memory limit | stdlib |
| `workgraph/cas` | `workgraph` | Merkle hashing, CAS store, action cache | stdlib |
| `workgraph/hermetic` | `workgraph` | reproducible `go build` driver over CAS | stdlib, `workgraph/cas` |
| `lifecycle/handoff` | `lifecycle` | socket inheritance, SCM_RIGHTS, reload runner | stdlib |

The roadmap names `krew/core/build/cas` and `krew/core/server/handoff`. Core
modules may never import `krew` (no upward dependencies, [Dependency Policy](./dependency-policy.md)), so the engines live in core and
`krew build` / `krew dev` are thin CLI adapters over them (see
[krew integration](../tools/krew/runtime-integration.md)). The CAS sits next
to `workgraph`'s result cache and reuses its rules: content addressing with
SHA-256, atomic temp-file + rename writes, checksum-verified entries, and
"never restore a failure".

## 2. Supervisor and pool topology

```text
supervisor.New(ctx) ── Group ──┬── Go(task) ...
                               └── Sub(func(child *Group) error)
                                       └── child Group ── Go(task) ...
pool.New(Config{Workers, Queue, Policy})
   Submit(ctx, fn) ──► [bounded queue] ──► worker 1..N ──► supervisor.Protect(fn)
                                                └─► Task{Done(), Err()}
```

```go
// runtime/supervisor
func New(parent context.Context) *Group
func (g *Group) Go(fn func(ctx context.Context) error) error
func (g *Group) Sub(fn func(child *Group) error) error
func (g *Group) Context() context.Context
func (g *Group) Wait() error
func Protect(fn func() error) error           // *PanicError | ErrGoexit

// runtime/pool
type Policy int                              // Block | Reject | Shed
type Config struct { Workers, Queue int; Policy Policy }
func New(cfg Config) *Pool
func (p *Pool) Submit(ctx context.Context, fn func(context.Context) error) (*Task, error)
func (p *Pool) Stats() Stats
func (p *Pool) Close()
func (t *Task) Done() <-chan struct{}
func (t *Task) Err() error
```

Pool state machine: `open ──Close()──► draining (queued tasks run) ──► closed`.
Task state machine: `queued ──► running ──► done(err)`, or `queued ──► shed`,
or `queued ──► skipped(ctx.Err())`.

## 3. Memory governor model

```go
// runtime/governor
type Config struct {
    SoftLimit, HardLimit uint64        // bytes; HardLimit → debug.SetMemoryLimit
    Interval, Cooldown   time.Duration
    OnPressure           func(Sample)
}
func New(cfg Config) *Governor
func (g *Governor) Run(ctx context.Context)  // restores previous memory limit on exit
func (g *Governor) Check() (Sample, bool)    // bool: FreeOSMemory invoked
func (g *Governor) UnderPressure() bool
```

Sampling uses `runtime/metrics` (`/memory/classes/heap/objects:bytes`,
`/memory/classes/total:bytes`, `/sched/goroutines:goroutines`). Above
`SoftLimit` it calls `debug.FreeOSMemory()` (returns scavengable pages, which
is what RSS tracks), rate-limited by `Cooldown`. `HardLimit` makes the GC
work harder before the heap can exceed it. With the feasibility baseline at
12.9–26.7 MiB RSS for a plain HTTP server, the recommended configuration for
the 10–30 MB envelope is `SoftLimit=16 MiB`, `HardLimit=24 MiB`; #174 measures
RSS with the governor active under load.

## 4. Merkle input hasher and CAS layout

```text
.krew/cache/
├── cas/{h[0:2]}/{h[2:4]}/{h}             immutable blobs (mode 0444), h = SHA-256(content)
└── ac/{k[0:2]}/{k[2:4]}/{k}.json         action entries: key → output digests + checksum
```

```go
// workgraph/cas
const DefaultDir = ".krew/cache"
func HashTree(root string) (Digest, error)   // Merkle root, see contracts §5
type Store struct { Dir string }
func (s *Store) Put(r io.Reader) (Digest, int64, error)
func (s *Store) Restore(d Digest, dst string) error   // hard link, copy fallback
func (s *Store) Verify(d Digest) error
func (s *Store) GetAction(key string) (*Action, error) // ErrMiss / ErrCorrupt
func (s *Store) PutAction(a *Action) error
func (s *Store) Status() (Status, error)
func (s *Store) Prune(maxBytes int64) (PruneResult, error)
func (s *Store) Clean() error

// workgraph/hermetic
type Spec struct { Dir, Package, GOOS, GOARCH string; Tags []string }
func (b *Builder) Build(ctx context.Context, s Spec, out string) (Result, error)
func Matrix() []Platform
func CheckStatic(path string) error
```

Lookup path (warm hit): hash input tree → action key → read `ac/…json`
(small, checksum-verified) → `Restore` by hard link. The payload is not read
on the hot path; the feasibility run showed full re-hashing of a 16 MiB binary
takes 17–65 ms. Copy-on-write: objects are immutable (0444) and restored as
hard links, so a restore costs one `link(2)`; writers that modify an output
must replace the file (rename), which breaks the link instead of mutating the
cache. When the cache and destination are on different filesystems,
`Restore` falls back to a copy. Pruning is LRU by object mtime, refreshed on
every hit.

## 5. Zero-downtime socket handoff protocol

```text
 predecessor (or krew dev master)                 successor
 ─────────────────────────────────                ─────────
 socketpair(AF_UNIX) → rd, wr
 exec successor:
   ExtraFiles = [ln_1..ln_n, wr]       ───────►   fds 3..n+2
   KREWIRE_HANDOFF_FDS=http,admin                 handoff.Listen("http", …) → net.FileListener(fd 3)
   KREWIRE_HANDOFF_READY=<fd of wr>               … start serving …
 wait on rd (deadline)                ◄───────   handoff.Ready(): write "ready\n", close
 on "ready": stop accepting; Shutdown (drain)
 on EOF/timeout: kill successor, keep serving (HAND-3)
```

```go
// lifecycle/handoff
func Listen(name, network, addr string) (net.Listener, error)
func Ready() error
func Start(ctx context.Context, cmd *exec.Cmd, ls []Listener) (*Child, error)
func Upgrade(ctx context.Context) (*Child, error)      // self re-exec with Listen-registered sockets
type Runner struct { Listeners []Listener; Grace time.Duration; OnEvent func(Event) }
func (r *Runner) Reload(ctx context.Context, cmd *exec.Cmd) error
func (r *Runner) Stats() Stats
func SendFiles(c *net.UnixConn, files ...*os.File) error   // SCM_RIGHTS
func ReceiveFiles(c *net.UnixConn, max int) ([]*os.File, error)
```

Two deployment shapes share the protocol: **self-upgrade** (a server
re-executes itself on SIGHUP via `Upgrade`) and **master-child** (`krew dev`
owns the sockets in a `Runner` and swaps app processes, so the listening socket
is open for the whole session and restarts never refuse a connection).
Non-Unix builds compile a fallback where `Start`/`Upgrade` return
`ErrUnsupported` and `Runner.Reload` stops the old child before starting the
new one.

## 6. Three Pillars (3S) review

| Pillar | Review |
| :--- | :--- |
| Secure (S1) | CAS entries are checksum-verified and restored read-only; symlinks in inputs are rejected; the readiness channel is a private socketpair, not a filesystem path; inherited fds are named and consumed once, then env vars are cleared. |
| Sustainable (S2) | minimal dependency; bounded goroutines; governor keeps RSS in the 10–30 MB envelope; CAS has a byte quota with LRU pruning. |
| Scalable (S3) | pool policies give explicit backpressure; CAS keys are portable across machines (trimpath, no absolute paths); handoff supports both inheritance and SCM_RIGHTS. |
