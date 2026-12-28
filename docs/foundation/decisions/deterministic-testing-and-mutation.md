# Decision Record — Deterministic Testing and Mutation Verification Standards

| Field | Value |
|---|---|
| Status | **Accepted for Phase 2 — maintainer ratification requested** |
| Issues | krewire/krewire#177–#183 (Phase 2) |
| Date | 2026-12-11 |
| Deciders | Core and krew maintainers |
| Evidence | [feasibility.md](../testing-feasibility.md), [verification.md](../testing-verification.md) |

This record is the living summary of the Phase 2 standards. When a contract
in [contracts.md](../testing-contracts.md) or a constant it cites changes,
update this record in the same pull request.

## Context

Retained CI history shows no flaky reruns, but a 20-round local probe found
seven tests with pass/fail variance (shared state, random input, resource
exhaustion), and 31 wall-clock sleeps in tests are the precondition for
timing flakes. Line coverage does not show whether assertions would notice a
behaviour change; mutation testing does, and measured `sec` at 43.3% and
`model` at 63.0% (pruned sets).

## Decisions

1. **Time is injected.** Code that waits or measures time depends on
   `synctime.Clock`; tests use `synctime.Virtual` and never `time.Sleep` to
   synchronise (VT-1..VT-8). `testing/synctest` remains available for code
   that calls `time` directly.
2. **Interleavings are explored with seeds.** Concurrency-sensitive code
   carries `perturb` yield points; failures are reported with a replay seed;
   exploration pins `GOMAXPROCS=1` (PB-1..PB-6). `go test -race` stays
   mandatory.
3. **Flaky tests are quarantined, not retried.** Variance across 20 runs
   quarantines a test into a non-blocking lane; 100 consecutive passes under
   virtual time release it (QP-1..QP-6). CI never retries a failed test.
4. **Mutation score is the adequacy metric for `sec` and `model`.** Gate 80%,
   target 85%, drift alerts at 2/5 points (MS-1..MS-6). Pull requests are
   gated on the lines they change; full-package runs are weekly and
   report-only until the packages reach the gate.
5. **Engines live in core, drivers in krew.** All engines are standard
   library packages of the `testing` module (layer 2); `krew test` and the CI
   action are thin drivers; process execution is a port
   (`gotest.Executor`) so `toolchain/sandbox` can supervise children.
6. **Pruning must be proven.** A pruning rule is enabled only after a full,
   unpruned run shows it hides no weak site (MS-6); the current rules passed
   that check (verification.md).

## Consequences

* New time-dependent code is reviewed for `Clock` injection; new sleeps in
  tests need a written justification.
* `sec` and `model` carry a mutation-debt backlog (verification.md §3) that
  must be paid down before the weekly job can enforce the 80% gate.
* Mutation throughput (2-4.5 mutants/s on 8 cores) bounds full runs to the
  scheduled job until mutation schemata land (Phase 3 candidate).

## Revisit when

* `sec` and `model` reach 80%: switch the weekly job from report-only to
  enforcing, and consider gating additional packages.
* `krewire/actions` exists: move the composite action there.
* Go adds runtime hooks for schedule control: revisit explicit yield points.
