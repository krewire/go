# Phase 2 Contracts: Virtual Time, Schedule Perturbation, Quarantine, Mutation Score

Status: accepted for Phase 2 (krewire/krewire#178). Normative words (MUST,
SHOULD, MAY) follow RFC 2119. Every numeric threshold below is defined once in
code and quoted here; the code constant is the source of truth.

| Threshold | Value | Defined in |
|---|---|---|
| Quarantine detection runs | 20 | `quarantine.DefaultPolicy.DetectRuns` |
| Rehabilitation runs | 100 | `quarantine.DefaultPolicy.RehabRuns` |
| Mutation gate, `sec` and `model` | 80% | `mutate.DefaultPolicy.Min` |
| Mutation verification target | 85% | `mutate.Target` |
| Score-drop warning / failure | 2 / 5 points | `mutate.DefaultPolicy.WarnDrop`, `FailDrop` |
| Perturbation yield probability / max yield units | 0.5 / 3 | `perturb.DefaultProbability`, `DefaultMaxYields` |

## 1. Virtual time (`testing/synctime`)

**VT-1 Interface.** Production code that reads time MUST depend on
`synctime.Clock`, whose methods mirror the `time` package one-to-one: `Now`,
`Since`, `Until`, `Sleep`, `After`, `Tick`, `NewTimer`, `NewTicker`,
`AfterFunc`. `synctime.Real()` delegates to `time` and is what production
wiring passes. Because `time.Timer.C` and `time.Ticker.C` are struct fields,
the `Timer` and `Ticker` interfaces expose the channel as `C()`; migrating a
call site is a mechanical rewrite (`t.C` becomes `t.C()`).

**VT-2 Deterministic advancement.** A `Virtual` clock never reads the wall
clock. Its time changes only through `Advance(d)`, `AdvanceTo(t)`, `Step()`
or, in auto-step mode, `Sleep`. Time never moves backwards; `AdvanceTo` with a
instant that is not after `Now()` changes nothing.

**VT-3 Ordered dispatch.** Pending events are dispatched in ascending
`(deadline, sequence)` order, where the sequence number is assigned when the
event is armed (or re-armed by a ticker period or `Reset`). Two events with
the same deadline fire in arming order. While an event is dispatched, `Now()`
equals its deadline. For a fixed program and a fixed sequence of
`Advance`/`Step` calls issued from one goroutine, the order and timestamps of
all dispatched events are identical on every run.

**VT-4 Dispatch semantics.** Channel timers and tickers deliver with a
non-blocking send into a one-slot buffer; a tick that finds the slot full is
dropped, as with `time.Ticker`. `AfterFunc` callbacks dispatched by `Advance`
run synchronously on the advancing goroutine, outside the clock's lock and in
dispatch order, so they may arm, stop or reset timers. Arming with a
non-positive duration fires immediately; for `AfterFunc` the callback then
runs on a new goroutine, matching `time.AfterFunc`.

**VT-5 Auto-stepping.** `WithAutoStep()` makes `Sleep(d)` advance the clock
by `d` itself instead of blocking. Auto-stepping is deterministic only when a
single goroutine drives time; tests with several sleeping goroutines MUST
drive time explicitly with `Advance`/`Step`.

**VT-6 Cancellation.** `Stop` and `Reset` follow Go 1.23+ semantics: they
report whether the timer was pending, and after they return no value from a
previous arming is received from `C()`. A stopped ticker never ticks again;
`Ticker.Reset` re-arms with the new period counted from `Now()`.
`NewTicker`/`Ticker.Reset` panic on a non-positive period; `Tick` returns
nil, as in the `time` package.

**VT-7 Synchronisation without sleeps.** Tests MUST NOT use `time.Sleep` to
wait for code under test to arm a timer. They call
`WaitPending(ctx, n)`, which blocks until `n` events are pending.

**VT-8 Selection.** `synctime.FromEnv()` returns a virtual clock when
`KREW_VIRTUAL_TIME=1` (set by quarantine rehabilitation, and by
`krew test --virtual-time` once krew adds it) and the real clock otherwise.

**Relation to `testing/synctest`.** Go's standard `testing/synctest` bubbles
fake time for code that calls the `time` package directly and advances it when
every goroutine in the bubble is durably blocked. `synctime` is complementary:
it is injectable outside tests, lets a test step time explicitly to any
instant, and does not depend on runtime blocking detection. Both are standard
library only.

## 2. Schedule perturbation (`testing/perturb`)

**PB-1 Yield points.** Code under test marks interleaving-sensitive places
with `p.Yield("name")`, or uses `perturb.Mutex` (yield before `Lock`, after
`Unlock`), `perturb.Send` and `perturb.Recv` (yield before the channel
operation). A nil `*Perturbator` is a no-op so the points can stay in code.

**PB-2 Decisions.** The decision for the n-th visit of a point is a pure
function of `(seed, point name, n)` (SplitMix64 over the seed, the FNV-1a hash
of the name and the visit index). A visit yields with probability
`Probability` and then performs `1..MaxYields` yield units; one unit is two
`runtime.Gosched()` calls, because the scheduler serves its global run queue
first on every 61st tick, which a single call can hit.

**PB-3 Systematic first schedule.** Seed 0 is reserved: every visit yields.
Exploration iteration 0 always uses seed 0; iterations i > 0 use
`SeedFor(base, i)`, a SplitMix64 of `base + i`.

**PB-4 Seed logging.** Every exploration iteration is a subtest named
`seed=<n>`; a failing iteration logs
`replay: KREW_PERTURB_SEED=<n> go test -run '^<Test>$'`. With
`KREW_PERTURB_SEED` set, `perturb.Run` executes only that seed.

**PB-5 Replay guarantee.** Replaying a seed reproduces the identical decision
log. Exploration and replay pin `GOMAXPROCS=1` (restored afterwards), under
which the scheduler is cooperative and the replayed outcome matches; with
`Parallel: true`, replay of the outcome is best-effort. Tests that call
`perturb.Run` MUST NOT also call `t.Parallel`.

**PB-6 Scope.** Perturbation finds atomicity and ordering bugs that the race
detector cannot see because every access is synchronised. It complements, and
never replaces, `go test -race`.

## 3. Quarantine (`testing/quarantine`)

**QP-1 Isolation criterion.** A top-level test is a quarantine candidate when,
across `DetectRuns` (20) independent `go test -json -count=1 -shuffle=<run>`
processes, it records at least one pass and at least one failure. A test that
fails in every run is broken, not flaky, and MUST be fixed or reverted.

**QP-2 List.** Quarantined tests live in `.krew/quarantine.json`
(`version: 1`), one entry per package and top-level test with category,
reason, date, owner and tracking issue. Subtests are quarantined through their
parent. The list is reviewed like code.

**QP-3 Lanes.** The blocking lane runs everything with
`-skip '^(<quarantined names>)$'` and is the only lane that gates. The
quarantine lane runs the listed tests with `-run` and is reported but never
fails the build. Matching is by test name, so a quarantined name is also
skipped in other packages of the same run; keep test names unique within the
gated packages.

**QP-4 Categories.** Each entry carries one taxonomy class from the Phase 2
feasibility study: `timing` (wall-clock sleeps, deadlines), `ordering`
(scheduler races, map order, shuffle order), `shared-state` (package globals,
environment, working directory, file system, test-order dependence),
`random-input` (assertions over random identifiers or data), `external`
(network, ephemeral ports, time zone, platform), or `unclassified` (newly
detected).

**QP-5 Rehabilitation.** A quarantined test is released only after
`RehabRuns` (100) consecutive passes in one `-count=100` process with
`KREW_VIRTUAL_TIME=1`; a single failure restarts the count. See
`docs/guides/quarantine-rehabilitation-runbook.md`.

**QP-6 Budget.** A quarantined test older than 30 days without an owner
SHOULD be escalated; the list SHOULD stay below 1% of the tests in the gated
packages.

## 4. Mutation score (`testing/mutate`)

**MS-1 Operators.** Arithmetic (`+`↔`-`, `*`↔`/`, `%`→`*`, the matching
assignment operators, `++`↔`--`), relational (each comparison replaced by
every other comparison valid for its operand type plus `true` and `false`),
boolean (`&&`↔`||`, removal of `!`, `true`↔`false`). Mutants are type-aware:
string concatenation, constant declarations and constant expressions are not
mutated.

**MS-2 Score.** `score = killed / (killed + survived)`. A mutant is killed
when `go test` fails or times out, survived when it passes, stillborn when it
does not compile (excluded). Pruned and out-of-scope mutants are not
evaluated and do not count.

**MS-3 Gate.** `github.com/krewire/krewire/sec` and
`github.com/krewire/krewire/model` MUST score at least 80%. Other packages
are ungated by default and MAY opt in.

**MS-4 Verification target.** Releases SHOULD keep those packages at or above
85%, which leaves five points of headroom over the gate.

**MS-5 Drift alerts.** A pull request whose score falls by 2 points or more
against the stored baseline report receives a warning annotation; by 5 points
or more it fails, even above the minimum.

**MS-6 Pruning.** Only provably equivalent or subsumed mutants are pruned:
dead code behind constant conditions, algebraic identities (`x+0`/`x-0`,
`x*1`/`x/1`), duplicates, and, for comparisons of ordered operands,
relational mutants outside the sufficient ROR subset of Kaminski, Ammann and
Offutt (2011). Comparisons of unordered operands (`==`/`!=` on pointers,
interfaces, structs) keep all three mutants. A pruning rule MUST be
validated against a full, unpruned run before it is enabled.
