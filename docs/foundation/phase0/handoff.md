# Phase 0 · Step 08 — Conformance Gate and Handoff

Status: gate implemented (krewire/krewire#167); handoff pending maintainer
sign-off. Complements the workload qualification report of #141
(`.github/workflows/conformance.yml`, `internal/conformance`), which remains
separate evidence about the eight workloads.

## Run

```bash
go run ./conformance/cmd/phase0 [-out phase0-report.json]
```

CI runs the same command in the `phase0` job of `.github/workflows/ci.yaml`
(required by `ci-ok`) and uploads the JSON report. No LLM provider or model
credential is used: component tests run under the sandbox's allowlisted
environment. `krew conformance phase0` should call `phase0.Run`; that wiring
belongs to the krew repository and is not part of this change.

## Gates

| ID | Checks | Implementation reused |
|---|---|---|
| P0-ARCH-CONTRACT | contract parses strictly, version equals the qualified gate-set version (`phase0.ContractVersion`), inventory matches `go.work` | `archcheck.LoadContract`, `CheckInventory` |
| P0-AST | full analyzer scan, no blocking finding | `archcheck.Scan` |
| P0-MANIFEST | `krewire.workspace.yaml` rejects unknown fields, unsupported versions, unnamed workloads | `workgraph` `TestManifestErrors` |
| P0-SAFEROOT | traversal, symlink escape, atomic write, typed errors, swap race; workflow apply path confined | `sec`, `toolchain/workflow` tests |
| P0-PROCESS | no inherited sentinels, timeout/cancel, bounded output, confined dir, no shell, start/stop, grandchild cleanup (Unix) | `toolchain/sandbox`, `toolchain/workflow` tests |
| P0-SECRETS | masker boundaries/overlap/long stream/partial secret, reference resolution, every-sink masking, no value in evidence | `sec`, `toolchain/sandbox`, `toolchain/workflow` tests |

Each component gate names its tests explicitly and parses `go test -v`
verdicts: a test that is missing (renamed, not run), skipped, or failing fails
the gate. On non-Unix platforms the grandchild test is not required, and the
report's `platform` field records which gate set ran.

## Report and certification

`krewire.phase0.report/v1` records commit, dirty flag, contract and gate-set
versions, platform, and per gate: ID, status, exit code, duration, redacted
and bounded output, and an evidence hash bound to the commit
(`model.VerificationEvidence`). `Passed` follows
`model.EvaluateTaskVerification` (every required gate PASSED). A certificate
(SHA-256 over schema, commit, contract version, platform, and gate evidence
hashes) is emitted only if all gates passed **and** the commit is a full SHA
**and** the working tree is clean.

`conformance/phase0/phase0_test.go` injects: a failing redaction test, a
missing symlink-escape test, a skipped sentinel test, a skipped grandchild
test on Unix, an accepted malformed manifest, an unavailable runner, a
forbidden dependency (exception removed from the contract), a stale contract
version, and a malformed contract — each fails closed without certification.
The component tests themselves were checked to fail when their protection is
removed (see the step documents).

## Verified commit

| Field | Value |
|---|---|
| Commit | `af0a018a99ae6d39ad0dd097deccdf8f63116ca0` (branch `fino-p0`) |
| Platform | darwin/arm64, Apple M1, Go 1.27.4 |
| Result | 6/6 required gates PASSED, certified `e896209514e0f67a97040574f875c4f9f2a6b5cdc240dcf2b13c347fcaa585eb` |
| Durations (warm build cache) | ARCH-CONTRACT 1 ms, AST 43 ms, MANIFEST 0.4 s, SAFEROOT 2.5 s, PROCESS 5.8 s, SECRETS 1.9 s |

Not yet verified: a Linux CI run of the `phase0` job (equivalence of local and
CI outcomes is designed — same command, same gate set on Unix — but has not
been observed), and Windows.

## Limitations carried into Phase 1

- 22 contract exceptions (`architecture-contract.md` §4), all owned by core
  maintainers, review-by 2027-03-31; expired ones fail P0-AST.
- #162 is **undecided**; P0-MANIFEST covers only the workspace manifest that
  exists under every option.
- Process containment is not an OS sandbox (no filesystem or network
  isolation; Windows does not terminate descendants) — `process-sandbox.md`.
- Masking is literal; transformed secrets are not detected — `secret-hygiene.md`.
- `internal/conformance` is outside the workspace (ARCH-W001 warning).
- Unmigrated launch sites are listed with owners in `process-sandbox.md`.
- One unreproduced failure of `toolchain/sandbox` was observed during a
  parallel module-gate run; the grandchild-test deadline was widened
  (`fdf77d7`). Watch for recurrence.
