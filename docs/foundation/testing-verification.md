# Phase 2 Verification: Determinism, Perturbation, Mutation Scoring

Status: executed 2026-12-11 (krewire/krewire#181). Environment as in
[feasibility.md](testing-feasibility.md): Apple M1 (8 cores), 8 GiB, macOS 27.2.1,
Go 1.27.4 darwin/arm64, `TMPDIR` on a non-symlinked directory.

## 1. Virtual-time determinism

`TestMultiTimerDeterminism` (`testing/synctime/determinism_test.go`) runs a
multi-timer simulation 1000 times: 60 one-shot callbacks with seeded random
deadlines that re-arm, stop and reset each other and spawn child timers,
three tickers (one reset and one stopped mid-run), and two channel timers the
driver re-arms, for 12 virtual seconds.

```text
go test -count=1 -v -run Determinism ./testing/synctime
1000 iterations identical: 3784 steps, 3906 trace lines, sha256 b7e84c46c3b942f7, 3.51ms per iteration
```

Result: **1000/1000 byte-identical traces** (target 100%). Under `-race` the
test runs 50 iterations (`race_on_test.go`) because there it checks race
freedom, not determinism; `TestConcurrentUseIsRaceFree` drives one clock from
eight goroutines while another advances it.

## 2. Perturbation race detection and replay

Fixture: two goroutines withdraw 70 from a balance of 100 with an atomic load,
a yield point, and an atomic store (`testing/perturb/verify_test.go`). Every
access is atomic, so the race detector cannot report it.

| Measurement | Result |
|---|---|
| Without perturbation, `GOMAXPROCS=1`, 1000 runs | overdraft in 0/1000 runs (latent) |
| `Explore`, 1000 different bases, 4 iterations max | exposed at iteration 1 for 1000/1000 bases (systematic seed 0) |
| Random seeds only (iteration 0 skipped), 1000 bases | mean 2.03 iterations, max 12; under 5 iterations for 927/1000 bases |
| Replay of each exposing seed, 10x per seed | decision logs identical 10000/10000; outcome reproduced 10000/10000 on an idle machine |
| Same replay during the 20-round module probe (heavy load) | decision logs identical; outcome 9990/10000 |

Target "exposed in under 5 iterations": **met** through the systematic first
schedule (contracts.md PB-3); random seeds alone meet it for 92.7% of bases.
Target "reproduces identically with saved seeds": **met for the decision
log**; the observed outcome is reproduced except under heavy host load, where
OS descheduling lets the runtime preempt a goroutine (PB-5 documents replaying
a few times).

## 3. Mutation scoring

Commands: `testgate mutate -json <file> <dir>` (pruned) and
`testgate mutate -no-prune -json <file> <dir>` (full), 8 workers.

| Package | Mode | Generated | Evaluated | Killed | Survived | Stillborn | Score | Wall |
|---|---|---|---|---|---|---|---|---|
| `model` | pruned (initial rule) | 338 | 176 | 108 | 67 | 1 | 61.7% | 38.8 s |
| `model` | full (`-no-prune`) | 338 | 338 | 252 | 84 | 2 | 75.0% | 108.6 s |
| `sec` | pruned (initial rule) | 1619 | 859 | 340 | 498 | 21 | 40.6% | 415 s |
| `sec` | full (`-no-prune`) | 1619 | 1619 | 843 | 748 | 28 | 53.0% | 713 s |
| `model` | pruned (final rule) | 338 | 182 | 114 | 67 | 1 | **63.0%** | 44.0 s |
| `sec` | pruned (final rule) | 1619 | 935 | 396 | 518 | 21 | **43.3%** | 440 s |

"Final rule" is the pruning after the fix in §3.1; its rows were measured by
re-running the whole packages (`testgate mutate -min 0 -diff b5f953d~1 sec
model`; that revision predates the module layout, so every line is in scope).
`sec` matched the outcomes predicted from the full run exactly; `model`
differed by the one unstable mutant described next (62.4% predicted, 63.0%
measured). Timeouts count as kills (5 in `sec`).

One `model` mutant changed outcome between two runs:
`model/ledger.go:114` `b.BlockHash != expectedHash` → `>` was killed once
and survived once. The block hash covers a `time.Now()` timestamp, so whether
the tampered hash sorts above the original is random: a random-input
dependency in the tests, visible only through mutation. Scores of the gated
packages can therefore vary by one mutant (0.6 points for `model`) until that
test pins the timestamp.

Target ">= 85% on `sec` and `model`": **not met.** The scores measure the
existing test suites, not the tool: survivors are concentrated in
`sec/safepath.go` (124), `sec/approval_signal.go` (75), `sec/ssrf.go` (65),
`sec/csrf.go` (45), `sec/pii.go` (41) and `model/ledger.go` (26),
`model/task.go` (14). Typical survivors are unasserted summary strings and
counters (`model/evidence.go` counts in the failure summary) and untested
boundaries (`>` vs `>=`). These scores predate the Phase 0
rewrite of `sec/safepath.go`; the weekly full run measures the new version. Raising
both packages above 85% is a test-writing backlog, recorded as Phase 3 input
in [handoff.md](testing-handoff.md); the committed `.krew/mutation-baseline.json`
holds today's pruned scores (final rule) so drops are caught meanwhile.

Accuracy of the scoring itself is verified by unit tests on a fixture package
with known outcomes (`testing/mutate/mutate_test.go`): untested code survives,
known equivalent mutants (`x > limit` → `x >= limit` in a clamp, `i < n` →
`i != n` in a counting loop) survive, `++` → `--` in a loop is killed by
timeout, a failing baseline is rejected, and diff scoping evaluates exactly
the changed line.

### 3.1 Pruning (target: >= 25% fewer evaluations without loss of accuracy)

A *violation* is a pruned mutant that survived although every kept mutant of
its expression was killed, i.e. a test gap the pruned run would hide. A *weak
site* is an expression with at least one surviving mutant; *missed* counts
weak sites that only the full run reports. `mutate.CheckPruning` computes
both from a `-no-prune` run (`Report.pruneCheck`).

| Package | Rule | Pruned | Reduction | Pruned that survived | Violations | Weak sites full / missed |
|---|---|---|---|---|---|---|
| `model` | initial | 162 of 338 | 47.9% | 16 | 0 | 56 / 0 |
| `sec` | initial | 760 of 1619 | 46.9% | 250 | **3** | 320 / **3** |
| `model` | final | 156 of 338 | **46.2%** | 16 | **0** | 56 / **0** |
| `sec` | final | 684 of 1619 | **42.2%** | 230 | **0** | 320 / **0** |

The initial rule also pruned the negation of `==`/`!=` on unordered operands,
on the theory that `true` and `false` subsume it. That holds only when the
predicate is evaluated once per test; in `sec` it failed at three sites
(`rate.go:44`, `safepath.go:86`, `safepath.go:232`), all such negations. The
final rule keeps those mutants; recomputed from the same full-run outcomes it
hides no weak site in either package. Target: **met** (42.2% and 46.2%, no
accuracy loss on the measured packages).

Pruning changes the score's denominator (it removes mostly easy-to-kill
subsumed mutants), so pruned and full scores are not interchangeable; the
gate and the committed baseline both use the pruned score.

## 4. Race detector

All core modules at the time (35) in one invocation (workspace mode):

```text
P=$(go list -m -f '{{.Path}}/...' | grep '^github.com/krewire/krewire/')
go test -race -count=1 $P     # exit 0 in 74 s; 87 packages ok; 0 "WARNING: DATA RACE"
```

Target "zero data races under `go test -race`": **met** (with `TMPDIR` on a
non-symlinked directory for the pre-existing macOS `sec` failure,
feasibility.md §1.3).

## 5. Release checks

**Cross-compilation** (`GOWORK=off CGO_ENABLED=0 go build -trimpath
-ldflags "-s -w" ./cmd/testgate` in `testing/`):

| Target | Size | `file` / `otool -L` |
|---|---|---|
| linux/amd64 | 5.8 MB | ELF, statically linked |
| linux/arm64 | 5.5 MB | ELF, statically linked |
| darwin/amd64 | 5.9 MB | Mach-O; links `libSystem.B.dylib`, `libresolv.9.dylib` |
| darwin/arm64 | 5.5 MB | Mach-O; links `libSystem.B.dylib`, `libresolv.9.dylib` |
| windows/amd64 | 6.0 MB | PE32+ console |
| windows/arm64 | 5.5 MB | PE32+ console |

Linux binaries have no dynamic linker dependency; macOS and Windows binaries
depend only on operating-system libraries, which those platforms require
(release.md §3).

**Downstream compatibility** (all core modules at the time, 35, same patterns as §4):

| Runner | Exit | Top-level tests passed / failed / skipped | Wall |
|---|---|---|---|
| `go test -json -count=1` | 0 | 1061 / 0 / 1 | 45 s |
| `testgate test -virtual-time` (canary runner, empty quarantine list) | 0 | 1061 / 0 / 1 | 49 s |

Identical outcomes: zero breaking changes for the downstream modules.
