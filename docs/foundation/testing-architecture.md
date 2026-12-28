# Phase 2 Architecture: Virtual Clock, Perturbation Interceptor, Mutation Pipeline

Status: accepted (krewire/krewire#179). Contracts: [contracts.md](testing-contracts.md).

## 1. Placement and layering

All four components are packages of the existing `testing` module
(`github.com/krewire/krewire/testing`, layer 2) and import only the standard
library and each other:

```text
krew (layer 3: `krew test` flags) ──► testing/cmd/testgate (CI binary)
                                   ╲        │
                                    ▼       ▼
   testing/quarantine ──► testing/gotest ◄── testing/mutate
   testing/perturb        testing/synctime         (minimal dependency)
```

The roadmap names `krew/core/test/mutate` and `krew/core/test/quarantine`.
The engines live in core instead because `krew` is layer 3 and must stay a
thin driver (no upward dependencies, [Dependency Policy](../dependency-policy.md)), and because the CI action has to
run in this repository without the CLI. `krew test` imports these packages;
nothing here imports `krew` or `toolchain`.

`testing/gotest` is the execution port: an `Executor` interface plus the
default `Local` implementation (explicit argv, allowlisted environment,
deadline, bounded output). `toolchain/sandbox` (Phase 0, #164) is a stricter
supervisor with process-group termination and secret masking; it sits in a
peer layer-2 module, so `krew` adapts it to `gotest.Executor` rather than
`testing` importing `toolchain`.

## 2. Virtual clock (`testing/synctime`)

```text
Virtual{ mu; now; seq; q: min-heap of *event ordered by (when, seq); changed chan }
event{ when, seq, index, period, ch (cap 1) | fn }
```

* **Insertion** (`NewTimer`, `NewTicker`, `AfterFunc`, `Reset`): under `mu`,
  assign `seq++`, `when = now + d`, `heap.Push` — O(log n). The `changed`
  channel is closed and replaced to wake `WaitPending` callers.
* **Cancellation** (`Stop`, `Reset`): `heap.Remove(event.index)` — O(log n);
  the one-slot channel is drained under the lock, which gives the Go 1.23
  "no stale value" guarantee.
* **Dispatch** (`AdvanceTo(t)`): loop { lock; if the head is due, pop it, set
  `now = head.when`, re-push tickers with `when += period` and a fresh `seq`;
  unlock; deliver }. Delivery happens outside the lock, so callbacks can
  re-enter the clock without deadlock, and the loop re-reads the head after
  every event, so events armed by a callback at or before `t` are dispatched
  in the same call.
* **Thread safety**: every field is guarded by one mutex; there is no
  background goroutine, so there is no clock skew between goroutines and
  nothing to leak. `go test -race` covers concurrent arm/stop/advance.

## 3. Perturbation interceptor (`testing/perturb`)

```text
Yield(point) ─► lock; visit = visits[point]++ ; n = decide(seed, point, visit); log; unlock
             └► 2n × runtime.Gosched()
Explore(cfg, fn): GOMAXPROCS(1); for i: seed = SeedFor(base, i); fn(New(seed)) until error
Replay(seed, fn): same pinning; returns the decision log for comparison
```

Injection points are explicit rather than automatic. Go has no supported hook
to intercept every channel operation or mutex, and rewriting sources to add
them would change the code under test; the instrumented `Mutex`, `Send` and
`Recv` wrappers cover the cases the contract names. Per-point visit counters
make each decision independent of how visits to *different* points
interleave, which is what lets a seed replay.

## 4. Quarantine runner (`testing/quarantine`)

```text
Detect:      20 × `go test -json -count=1 -shuffle=<run>` ─► gotest.Tallies ─► Candidates
RunLanes:    blocking   `go test -json -count=1 -skip '^(q…)$' <pkgs>`  (gates)
             quarantine `go test -json -count=1 -run  '^(q…)$' <q pkgs>` (reports)
Rehabilitate `go test -json -count=100 -run '^(q…)$' <pkg>` with KREW_VIRTUAL_TIME=1
```

The list is a versioned JSON file so changes are reviewable diffs. Outcomes
come from the test2json stream (`gotest.ParseEvents`), never from scraping
human output.

## 5. Mutation pipeline (`testing/mutate`)

```text
Load ─► Generate ─► Prune ─► Scope/Limit ─► worker pool ─► Report ─► Policy.Judge
```

1. **Load**: `go list -export -deps -json .` compiles dependencies (cached)
   and yields their export data; the target's non-test files are parsed with
   `go/parser` and type-checked with `go/types` through
   `go/importer.ForCompiler("gc", lookup)`. No third-party loader is needed.
2. **Generate**: one `ast.Inspect` pass per file. Type information gates
   each operator (no `-` on strings, ordered comparisons only on ordered
   types), and constant declarations and constant expressions are skipped,
   which avoids most stillborn mutants before any compilation. A mutant is a
   byte-range rewrite `[Offset, End) → Replacement` of the original source, so
   line numbers never shift and no printer round trip is needed. IDs follow
   file and offset order, so reports are reproducible.
3. **Prune** (equivalent and redundant mutants, MS-6):
   * *Compiler dead code*: an `if` whose condition is a constant marks the
     branch the compiler eliminates; mutants inside are equivalent.
   * *AST algebraic identities*: `x+0`/`x-0` and `x*1`/`x/1` swaps.
   * *Duplicates*: identical rewrites of the same range.
   * *Subsumption*: for ordered operands, relational mutants outside the
     sufficient ROR subset (unordered `==`/`!=` sites keep all mutants).
   Object-code comparison (compile every mutant and drop those whose object
   file equals the original's) was considered and deferred: it costs a
   compilation per mutant, which is most of the cost it would save
   (feasibility.md §3 measures 1.7-3.4 s per evaluated mutant, mostly build
   and link).
4. **Execute**: N workers (default `NumCPU`) each write the mutated file and a
   `-overlay` JSON into a private temporary directory and run
   `go test -overlay=<json> -count=1 -failfast -vet=off -timeout=<T> .`
   through the `Executor`. The overlay makes the go command compile the
   mutated bytes in place of the original file: the repository is never
   written to, no module copy is made, and the build cache is shared, so only
   the mutated package and its test binary are rebuilt. `T` defaults to
   ten times the baseline run, at least 30 s.
5. **Classify and aggregate**: exit 0 → survived; `[build failed]` or
   `[setup failed]` → stillborn; test-binary timeout → killed (timeout);
   other failures → killed. `Report` keeps every mutant with its status or
   pruning reason, so a survivor list is always available for triage.
6. **Gate**: `Policy.Judge` compares the score with the package minimum and
   with the previous report (score-drop alerts).

Mutation schemata (compile all mutants into one binary and select one at run
time) would remove the per-mutant link step. It needs a typed helper per
operator site and cannot rewrite constant contexts, so it is recorded as a
Phase 3 optimisation candidate, not part of this design.
