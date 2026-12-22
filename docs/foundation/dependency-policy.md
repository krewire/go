# Dependency Policy (normative)

Status: normative, contract version 2.0.0. This page is the canonical dependency policy of the Krewire Go
Libraries (`pkg.krewire.com/go/*`). It implements
[krewire/krewire#1](https://github.com/krewire/krewire/issues/1) (stdlib + first-party, controlled same-layer imports),
[krewire/krewire#5](https://github.com/krewire/krewire/issues/5) (narrow official-driver exception), and the validator
contract of [krewire/krewire#2](https://github.com/krewire/krewire/issues/2). The machine-readable source of truth is
`devtools/conformance/architecture.json`; the validator is `devtools/conformance/archcheck`. Where another document
disagrees with this page, this page wins and the other document is a bug.

---

## 1. Scope and Terms

- **Governed library**: every module listed in `go.work` (a contract unit with `"kind": "core"`). All of its Go files are
  governed: production and test files, every build tag and `GOOS`/`GOARCH` combination, generated files included.
- **Unit**: one Go module, identified by its module path and placed on exactly one layer by the contract.
- **First-party**: a package whose import path belongs to a contract unit (`pkg.krewire.com/go/...`).
- **Standard library**: a package shipped in `GOROOT/src` of the Go toolchain in use. `golang.org/x/...` modules are
  *not* the standard library; they are third-party modules for this policy.
- **Third-party**: every other import path, including `golang.org/x/...`, `gopkg.in/...`, and `github.com/...`.

### 1.1 Layer ordering

Layers are numbered by the `id` field of `layers[]` in the contract. **A higher layer has a larger `id`; a lower
layer has a smaller `id`.** Layer 0 is the Go standard library. "Upward" means toward a larger `id`, "downward" toward a
smaller `id`, "same layer" means equal `id`. Unit placement is generated from the contract:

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

Layers 4 and 5 hold products and platforms (separate repositories); they are `isolated`. Moving a unit to another layer
is an architecture decision that needs its own issue; it is never a way to make a violation disappear.

---

## 2. Rules

A governed library may import exactly three kinds of code:

1. **The Go standard library.** Always allowed.
2. **First-party Krewire Libraries** on the **same or a lower layer**, subject to rules 4–7.
3. **Approved official drivers**, only from the adapter packages named in the driver's exception record (§4).

Everything else is prohibited. In detail:

| # | Rule | Rule ID |
|---|---|---|
| 1 | **Standard library first.** Standard-library imports are always allowed. | — |
| 2 | **Same-layer interoperability.** A unit may import another unit of the same layer when the result stays acyclic (rules 4 and 5). This replaces the former strict same-layer prohibition and the "ranked" kernel ordering, which are obsolete. | — |
| 3 | **Downward dependencies.** A unit may import any unit of a lower layer, subject to forbidden edges (rule 7). | — |
| 4 | **No upward dependencies.** No package imports a package of a higher layer, in production or test code. | `ARCH-L001` |
| 5 | **No cycles.** The unit (module) graph and the package graph are directed acyclic graphs. Direct and indirect cycles are forbidden within one layer and across layers. Test imports count: an external test package that closes a module cycle is a cycle. Same-layer permission never permits a cycle. | `ARCH-L003` (units), `ARCH-L006` (packages of one unit) |
| 6 | **Product/platform peer isolation (unchanged).** Units of an `isolated` layer (products, platforms, portals) never import each other; they collaborate through published APIs, token federation, or events. | `ARCH-L002` |
| 7 | **Explicitly forbidden edges.** The contract may forbid specific edges that the layer rules would allow (ownership or package-boundary decisions), each with a rationale. | `ARCH-L004` |
| 8 | **Foundation names no higher unit.** Layer-1 units do not name a higher unit even in string literals (no stringly-typed upward dependency). | `ARCH-L005` |
| 9 | **Third-party imports are prohibited** unless an approved official-driver record covers the imported package *and* the importing package. This applies to test files too. | `ARCH-P001` |
| 10 | **Manifests stay clean.** A governed `go.mod` requires only first-party modules, approved drivers at their exact recorded version, and the recorded transitive closure of those drivers. | `ARCH-P002` |

The stdlib-and-first-party restriction is a restriction on the governed libraries. It never implies that a library may
import arbitrary external modules, and it is not relaxed for tests, examples, or build-tagged files.

### 2.1 Dependency matrix

Rows import, columns are imported. "acyclic" means allowed while rule 5 holds.

| Importer \ Imported | L0 stdlib | L1 `core` | L2 libraries | L3 `devtools`, `app` | L4/L5 products, portals | Approved official driver | Any other third-party |
|---|---|---|---|---|---|---|---|
| **L1** `core` | allowed | same layer: acyclic | **forbidden** (upward) | **forbidden** (upward) | **forbidden** (upward) | adapter package only | **forbidden** |
| **L2** libraries | allowed | allowed | same layer: acyclic | **forbidden** (upward) | **forbidden** (upward) | adapter package only | **forbidden** |
| **L3** `devtools`, `app` | allowed | allowed | allowed | same layer: acyclic | **forbidden** (upward) | adapter package only | **forbidden** |
| **L4/L5** products, portals | allowed | allowed | allowed | allowed | **forbidden** between different peers (isolated) | governed by the product's own policy | governed by the product's own policy |

### 2.2 Examples

Allowed:

- `pkg.krewire.com/go/web/server` → `pkg.krewire.com/go/ui/components` — same layer (2), no path back from `ui` to `web`.
- `pkg.krewire.com/go/data/orm` → `pkg.krewire.com/go/core/errors` — downward (2 → 1).
- `pkg.krewire.com/go/devtools/...` → `pkg.krewire.com/go/web/...` — downward (3 → 2).
- `pkg.krewire.com/go/data/postgres` → `github.com/jackc/pgx/v5/stdlib` — permitted by the approved record DRV-002,
  and only from that adapter package (a blank import that registers a `database/sql` driver).

Forbidden (each is a real finding at the time of writing; see the [Dependency Audit](dependency-audit.md)):

- `pkg.krewire.com/go/core/app` → `pkg.krewire.com/go/cloud/service` — upward (1 → 2), `ARCH-L001`.
- `pkg.krewire.com/go/ai/agent/cli` → `pkg.krewire.com/go/mcp/transport` while `mcp/transport` → `ai/agent` — a direct
  same-layer module cycle, `ARCH-L003`.
- `cloud/worker` external test → `api/commerce/whatsapp`, closing `api` → `core` → `cloud` → `api` — a cross-layer cycle
  closed only by a test import, still `ARCH-L003`.
- `pkg.krewire.com/go/web/docs` → `gopkg.in/yaml.v3` — a third-party utility, `ARCH-P001`.
- `pkg.krewire.com/go/security/auth/identity` → `golang.org/x/crypto/pbkdf2` — `golang.org/x` is not the standard
  library, `ARCH-P001` (Go 1.24+ ships `crypto/pbkdf2`).
- Importing an approved driver from any package other than its recorded adapter (for example from `data/orm`), or
  importing a module of a driver's transitive closure directly — `ARCH-P001`.
- A product repository importing another product's packages — `ARCH-L002`.

---

## 3. Enforcement

The validator derives layers, units, rules, forbidden edges, driver records, and exceptions from
`devtools/conformance/architecture.json` only; it carries no layer table of its own. It parses every Go file of every
`go.work` module (all build tags, tests included) with the standard library's `go/parser`, resolves import paths to units
by module-path prefix on path-element boundaries, confirms standard-library paths against `GOROOT/src`, and reads each
`go.mod` for `ARCH-P002`. It uses no third-party code.

Run it locally from the repository root:

```bash
go run ./devtools/conformance/cmd/archcheck                # text; exit 0 clean, 1 violations, 2 usage/contract error
go run ./devtools/conformance/cmd/archcheck -format json   # machine-readable report
go test ./devtools/conformance/...                          # analyzer tests, policy fixtures, and the repository gate
```

Every finding names the file position, the importing package, the imported package (or required module), the rule ID,
and a fix. Each rule has its own wording so an upward dependency, a cycle, and a third-party dependency cannot be
confused:

| Rule ID | Message starts with | Example |
|---|---|---|
| `ARCH-L001` | `upward dependency:` | `core/app/app.go:19:2: ARCH-L001 [error] upward dependency: pkg.krewire.com/go/core/app (unit pkg.krewire.com/go/core, layer 1) imports pkg.krewire.com/go/cloud/service (unit pkg.krewire.com/go/cloud, layer 2)` |
| `ARCH-L002` | `peer isolation:` | importer, imported, and both peer units |
| `ARCH-L003` | `module cycle:` | the shortest cycle through the strongly connected units, each hop with the file and import that witnesses it, test hops marked `[test]` |
| `ARCH-L004` | `forbidden edge:` | importer, imported, and the rationale from the contract |
| `ARCH-L005` | `foundation-literal:` | the literal and the package that contains it |
| `ARCH-L006` | `package cycle:` | the shortest package cycle inside one unit, with witnesses |
| `ARCH-P001` | `third-party dependency:` | importer, imported, and why no driver record covers it (none, not approved, expired, wrong package, wrong importer) |
| `ARCH-P002` | `manifest:` | the `go.mod` line, module, version, and direct/indirect |

CI runs the validator in the `architecture` job of `.github/workflows/ci.yaml` (the `archcheck` step and
`TestArchitectureAnalyzer`), and the `phase0` gate runs the same scan. A violation fails CI. The table-driven policy
fixtures in `devtools/conformance/archcheck/testdata/policy/` cover every allowed and forbidden case listed above.

---

## 4. Official-Driver Exception

The only third-party code a governed library may contain is a **verified official driver** for a supported external
system (a database or comparable server), used only for that integration.

### 4.1 Definition

A module qualifies as an *official driver* only if all of the following are verified from primary sources (the module's
`go.mod` and module-proxy origin, the canonical repository and its owner, the license file at the exact tag):

1. **Provenance**: the canonical upstream owner (organization or project) is the vendor of the external system, or the
   project recognized by that system's maintainers as its Go driver. Popularity, download counts, star counts, a listing
   in an informational directory, or "driver" in the name are not provenance.
2. **Purpose**: it implements the wire protocol or client of that one system; it is not a utility, convenience wrapper,
   ORM, framework, or broad SDK.
3. **Maintenance and security**: the repository is not archived, shows recent activity, and the recorded version has no
   unresolved advisory in the GitHub Advisory Database (or the record states the accepted risk and its expiry).
4. **License** compatible with the repository's MIT license, read from the license file at the exact version.
5. **Closure**: its complete transitive dependency closure is known and recorded; nothing outside that closure enters the
   build through it.

Anything not verified is written as `unverified — needs maintainer decision` and the record stays `proposed`. The
validator rejects an `approved` record that still contains the word `unverified`.

**Maintainer decision (2026-12-22).** The Krewire maintainers allow the SQLite (`modernc.org/sqlite`), MySQL
(`github.com/go-sql-driver/mysql`), and PostgreSQL (`github.com/jackc/pgx/v5`) drivers as official drivers, scoped to the
`pkg.krewire.com/go/data/*` adapters. For these three modules the decision settles criterion 1 (provenance); the records
keep the verified provenance facts and state "provenance accepted by maintainer decision 2026-12-22". Criteria 2–5 still
apply to every record, and the decision does not extend to any other module or to importers outside `data/*`.

### 4.2 Scope inside the code

- The driver is imported only by the adapter packages listed in `importers` (for example `pkg.krewire.com/go/data/postgres`)
  and their tests, preferably as a blank import that registers a `database/sql` driver.
- No driver-specific type crosses the adapter's exported API; general-purpose APIs use standard-library interfaces
  (`database/sql`, `io`, `context`).
- Modules of the driver's closure may appear in `go.mod` but are never imported directly.

### 4.3 Registry

Driver records live in `drivers[]` of `devtools/conformance/architecture.json`:

| Field | Meaning |
|---|---|
| `id` | `DRV-nnn` |
| `status` | `approved` (permits imports), `proposed` (candidate; permits nothing), `rejected` (does not qualify; kept so it is not re-proposed without new evidence) |
| `module`, `version` | the driver module and the exact version every importing unit must require |
| `packages` | import paths (path-element prefixes) of the driver that may be imported |
| `importers` | the exact first-party packages allowed to import them (the adapter boundary) |
| `integrationTarget` | the external system and integration point |
| `canonicalSource`, `owner` | canonical repository (with module-proxy origin and commit) and its verified owner |
| `license` | SPDX identifier, read at the exact version |
| `maintenanceReview`, `securityReview` | activity, releases, archive state; advisories and their resolution |
| `closure` | `module@version` of every module the driver brings into the build |
| `rationale`, `maintainer` | why the system is supported, and who owns the record |
| `reviewedOn`, `reviewBy` | date of the last review and the inclusive date by which it must be renewed |
| `tracking` | the issue that tracks the record |

Lifecycle: a record starts `proposed`; a maintainer approves it by setting `status` to `approved` after every field is
verified. When `reviewBy` passes, the record permits nothing and the validator reports `ARCH-X001`; an approved record
that no listed importer uses is reported as stale (`ARCH-X002`). Current records:

<!-- archcontract:drivers:begin -->
Generated from `devtools/conformance/architecture.json` (contract version 2.0.0). Do not edit by hand.

| ID | Status | Module | Version | Integration target | Permitted importers | Owner | License | Review by | Tracking |
|---|---|---|---|---|---|---|---|---|---|
| DRV-001 | approved | `github.com/go-sql-driver/mysql` | v1.10.1 | MySQL and MariaDB servers through database/sql (driver name "mysql") | `data/mysql` | GitHub organization go-sql-driver ("Go SQL Drivers"), a community organization; it is not the MySQL vendor (Oracle). Provenance accepted by maintainer decision 2026-12-22: the Krewire maintainers recognize it as the official MySQL driver for pkg.krewire.com/go/data/*. | MPL-2.0 (LICENSE at tag v1.10.1) | 2027-03-31 | krewire/go#859 |
| DRV-002 | approved | `github.com/jackc/pgx/v5` | v5.9.2 | PostgreSQL servers through database/sql (driver name "pgx") | `data/postgres` | GitHub user account jackc (Jack Christensen), an individual maintainer. Listed in the PostgreSQL wiki "List of drivers", which states the list is strictly informational; not published by the PostgreSQL Global Development Group. Provenance accepted by maintainer decision 2026-12-22: the Krewire maintainers recognize it as the official PostgreSQL driver for pkg.krewire.com/go/data/*. | MIT (LICENSE at tag v5.9.2) | 2027-03-31 | krewire/go#859 |
| DRV-003 | approved | `modernc.org/sqlite` | v1.36.0 | SQLite databases through database/sql (driver name "sqlite") | `data/sqlite` | GitLab user namespace cznic. A third-party pure-Go port produced by transpiling the SQLite C sources; it is not maintained or published by the SQLite project (sqlite.org). Provenance accepted by maintainer decision 2026-12-22, which supersedes the earlier rejection under the provenance criterion. | BSD-3-Clause (LICENSE at tag v1.36.0) plus SQLITE-LICENSE for the bundled SQLite sources | 2027-03-31 | krewire/go#859 |

Only `approved` records permit imports. The full record (canonical source, maintenance and security review, transitive closure, rationale, maintainer) is in the contract.
<!-- archcontract:drivers:end -->

### 4.4 Other exceptions

`exceptions[]` keeps the existing owned, expiring exception model for any other rule (for example a time-boxed upward
edge during a migration): one bounded edge, an owner, a rationale, a scope, a `reviewBy` date, and a tracking issue.
Expired exceptions fail (`ARCH-X001`), unused ones fail as stale (`ARCH-X002`). Exceptions are not a way to grandfather
third-party utilities: a third-party dependency that is not an official driver is removed, not excepted.

---

## 5. Superseded Statements

- "Strict downward-only" and the ranked kernel ordering: replaced by rules 2–5. The contract rejects `"intra": "ranked"`.
- "The foundational monorepo is 100% Go Standard Library; drivers live in `krewire/hub`" (closed issue
  [#156](https://github.com/krewire/go/issues/156)): not true of the current workspace and superseded by this policy and
  the dependency audit in [#859](https://github.com/krewire/go/issues/859).
- `ARCH-P001` "core imports only the standard library and core units": now "governed units import only the standard
  library, first-party units, and approved official drivers".
- The rejection of `modernc.org/sqlite` (DRV-003, 2026-12-22, provenance criterion) and the pending provenance
  questions on DRV-001 and DRV-002: superseded by the maintainer decision of 2026-12-22 (§4.1); all three records are
  `approved` for their `data/*` adapters.

## 6. Inventory and Audit

The reproducible inventory of every workspace module's dependencies is [Dependency Inventory](dependency-inventory.md)
(generated by `go run ./devtools/conformance/cmd/depinventory`); driver verification, the revalidation of #156, open
decisions, and the remediation plan are in the [Dependency Audit](dependency-audit.md).

## 7. Issue Reconciliation

- [krewire/krewire#1](https://github.com/krewire/krewire/issues/1) and [#2](https://github.com/krewire/krewire/issues/2)
  described a strict stdlib-only rule; [#5](https://github.com/krewire/krewire/issues/5) narrows it with the
  official-driver exception. This page and the validator implement the narrowed policy: the "reject every third-party
  module" requirement of #2 reads "reject every third-party module without an approved driver record".
- [krewire/krewire#3](https://github.com/krewire/krewire/issues/3) tracks the audit and remediation;
  [#4](https://github.com/krewire/krewire/issues/4) was closed as its duplicate. The Go
  implementation of that audit is [krewire/go#859](https://github.com/krewire/go/issues/859).
