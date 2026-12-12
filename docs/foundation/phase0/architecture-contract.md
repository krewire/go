# Phase 0 · Step 02 — Architecture Contract

Status: contract version 1.2.0 (krewire/krewire#161, #166). The canonical,
machine-readable contract is [`conformance/architecture.json`](../../../conformance/architecture.json).
Its semantics are implemented once, in
[`conformance/archcheck`](../../../conformance/archcheck); the analyzer
(#166), the conformance tests, and this page all read the same file.

## 1. Reconciliation

Inputs: ADR-001 §2.3 (private `krewire/internal`, 2026-11-28),
`docs/foundation/architecture.md` §3, `conformance/layering_test.go`, and the
live source at the commits in the [drift baseline](drift-baseline.md) §1.

| Question | ADR-001 | architecture.md (before) | Live code / enforced test | Contract decision |
|---|---|---|---|---|
| Where are `env`, `log`? | not named | Layer 2 (table) | ranked foundation (`foundationRank`) | Layer 1, ranks 2 and 3 — follows the enforced test; open question in baseline §7 |
| Where is `lifecycle`? | Layer 1 | Layer 2 (table) | rank 2 foundation | Layer 1, rank 2 |
| Where is `krew`? | Layer 3 | Layer 3 and 4 | separate repository | Layer 3, unit `github.com/krewire/krew` |
| Core `cloud`/`auth` vs. repositories `krewire/cloud`/`krewire/auth` | Layer 4 (repositories) | Layer 4 | core modules are libraries | keyed by module path: core modules Layer 2, repositories Layer 4 (baseline F5) |
| Third-party code in core | "100% stdlib" | "100% stdlib" | 13 modules import third-party code | rule `ARCH-P001` with one owned, expiring exception per edge |

Units from repositories other than core are marked `"source": "documentation"`:
their layer comes from ADR-001, not from inspecting their source.

## 2. Data format (`krewire.architecture/v1`)

Strict JSON; unknown fields are errors.

| Field | Meaning |
|---|---|
| `schema` | must be `krewire.architecture/v1` |
| `version` | `MAJOR.MINOR.PATCH` of the contract content; bump MINOR for new units/exceptions, MAJOR for rule meaning changes |
| `layers[]` | `id` (0–5), `name`, `intra`: `ranked` (same-layer edges must go to a strictly lower `rank`), `acyclic` (same-layer edges allowed if acyclic), `isolated` (no edges between different same-layer units) |
| `units[]` | `path` (module path or repository prefix; longest prefix wins, on `/` boundaries), `dir` (repository-relative; required for core units), `layer`, `rank` (ranked layers), `kind` (`core`, `adapter`, `library`, `tool`, `platform`, `portal`), `source` (`go.work` or `documentation`) |
| `rules[]` | `id`, `title`, `severity` (`error`/`warning`), `remediation`. Must equal the set implemented by `archcheck` |
| `forbiddenEdges[]` | `from` unit, `to` import prefix, `rationale` |
| `exceptions[]` | `id` (`EXC-nnn`), `rule`, `from` unit, `to` bounded import prefix (no wildcards), `scope` (`prod`/`test`/`all`), `owner`, `rationale`, `reviewBy` (inclusive `YYYY-MM-DD`), `tracking` |

## 3. Rule IDs

IDs are stable: a changed meaning gets a new ID.

| ID | Rule | Checked on |
|---|---|---|
| ARCH-L001 | downward-only: target layer lower, or lower rank in a ranked layer | prod + test imports |
| ARCH-L002 | no edges between different units of an `isolated` layer | prod + test imports |
| ARCH-L003 | the unit graph is acyclic | prod + test imports |
| ARCH-L004 | explicitly forbidden edges | prod + test imports |
| ARCH-L005 | ranked-layer units name no unit at or above them in string literals | string literals |
| ARCH-P001 | `core` units import only the standard library and `core` units (Port & Adapter) | prod + test imports |
| ARCH-C001 | `go.work` modules and contract core units agree, module paths match | `go.work`, `go.mod` |
| ARCH-W001 | no Go files outside workspace modules (warning) | file tree |
| ARCH-X001 | exception past its review date | contract |
| ARCH-X002 | exception that matches nothing (full scans only) | contract |

## 4. Exceptions

An exception suspends one rule for one bounded edge. It needs an owner, a
rationale, a scope, a review-by date, and a tracking reference. Excepted
findings are still printed on every run (severity `excepted`); an expired
exception fails the gate; an exception that no longer matches fails as stale.
Existing violations recorded in the current contract:

<!-- archcontract:exceptions:begin -->
Generated from `conformance/architecture.json` (contract version 1.2.0). Do not edit by hand.

| ID | Rule | From | To | Scope | Owner | Review by | Tracking | Rationale |
|---|---|---|---|---|---|---|---|---|
| EXC-001 | ARCH-P001 | `assets` | `gopkg.in/yaml.v3` | prod | core-maintainers | 2027-03-31 | #159 F1 | YAML decoding has no standard-library equivalent; pre-dates the Port & Adapter rule. |
| EXC-002 | ARCH-P001 | `book` | `gopkg.in/yaml.v3` | prod | core-maintainers | 2027-03-31 | #159 F1 | YAML decoding has no standard-library equivalent; pre-dates the Port & Adapter rule. |
| EXC-003 | ARCH-P001 | `cloud` | `gopkg.in/yaml.v3` | prod | core-maintainers | 2027-03-31 | #159 F1 | YAML decoding has no standard-library equivalent; pre-dates the Port & Adapter rule. |
| EXC-004 | ARCH-P001 | `config` | `gopkg.in/yaml.v3` | prod | core-maintainers | 2027-03-31 | #159 F1 | YAML decoding has no standard-library equivalent; pre-dates the Port & Adapter rule. |
| EXC-005 | ARCH-P001 | `i18n` | `gopkg.in/yaml.v3` | prod | core-maintainers | 2027-03-31 | #159 F1 | YAML decoding has no standard-library equivalent; pre-dates the Port & Adapter rule. |
| EXC-006 | ARCH-P001 | `toolchain` | `gopkg.in/yaml.v3` | prod | core-maintainers | 2027-03-31 | #159 F1 | YAML decoding has no standard-library equivalent; pre-dates the Port & Adapter rule. |
| EXC-007 | ARCH-P001 | `web` | `gopkg.in/yaml.v3` | prod | core-maintainers | 2027-03-31 | #159 F1 | YAML decoding has no standard-library equivalent; pre-dates the Port & Adapter rule. |
| EXC-008 | ARCH-P001 | `workgraph` | `gopkg.in/yaml.v3` | prod | core-maintainers | 2027-03-31 | #159 F1 | YAML decoding has no standard-library equivalent; pre-dates the Port & Adapter rule. |
| EXC-009 | ARCH-P001 | `markdown` | `golang.org/x/net` | prod | core-maintainers | 2027-03-31 | #159 F1 | HTML tokenizer from the Go extended library; no standard-library equivalent. |
| EXC-010 | ARCH-P001 | `runtime` | `golang.org/x/net` | prod | core-maintainers | 2027-03-31 | #159 F1 | HTML tokenizer from the Go extended library; no standard-library equivalent. |
| EXC-011 | ARCH-P001 | `sec` | `golang.org/x/net` | prod | core-maintainers | 2027-03-31 | #159 F1 | HTML tokenizer from the Go extended library; no standard-library equivalent. |
| EXC-012 | ARCH-P001 | `testing` | `golang.org/x/net` | prod | core-maintainers | 2027-03-31 | #159 F1 | HTML tokenizer from the Go extended library; no standard-library equivalent. |
| EXC-013 | ARCH-P001 | `web` | `golang.org/x/net` | prod | core-maintainers | 2027-03-31 | #159 F1 | HTML tokenizer from the Go extended library; no standard-library equivalent. |
| EXC-014 | ARCH-P001 | `storage` | `github.com/krewire/hub` | prod | core-maintainers | 2027-03-31 | #159 F2 | Redis storage driver is wired from core instead of implemented in hub against a core port. |
| EXC-015 | ARCH-P001 | `orm` | `github.com/krewire/hub` | test | core-maintainers | 2027-03-31 | #159 F2 | ORM tests exercise real hub drivers; belongs in hub conformance tests. |
| EXC-016 | ARCH-P001 | `web` | `github.com/krewire/ui` | all | core-maintainers | 2027-03-31 | #159 F2 | web renders .kiw through ui/core and ui/kiw; requires relative replace directives (#832). |
| EXC-017 | ARCH-P001 | `runtime` | `github.com/krewire/ui` | test | core-maintainers | 2027-03-31 | #159 F2 | runtime tests render ui components. |
| EXC-018 | ARCH-P001 | `web` | `github.com/tdewolff/minify` | prod | core-maintainers | 2027-03-31 | #159 F1 | SSG asset minification. |
| EXC-019 | ARCH-P001 | `web` | `github.com/disintegration/imaging` | prod | core-maintainers | 2027-03-31 | #159 F1 | SSG image pipeline. |
| EXC-020 | ARCH-P001 | `web` | `github.com/chai2010/webp` | prod | core-maintainers | 2027-03-31 | #159 F1 | WebP encoder, compiled only under the cgo build tag. |
| EXC-021 | ARCH-L004 | `web` | `github.com/krewire/krewire/cloud` | all | core-maintainers | 2027-03-31 | #159 F3 | web/gateway (and its tests) use the cloud service registry for upstream discovery. |
| EXC-022 | ARCH-L003 | `runtime` | `github.com/krewire/krewire/web` | test | core-maintainers | 2027-03-31 | #166 analyzer finding | runtime/conformance tests import web while web imports runtime, forming a module cycle through test code; move the test to web or a separate module. |
<!-- archcontract:exceptions:end -->

## 5. Layers

<!-- archcontract:layers:begin -->
Generated from `conformance/architecture.json` (contract version 1.2.0). Do not edit by hand.

| Layer | Name | Intra-layer policy | Units |
|---|---|---|---|
| 5 | Unified Apex Portals & Workspaces | isolated | `github.com/krewire/dash` † |
| 4 | Application Engines & PaaS | isolated | `github.com/krewire/cloud` †, `github.com/krewire/auth` † |
| 3 | Universal Developer Driver & CLI | acyclic | `github.com/krewire/krew` † |
| 2 | Modular Domain Libraries & Adapters | acyclic | `apicontract`, `app`, `assets`, `auth`, `book`, `cache`, `cloud`, `collab`, `commerce`, `config`, `conformance`, `file`, `fs`, `functional`, `i18n`, `mail`, `markdown`, `observe`, `orm`, `resilience`, `router`, `runtime`, `sec`, `storage`, `templates`, `testing`, `toolchain`, `validation`, `web`, `workgraph`, `github.com/krewire/hub` †, `github.com/krewire/ui` †, `github.com/krewire/tui` †, `github.com/krewire/agent` † |
| 1 | Core Foundation & Kernel | ranked | `errs` (rank 0), `model` (rank 1), `version` (rank 1), `env` (rank 2), `lifecycle` (rank 2), `log` (rank 3) |
| 0 | Go Standard Library & OS Primitives | acyclic | Go standard library |

† placement taken from documentation; not verified against that repository's source.
<!-- archcontract:layers:end -->

## 6. Changing the contract

1. Edit `conformance/architecture.json` and bump `version`.
2. Run `go test ./conformance -run TestArchitectureDocs -update` to regenerate
   the tables here and in `architecture.md`.
3. Run `go run ./conformance/cmd/archcheck` (#166) and the module gates.
ADR-001 lives in the private `krewire/internal` repository; its §2.3 table
should be regenerated from the same contract when it is next revised.
