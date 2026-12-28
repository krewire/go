# Phase 2 Completion Certificate and Handoff to Phase 3

| Field | Value |
|---|---|
| Phase | 2 — Deterministic testing, quarantine and mutation verification |
| Issues | krewire/krewire#177–#183 |
| Branch | `fino-p2` (based on `main` `9cdcaa9`) |
| Date | 2026-12-11 |
| Sign-off | **Conditional** — engineering complete; two verification targets open (below); maintainer counter-signature required |

## 1. Deliverables

| Step | Issue | Deliverable | State |
|---|---|---|---|
| 00 Feasibility | #177 | [feasibility.md](testing-feasibility.md), `testing/synctime`, mutant generator | done |
| 01 Requirements | #178 | [contracts.md](testing-contracts.md), `mutate.DefaultPolicy` | done |
| 02 Architecture | #179 | [architecture.md](testing-architecture.md), `testing/gotest` port | done |
| 03 Build | #180 | `synctime`, `perturb`, `quarantine`, `mutate` | done |
| 04 Verification | #181 | [verification.md](testing-verification.md) | done; mutation-score target **not met** |
| 05 Release | #182 | `testgate`, test-gate action and workflow, [release.md](testing-release.md) | core done; canary tag and `krew` wiring are maintainer actions |
| 06 Operations | #183 | runbooks, triage guide, ADR, this certificate | done |

## 2. Acceptance status

| Criterion | Evidence | Status |
|---|---|---|
| 10 s timeout suite < 50 ms without sleeps | 231 virtual s in 0.27 ms | met |
| 1000 multi-timer runs identical | 1000/1000, sha256 `b7e84c46…` | met |
| Latent race exposed in < 5 iterations, seed replay | 1000/1000 at iteration 1; logs identical | met (outcome replay 99.9% under heavy load) |
| Mutation kill score ≥ 85% on `sec`, `model` | `sec` 43.3%, `model` 63.0% (pruned, final rule) | **not met** |
| Pruning ≥ 25% fewer evaluations without accuracy loss | 42.2% (`sec`) / 46.2% (`model`), 0 violations, 0 missed weak sites | met (after a rule fix found by the full run) |
| Zero races under `go test -race` | 35 modules, 87 packages, 0 races (verification.md §4) | met |
| Static cross-platform binaries | Linux static; macOS/Windows link only system libraries | met within platform limits |
| Canary `v0.1.0-canary.2` tagged | — | **open** (maintainer) |
| Mutation CI step < 60 s | §3 | met for diff-scoped PRs; full runs exceed it and are scheduled |

## 3. Mutation performance audit

Budget: 60 s for the mutation step of a pull request (mutation-triage.md).

Audit method: `testgate mutate -min 0 -diff <base> sec model` against
historical bases, 8 workers, on the machine of feasibility.md (idle). Each
row includes loading, type-checking and the baseline `go test` of both
packages.

| Diff base | Change in scope | Mutants evaluated (`sec` + `model`) | Wall |
|---|---|---|---|
| `34469c6~1` | 3 lines, no operators | 0 + 0 | 2.5 s |
| `09699b5~1` | `sec/mask.go` streaming masker (113 lines) | 37 + 0 | 12.6 s |
| `4c63e23~1` | the above plus a `model` field | 37 + 0 | 14.1 s |
| `8a4d268~1` | the above plus fuzz targets | 37 + 0 | 14.0 s |
| `b5f953d~1` | whole packages (worst case) | 935 + 182 | 484 s |

Result: pull requests of typical size stay **well under 60 s** (12-14 s for
a 113-line change to `sec`, about 0.34 s per mutant). GitHub's 4-vCPU
runners have half the workers, so expect roughly twice these times; a pull
request that puts more than about 80 mutants of `sec` in scope will exceed
the budget, and the triage guide's performance section applies. Full-package
runs (7-8 min here) exceed the budget by design and run weekly.

## 4. Operations in place

* [Quarantine rehabilitation runbook](../guides/quarantine-rehabilitation-runbook.md)
  (100-run virtual-time exit criterion).
* [Mutation score drop triage](../guides/mutation-triage.md) with alert
  thresholds (warn 2 points, fail 5 points, gate 80%).
* [Decision record](../decisions/deterministic-testing-and-mutation.md),
  the living ADR for these standards.
* `.krew/mutation-baseline.json`: today's pruned scores, refreshed by PRs
  that raise them.

## 5. Handoff to Phase 3 (ordered backlog)

1. Pay down mutation debt in `sec` (518 survivors; start with
   `approval_signal.go`, `ssrf.go`, `csrf.go`, `pii.go`; write `safepath.go`
   tests against the Phase 0 rewrite) and `model` (68 survivors; `ledger.go`,
   `task.go`). When both reach 80%, make the weekly job enforcing.
2. Fix the seven flaky tests found by the probe (feasibility.md §1.2):
   `runtime/component.TestUseEvent_OutsideRenderPanics` (test-order state
   leak), `observe.TestDiagnosticsBundle` (asserts absence of `abc` in random
   hex), and the five port-exhaustion-sensitive HTTP tests.
3. Inject `synctime.Clock` into the 69 production files that call the `time`
   package directly, starting with `resilience`, `cache` and `cloud/worker`,
   and delete the 31 test sleeps.
4. Mutation schemata to cut per-mutant cost (architecture.md §5).
5. Tag `v0.1.0-canary.2`, wire `krew test` (release.md §5), and decide
   whether the action moves to `krewire/actions`.
