# Workload Conformance & Qualification Evidence

Workload maturity labels in the [maturity matrix](./maturity-matrix.md) are backed by an executable, end-to-end conformance harness, not by declarations. The harness lives in [`devtools/conformance/workload`](../../devtools/conformance/workload) (tracked by krewire/krewire#141).

---

## 1. What a fixture proves

Every workload has one maintained fixture under [`devtools/conformance/workload/testdata/<workload>`](../../devtools/conformance/workload/testdata). For each one, the harness:

| Step | Gate ID suffix | What is checked |
|---|---|---|
| Scaffold | `scaffold` | Renders the real starter template (`templates/init/{static,book,app,cli}` or the pre-init `templates/new/bootstrap`) into a **clean temporary directory** and adds the fixture's developer code and zero-configuration conventions battery keys. |
| Resolve | `resolve` | `go mod tidy` against this checkout (`replace` to the repo root), so the fixture builds the code under test, not a published release. |
| Static analysis | `vet` | `go vet ./...` on the scaffolded project. |
| Build | `build` | `CGO_ENABLED=0 go build -trimpath`; the binary's SHA-256 is recorded. |
| Validate config | `validate` | `fixture check` loads zero-configuration conventions through the framework. |
| Compile / run | `compile`, `state`, `run`, `reproducible` | Workload-specific: SSG output, book output, infra state round-trip, CLI command and bit-for-bit reproducible rebuild. |
| Infra lifecycle | `plan`, `apply`, `drift` | `cloud/infra` engine with the `localfile` provider: deterministic plan, approval-gated apply (unapproved apply must be refused), no-op re-plan, drift classification without mutation, reconcile to in-sync. |
| Start | `start` | Process starts and prints `READY`. |
| Representative behaviour | `probe.*` | HTTP probes (pages, APIs, proxying, health), worker job processing and retry, provider lifecycle. |
| Graceful shutdown | `shutdown` | `SIGINT` → exit 0 and `STOPPED` within 15 s. |
| Diagnostics | `diagnose.*` | A common invalid configuration or missing dependency must fail with a specific diagnostic. |

Fixtures only drive the framework and print `READY`/`STOPPED` markers; every assertion lives in the harness. A failed required gate blocks every later gate of that workload (recorded as `BLOCKED`), except behavioural probes, which never block shutdown and diagnostics.

**No fake passes.** A lifecycle step that core cannot exercise is recorded as an *exclusion* with a reason and the issue that owns it, and the workload is reported `partial` (never `passed`). A workload with no gates is `failed`.

---

## 2. Running it

```bash
# On request (the module suites skip it); fails on regressions only.
KREWIRE_CONFORMANCE_E2E=1 go test ./devtools/conformance/workload/

# Restrict and keep the evidence.
KREWIRE_CONFORMANCE_WORKLOADS=site,book KREWIRE_CONFORMANCE_OUT=out go test ./devtools/conformance/workload/

# Release qualification runner: writes out/report.json and out/summary.md.
go run ./devtools/conformance/cmd/qualify -out out           # regression gate
go run ./devtools/conformance/cmd/qualify -out out -strict   # also requires every gate to pass
go run ./devtools/conformance/cmd/qualify -update-baseline   # deliberately raise the floor
```

Fixtures run in parallel (`min(4, NumCPU)`) with a per-workload timeout (default 5 minutes). A warm run of all eight takes roughly 10–20 seconds. CI ran it in the Workload Conformance workflow [`.github/workflows/conformance.yml`](https://github.com/krewire/go/blob/3d25334af35dd3e244b564997aa0bf0e57ab6325/.github/workflows/conformance.yml), which uploaded the evidence as a build artifact and could be called by the release pipeline with `strict: true`; that workflow was removed in 76cc2b64 when the repository moved to the standard workflow set, so re-homing this gate is tracked in krewire/go#857.

The harness lived in `internal/conformance` outside every `go.work` module, so no gate compiled it after the multi-module restructure (b5f953d3). It now belongs to the `devtools` module (`devtools/conformance/workload`, runner `devtools/conformance/cmd/qualify`), resolves every workspace module from `go.work`, and is built and vetted with that module. Its fixtures still predate the restructure: `site` and `book` render the removed `templates/init/static` and `templates/init/book` starters, `cli` imports the retired `github.com/krewire/go` root package, and `app`/`service` fail `validate` because the `init/app` and `new/bootstrap` starters no longer ship the `krewire.yaml` they had before the restructure. Until they are refreshed the end-to-end run reports these as regressions against `baseline.json`, which is why the module suites do not run it by default.

---

## 3. Evidence format

`report.json` (`api_version: conformance.krewire.dev/v1`, `kind: QualificationReport`) records:

- `commit`, `dirty`, `module`, `version`, `toolchain` (Go version, GOOS/GOARCH, `CGO_ENABLED`), `started_at`, `duration_ms`;
- per workload: `declared_maturity` (parsed from the matrix), `evidenced_maturity`, `status`, `end_to_end`, `gates`, `artifacts` (path, SHA-256, size), `exclusions`, `findings`;
- `ai_workflow`: the integrated AI-native workflow qualification, reported **separately**;
- `workload_qualification` and the combined `release_readiness` verdict.

Each gate is a [`model.VerificationEvidence`](../../core/model/evidence.go) (ID, type, command, status, exit code, bounded output, duration, and an evidence hash bound to the commit), evaluated with `model.EvaluateTaskVerification`. The gates therefore drop directly into the AI-native toolchain `EvidenceReport.verification.gates` defined by #131/#140 without conversion.

### Integration points

- **AI-native workflow (#131/#140).** The harness runs the deterministic reference engine (`toolchain/fakeengine`) through `workflow.Run` — the entrypoint `krew` uses — in-process and over the stdio adapter protocol, with real `gofmt`/`go test` gates and no LLM credentials, and attaches the verified run's `EvidenceReport` as `ai_workflow.evidence_report`. Failure injection is part of the gate set: an engine that claims a failed test gate passed must end `verification_failed` with the claim stripped, and a denied plan approval must end `denied` with nothing executed or written. `ai_workflow` is tracked in `baseline.json` like a workload, so a regression there fails the gate.
- **Workload list and probes (#139).** The harness keeps no workload list of its own: `Workloads` is derived from `observe.Workloads` (reports follow that order) and the HTTP probe paths come from `observe.ProfileFor`.

---

## 4. Regression gate

[`devtools/conformance/workload/baseline.json`](../../devtools/conformance/workload/baseline.json) is the committed floor: for each workload, its status and the gate IDs that passed. The gate fails when a workload's status drops or a baseline gate stops passing. Newly passing gates are reported as improvements; raising the baseline is a deliberate, reviewed change (`-update-baseline`).

Known failing gates stay visible in the report. They are not hidden and do not count as passes.

---

## 5. Objective promotion criteria

| Level | Evidence required |
|---|---|
| `Unsupported` | Explicitly out of scope; no fixture is maintained. |
| `Planned` | Specified in an ADR or roadmap; no fixture, or every lifecycle step is excluded. |
| `Experimental` | Fixture exists and scaffold, resolve, vet, build, and validate pass; lifecycle exclusions or failing probes are allowed but listed. |
| `Usable` | `status: passed` and `end_to_end: true` on `main`: every gate, including startup, probes, graceful shutdown, and diagnostics, passes with no exclusions, and the gates are in the baseline. |
| `Stable` | `Usable`, plus gates this harness does not yet produce: cross-module compatibility (#133), a reproducible benchmark baseline, verified production use, and `strict` qualification on two consecutive releases. |

The harness reports `evidenced_maturity` as the highest level its evidence supports, capped at `Usable`. Any declared level above that is listed as a finding.

### Coverage

No coverage percentage is claimed. A coverage threshold becomes a promotion criterion only after CI enforces it.

---

## 6. Starter fixtures

Application starters have their own fixture in [`conformance/starter`](../../devtools/conformance/starter) (krewire/krewire#853). It answers one question: does a project generated from the **committed** sources work for somebody who clones it?

| Gate | What is checked |
|---|---|
| `store.export` | `git archive HEAD` of `krewire`, `ui` and `hub`. Files that exist only in a working tree are not there. |
| `store.scaffold`, `store.secrets` | Renders `templates/new/store` from the export; nothing looks like a credential and sample values are placeholders. |
| `store.ignore` | Every ignore pattern is anchored and none matches a file or directory of the project, as decided by `git check-ignore`. |
| `store.resolve`, `store.clone` | `go mod tidy` against the export, commit to a fresh repository, clone it and compare the file lists. |
| `store.build`, `store.artifacts` | `CGO_ENABLED=0 go build -trimpath` in the clone with module downloads off. The output directory must exist and hold no empty file. |
| `store.format`, `store.vet`, `store.test` | The quality gates of the generated project. |
| `store.start`, `store.probe.*`, `store.shutdown` | Runs the binary: home page, product page, reserved subdomain, unknown host, staff roles, checkout, settlement and a clean stop. |

The settlement probes send a forged notification, a signed one the provider does not confirm, a return-page visit with `?status=success` and a staff request for `paid`. All of them must leave the order unpaid. Ten concurrent notifications after the provider confirms must settle it exactly once.

```bash
KREWIRE_CONFORMANCE_OUT=out go test -v ./conformance/starter
```

The report is `out/store-starter.json` (`kind: StarterQualificationReport`): the commit of each source and whether its working tree was dirty, the toolchain, every gate as `model.VerificationEvidence` with its failure reason, and the size and SHA-256 of each artifact. CI uploads it with the conformance evidence. A release candidate is verified when `verified` is true and `sources.krewire.commit` is the candidate's commit.

Only the resolve step may use the network, and only for third-party modules missing from the module cache. Commit before you run the fixture: uncommitted changes are reported as `dirty` and are not tested. It is skipped with `-short` and outside a git checkout.
