# Phase 0 · Step 02 — Architecture Contract

Status: contract version 2.0.0 (krewire/krewire#161, #166; dependency policy krewire/krewire#1, #2, #5). The canonical,
machine-readable contract is `devtools/conformance/architecture.json`. Its semantics are implemented once, in
`devtools/conformance/archcheck`; the analyzer (#166), the conformance tests, and this page all read the same file.
The normative policy the contract encodes is the [Dependency Policy](../dependency-policy.md).

Contract 2.0.0 (2026-12-22) replaced strict same-layer ordering with same-layer imports that must stay acyclic,
retired the `ranked` intra-layer policy and `rank` field, added the package-cycle rule `ARCH-L006`, the manifest rule
`ARCH-P002`, and the official-driver registry `drivers[]`. Section 1 below is the historical 1.x reconciliation.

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
| `layers[]` | `id` (0–5; a larger `id` is a higher layer), `name`, `intra`: `acyclic` (same-layer edges allowed if the graph stays acyclic) or `isolated` (no edges between different same-layer units). `ranked` is obsolete and rejected |
| `units[]` | `path` (module path or repository prefix; longest prefix wins, on `/` boundaries), `dir` (repository-relative; required for core units), `layer`, `kind` (`core`, `adapter`, `library`, `tool`, `platform`, `portal`), `source` (`go.work` or `documentation`) |
| `rules[]` | `id`, `title`, `severity` (`error`/`warning`), `remediation`. Must equal the set implemented by `archcheck` |
| `forbiddenEdges[]` | `from` unit, `to` import prefix, `rationale` |
| `drivers[]` | official-driver registry: `id` (`DRV-nnn`), `status` (`approved`/`proposed`/`rejected`), `module`, exact `version`, `packages`, `importers`, `integrationTarget`, `canonicalSource`, `owner`, `license`, `maintenanceReview`, `securityReview`, `closure` (`module@version`), `rationale`, `maintainer`, `reviewedOn`, `reviewBy`, `tracking`; see [Dependency Policy §4](../dependency-policy.md#4-official-driver-exception) |
| `exceptions[]` | `id` (`EXC-nnn`), `rule`, `from` unit, `to` bounded import prefix (no wildcards), `scope` (`prod`/`test`/`all`), `owner`, `rationale`, `reviewBy` (inclusive `YYYY-MM-DD`), `tracking` |

## 3. Rule IDs

IDs are stable: a changed meaning gets a new ID.

| ID | Rule | Checked on |
|---|---|---|
| ARCH-L001 | no upward dependencies: the target layer is the same or lower | prod + test imports |
| ARCH-L002 | no edges between different units of an `isolated` layer | prod + test imports |
| ARCH-L003 | the unit graph is acyclic (direct and indirect, same-layer and cross-layer) | prod + test imports |
| ARCH-L004 | explicitly forbidden edges | prod + test imports |
| ARCH-L005 | foundation-layer (Layer 1) units name no higher unit in string literals | string literals |
| ARCH-L006 | the package graph inside each unit is acyclic | prod + test imports |
| ARCH-P001 | governed units import only the standard library, first-party units, and approved official drivers (from the recorded adapter packages) | prod + test imports |
| ARCH-P002 | governed `go.mod` files require only first-party modules, approved drivers at their exact version, and their recorded closure | `go.mod` |
| ARCH-C001 | `go.work` modules and contract core units agree, module paths match | `go.work`, `go.mod` |
| ARCH-W001 | no Go files outside workspace modules (warning) | file tree |
| ARCH-X001 | exception or approved driver record past its review date | contract |
| ARCH-X002 | exception that matches nothing, or approved driver record no importer uses (full scans only) | contract |

## 4. Exceptions

An exception suspends one rule for one bounded edge. It needs an owner, a
rationale, a scope, a review-by date, and a tracking reference. Excepted
findings are still printed on every run (severity `excepted`); an expired
exception fails the gate; an exception that no longer matches fails as stale.
Existing violations recorded in the current contract:

<!-- archcontract:exceptions:begin -->
Generated from `devtools/conformance/architecture.json` (contract version 2.0.0). Do not edit by hand.

| ID | Rule | From | To | Scope | Owner | Review by | Tracking | Rationale |
|---|---|---|---|---|---|---|---|---|
<!-- archcontract:exceptions:end -->

## 5. Layers

<!-- archcontract:layers:begin -->
Generated from `devtools/conformance/architecture.json` (contract version 2.0.0). Do not edit by hand.

| Layer | Name | Intra-layer policy | Units |
|---|---|---|---|
| 5 | Unified Apex Portals & Workspaces | isolated |  |
| 4 | Application Engines & PaaS | isolated |  |
| 3 | Universal Developer Driver & CLI | acyclic | `devtools`, `app` |
| 2 | Modular Domain Libraries & Adapters | acyclic | `api`, `data`, `security`, `messaging`, `observability`, `async`, `runtime`, `web`, `ui`, `tui`, `cloud`, `ai`, `mcp`, `testing` |
| 1 | Core Foundation & Kernel | acyclic | `core` |
| 0 | Go Standard Library & OS Primitives | acyclic | Go standard library |

† placement taken from documentation; not verified against that repository's source.
<!-- archcontract:layers:end -->

## 6. Changing the contract

1. Edit `devtools/conformance/architecture.json` and bump `version`.
2. Run `go test ./devtools/conformance -run TestArchitectureDocs -update` to regenerate
   the tables here, in `architecture.md`, and in `dependency-policy.md`.
3. Run `go run ./devtools/conformance/cmd/archcheck` (#166) and the module gates.
ADR-001 lives in the private `krewire/internal` repository; its §2.3 table
should be regenerated from the same contract when it is next revised.
