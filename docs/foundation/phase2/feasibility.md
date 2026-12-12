# Phase 2 Feasibility: Flaky-Test Pathologies, Virtual Time, AST Mutation

Status: signed off with findings (krewire/krewire#177). All figures were
measured on 2026-12-11 and are reproducible with the commands given.

Environment: Apple M1 (4 performance + 4 efficiency cores), 8 GiB RAM,
macOS 27.2.1 (26B131), Go 1.27.4 darwin/arm64, `CGO_ENABLED=0` for builds,
`TMPDIR` set to a non-symlinked directory (see §1.3). CI figures come from the
GitHub Actions history of `krewire/krewire` (ubuntu-latest).

## 1. Flaky-test taxonomy

### 1.1 Historical CI runs

Source: `gh run list -R krewire/krewire -L 1000` returned 183 runs, the full
retained history (2026-10-18 to 2026-12-11). The 59 failed runs were
classified from `gh run view <id> --log-failed`.

* **Re-runs: 0.** No run has `attempt > 1`.
* **Same commit, mixed outcome: 0.** No workflow/commit pair has both a
  success and a failure.

| Failure class | Runs | Deterministic? |
|---|---|---|
| Workspace provisioning (missing sibling repos, `go.mod`/`go.sum`/replace targets absent) | 25 | yes |
| Deterministic test regression (`web/ssg` `TestModularComponentsAndPackages`, 8 CI + 2 nightly) | 10 | yes |
| Formatting gate (`gofmt -l`) | 8 | yes |
| Stale package paths after restructuring (`./packages/... [setup failed]`) | 5 | yes |
| Release/attestation configuration (no attestation subjects, missing `cmd/ai`, existing tag) | 5 | yes |
| Vulnerability audit findings (`govulncheck`) | 2 | yes |
| `go.work` drift check | 1 | yes |
| External service error (Sigstore transparency log HTTP 500) | 1 | **no** |
| Logs no longer available | 2 | unknown |

Finding: in the retained history, CI failures are configuration and
regression failures, not flaky tests. The only non-deterministic failure is an
external service outage. The history is short (eight weeks) and CI never
re-runs jobs, so flakes that pass on first attempt are invisible to it; §1.2
measures them directly.

### 1.2 Local repetition probe

All core modules at the time (35), 20 rounds, each round
`go test -json -count=1 -shuffle=on ./...` per module (about 78 s per round on
an idle machine; the probe overlapped other work on the same machine).
1062 top-level tests; 21,042 passes, 11 failures, 20 skips; no test failed in
every round. Tests with pass/fail variance in pre-existing packages:

| Test | Fails/20 | Class | Evidence |
|---|---|---|---|
| `runtime/component.TestUseEvent_OutsideRenderPanics` | 3 | shared-state (test order) | fails 3/3 with `-shuffle=1796987458764923000`, passes 20/20 alone: an earlier test leaves a render scope active |
| `observe.TestDiagnosticsBundle` | 1 | random-input | asserts the JSON bundle lacks the substring `abc`, which random hex IDs sometimes contain; 4/500 failures with `-count=500` |
| `testing/browser.TestBrowser_New_Valid`, `TestBrowser_Click_Valid` | 1 each | external (resources) | `connect: can't assign requested address` (ephemeral port exhaustion) in the same round |
| `web/gateway.TestGateway_RouteTimeoutEnforced`, `TestGateway_RoundRobinLoadBalancing` | 1 each | external (resources) | 502 from the same exhaustion; 50/50 passes when rerun on an idle machine |
| `apicontract/examples/todo/todoclient.TestConsumerThroughGateway` | 1 | external (resources) | same `can't assign requested address` |

Two failures came from Phase 2 packages that were under construction during
the probe and are excluded above (`testing/perturb` before the fix described
in contracts.md PB-2, and a replay divergence under load that led to PB-5).

### 1.3 Static census of flake-prone constructs

Across 227 test files: 31 `time.Sleep` calls in 16 files (largest:
`cloud/service/messaging` 6, `cloud/apphost` 4, `cache` 3; sleeps range from
1 ms to 300 ms, plus one `time.Hour` in a helper), 10 `time.After`, 24
`time.Now()`, 2 `os.Setenv` (1 file) versus 11 `t.Setenv`, 25
`httptest.NewServer`, 0 `t.Parallel`. Production code calls
`time.Now/Sleep/After/NewTimer/NewTicker/Since` 172 times in 69 files; these
are the injection candidates for `synctime.Clock`.

On macOS, `sec` fails two tests (six assertions) on `main` because `t.TempDir()` lives under the
`/var` → `/private/var` symlink (`TestSafePath_ValidCases`,
`TestSecurityAssurance_PathTraversalSafePath`); this is an `external`
(platform) failure, deterministic per host, and is addressed by the Phase 0
`SafePath` rework on `fino-p0`. Measurements here set `TMPDIR` to a
non-symlinked directory.

### 1.4 Taxonomy

`timing` (sleeps, real deadlines), `ordering` (scheduling, shuffle order),
`shared-state` (globals, environment, test-order dependence),
`random-input` (assertions over random data), `external` (network, ports,
platform, third-party services). Observed frequencies (9 failures in pre-existing packages):
shared-state 3, random-input 1, external 5; timing-class flakes were not
observed, but the 31 sleeps are their known precondition. The taxonomy is the
`category` field of quarantine entries (contracts.md QP-4).

## 2. Virtual clock prototype

`testing/synctime.Virtual` (priority queue of events, explicit advancement).
`TestSyntheticTimeoutSuite` runs twenty cases that each block on a 10-second
timeout plus a five-attempt exponential backoff (231 virtual seconds):

```text
go test -count=1 -v -run Synthetic ./testing/synctime
virtual time simulated: 231s; wall time: 274.959µs
```

Target `< 50 ms`: met (0.27 ms), with no wall-clock sleep in the clock or the
test (`grep -n 'time.Sleep' testing/synctime/*.go` finds only the real-clock
adapter).

## 3. AST mutation prototype

`testing/mutate` generates arithmetic, relational and boolean mutants with
`go/ast` and type information from `go/types` (contracts.md MS-1):

| Package | Mutants | arithmetic | relational | boolean | Pruned (MS-6) |
|---|---|---|---|---|---|
| `sec` | 1619 | 20 | 1425 | 174 | 760 (46.9%) |
| `model` | 338 | 8 | 291 | 39 | 162 (47.9%) |

Loading, type-checking and generating both packages takes 0.43-0.46 s (warm
build cache, three runs; 1.35 s on one run that overlapped other work).

Execution throughput (`testgate mutate`, 8 workers, `go test -overlay` per
mutant, pruned set):

| Package | Evaluated | Wall | Mutants/s | Median per mutant | Baseline `go test` |
|---|---|---|---|---|---|
| `model` | 176 | 38.8 s | 4.5 | 1.72 s | 0.59 s |
| `sec` | 859 | 415 s | 2.07 | 3.41 s | 1.22 s |

Per-mutant cost is dominated by compiling the mutated package, compiling and
linking its test binary, and running the tests. A full `sec` run therefore
exceeds the 60-second CI budget by about 7x on this machine; pull requests
use diff-scoped mutation (`-diff <base>`), and full runs move to a scheduled
job (see release.md). Mutation schemata would remove the per-mutant link and
are recorded as a Phase 3 candidate (architecture.md §5).

## 4. Standard-library purity

```text
go list -deps -test ./synctime ./perturb ./quarantine ./mutate ./gotest ./cmd/testgate \
  | grep '\.' | grep -v '^github.com/krewire/krewire/testing/'
crypto/internal/entropy/v1.0.0          # a standard-library package
CGO_ENABLED=0 go build ./synctime ./perturb ./quarantine ./mutate ./gotest ./cmd/testgate   # ok
```

No third-party testing dependency is used. (The `testing` module's
pre-existing root package imports `golang.org/x/net/html`; the Phase 2
packages do not.)

## 5. Sign-off

| Criterion | Result |
|---|---|
| Empirical flake taxonomy across historical CI runs | done: 59 failed runs classified; 0 flakes in CI history; 7 flaky tests in pre-existing packages found by a 20-round local probe |
| Virtual clock: 10 s timeout suite < 50 ms without sleeps | met: 0.27 ms for 231 virtual s |
| AST mutation: arithmetic, relational, boolean via `go/ast` | met |
| 100% standard library, zero third-party test dependencies | met |
| Mutation within a 60 s CI budget for full packages | **not met** for `sec` (415 s); mitigated by diff scoping |
