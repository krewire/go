# Runbook — Architecture Boundary Violations and Sandbox Escapes

Scope: Phase 0 controls (krewire/krewire#169). Source of truth for rules:
`conformance/architecture.json`; tools: `archcheck`, `phase0`. Other guides
should link here rather than copy it.

## 1. Triage a failing gate

| Signal | First command | Section |
|---|---|---|
| `archcheck` exit 1 / `P0-AST` FAILED | `go run ./conformance/cmd/archcheck` | §2 |
| `archcheck` exit 2 / `P0-ARCH-CONTRACT` FAILED | `go run ./conformance/cmd/archcheck` (prints the contract error) | §3 |
| `P0-SAFEROOT`, `P0-PROCESS`, `P0-SECRETS` FAILED | read the gate output in `phase0-report.json`; rerun `go test -v -run '<test>' <pkg>` | §4 |
| test listed as `missing` or `SKIP` | a required test was renamed, removed, or skipped | §5 |
| `::warning title=archcheck latency::` | scan over the 250 ms budget | §6 |

## 2. Cross-layer violation (rule IDs)

| Rule | Standard remediation |
|---|---|
| ARCH-L001 upward edge | move the needed code down into the lower unit, or define an interface in the lower unit and implement it above |
| ARCH-L002 peer import | replace the import with the peer's published API, token federation, or an event |
| ARCH-L003 cycle | extract shared types into a lower unit; for test-only cycles move the test into the importing module |
| ARCH-L004 forbidden edge | remove the import; if the rationale no longer holds, change the contract in a reviewed PR |
| ARCH-L005 foundation literal | pass the value in from the caller |
| ARCH-L006 package cycle | move the shared declarations into a package both sides may import, or invert one edge behind an interface |
| ARCH-P001 third-party import | replace it with the standard library or first-party code; a database/system driver needs an approved `drivers[]` record and may only be imported by the adapter package it names ([Dependency Policy §4](../foundation/dependency-policy.md#4-official-driver-exception)) |
| ARCH-P002 manifest requirement | remove the requirement (`go mod tidy` after removing the import), or record it in an approved driver's `closure` at the exact version |
| ARCH-C001 inventory | add/remove the unit in the contract to match `go.work`, run `go test ./devtools/conformance -run TestArchitectureDocs -update` |
| ARCH-X001 expired exception or driver record | remediate, or renew with owner approval, new `reviewBy`, and rationale |
| ARCH-X002 stale exception | delete it (the violation is gone or has changed shape — a changed cycle is reported as a new finding) |

Exceptions are a last resort: one bounded edge, an owner, a rationale, a
tracking issue, and a review date no more than one quarter out.

## 3. Contract errors

The contract decoder is strict: unknown fields, unknown or missing rule IDs,
unowned or wildcard exceptions, and bad dates are errors. A
`stale version` from `P0-ARCH-CONTRACT` means the contract changed without
re-qualifying the gate set: review the change, then update
`phase0.ContractVersion` in the same PR.

## 4. Suspected sandbox escape or secret leak

1. **Contain.** Stop the workflow or CI job; revoke any credential that could
   have been in the environment or output (rotate at the issuer first).
2. **Preserve.** Download the phase0/evidence artifacts; do not paste raw
   output into public issues.
3. **Classify** against the threat model
   (`docs/foundation/phase0/process-threat-model.md` TM1–TM15) and check the
   documented limits: no filesystem/network isolation, no descendant
   termination on Windows, literal-only masking.
4. **Reproduce** as a failing adversarial test next to the existing ones
   (`sec/saferoot_test.go`, `toolchain/sandbox/*_test.go`,
   `sec/mask_stream_test.go`) and add it to `phase0.TestGates`.
5. **Fix** at the narrowest layer, confirm the new test fails before and
   passes after, then purge leaked values from artifacts.
6. Report security issues privately to the maintainers, not in public issues.

## 5. Missing or skipped required test

The gate names tests explicitly so a rename cannot pass silently. Update
`conformance/phase0/phase0.go` `TestGates` in the same PR as the rename, with
reviewer sign-off. A `t.Skip` in a required test is a gate failure on the
platforms where it is required.

## 6. Scan latency

Telemetry: `archcheck -latency-budget 250ms` (CI annotation) and
`archcheck -repeat 20` (p50/p95/allocations). Baseline on Apple M1: full
p50 47.5 ms (`boundary-enforcer.md`). If over budget: check for newly
scanned large trees (missing `testdata`/nested-module boundaries), then use
`-cache` for local runs.

## 7. Monthly audit (`.github/workflows/phase0-audit.yml`)

Automated on the 1st of each month: repeated adversarial suites, 5 min of
`FuzzSafePath`, the Phase 0 gate, and the architecture-doc sync check. Human
checklist for the owner on duty:

- [ ] Review the run; open an issue for any failure.
- [ ] Review newly published path-traversal / symlink / `os.Root` advisories
      (Go release notes, CVE feeds) and add each new pattern as a
      `FuzzSafePath` seed or a case in `TestSafeWorkspace_RejectsHostileNames`.
- [ ] Review exceptions due before next month's audit.
- [ ] Re-run `archcheck -repeat 20` and update the latency baseline if it moved.

## 8. Living ADR sync

- `go test ./conformance` fails when `go.work`, the contract, or the generated
  tables in `docs/foundation/architecture.md` and
  `docs/foundation/phase0/architecture-contract.md` disagree.
- ADR-001 lived in the former `krewire/internal` repository, which is no
  longer available; until maintainers re-home it, the contract and the
  generated tables above are the reference. Any document that embeds
  `<!-- archcontract:layers:begin -->`/`end` markers can be kept in sync with
  `go run ./conformance/cmd/archcheck -root <core> -sync-doc <path-to-document>`.
- `krewire.yaml` was removed (core `34469c6`); package declarations live in
  `go.work` and the contract until the #162 decision says otherwise.
