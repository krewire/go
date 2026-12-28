# Krewire Go Libraries Dependency Policy

Status: normative, contract version 3.0.0. This page is the canonical dependency policy of the Krewire Go
Libraries (`pkg.krewire.com/go/*`, repository [`krewire/go`](https://github.com/krewire/go)). It implements
[krewire/krewire#1](https://github.com/krewire/krewire/issues/1) (standard library and first-party code, controlled
same-layer imports), [krewire/krewire#5](https://github.com/krewire/krewire/issues/5) (narrow official-driver
exception), and the validator contract of [krewire/krewire#2](https://github.com/krewire/krewire/issues/2). The
machine-readable source of truth is `internal/devtools/conformance/architecture.json`; the validator is
`internal/devtools/conformance/archcheck`. Where another document disagrees with this page, this page wins and the
other document is a bug.

---

## 1. Scope and Terms

- **Governed module**: every module listed in `go.work` (a contract unit with `"kind": "core"`). All of its Go files are
  governed: production and test files, every build tag and `GOOS`/`GOARCH` combination, generated files included.
- **Unit**: one Go module, identified by its module path and placed on exactly one layer by the contract. Units in other
  repositories may be declared for documentation (`"source": "documentation"`); they are not governed by this page.
- **First-party**: a package whose import path belongs to a governed unit (`pkg.krewire.com/go/...`).
- **Standard library**: a package shipped in `GOROOT/src` of the Go toolchain in use. `golang.org/x/...` modules are
  *not* the standard library; they are third-party modules for this policy.
- **Third-party**: every other import path, including `golang.org/x/...`, `gopkg.in/...`, and `github.com/...`.

### 1.1 Workspace classification

`go.work` has 18 entries. Every entry is a governed unit; the [Go Module Inventory](../modules/inventory.md) is
generated from `go.work` and is the single source for module and package counts.

| Class | Modules | Contract layer | Notes |
|---|---|---|---|
| Foundation library | `core` | 1 | Ecosystem contracts only (`errors`, `model`, `env`, `log`, `service`, `runner`, `lifecycle`, `plugin`, `version`). |
| Domain libraries | `ai`, `async`, `cache`, `config`, `data`, `infra`, `kiw`, `mcp`, `messaging`, `observability`, `runtime`, `security`, `testing`, `util`, `web` | 2 | Public, independently importable libraries. `kiw` is the `.kiw` template DSL (parser, desugarer, formatter, linter; standard library only); [`krewire/ui`](https://github.com/krewire/ui) and [`krewire/krew`](https://github.com/krewire/krew) consume it. |
| Application runtime | `app` | 3 | Public composite runtime that wires the libraries together (the "App Runtime" of the [README](../../README.md)). |
| Internal tooling | `internal/devtools` | 3 | Repository conformance and toolchain helpers. Go's `internal/` rule keeps it out of the public API: only packages under `pkg.krewire.com/go/` may import it. |

Separately governed code is not part of these classes:

- **`github.com/krewire/ui`** (UI and TUI: `css`, `ts`, `web`, `tui`) is a separate first-party repository. It is declared
  in the contract as a documentation unit on layer 2 so that imports of it resolve, but this policy does not govern its
  code. Governed modules that import it are recorded as exceptions until the maintainers decide how it is classified
  (§4.4).
- **Products and platforms** (`krewire/auth`, `krewire/cloud`, `krewire/dash`, `krewire/course`, `krewire/note`,
  `krewire.com`, `krewire.github.io`), the CLI (`krewire/krew`), and the documentation and registry repository
  (`krewire/krewire`) consume the libraries. No governed module imports them.

### 1.2 Layer ordering

Layers are numbered by the `id` field of `layers[]` in the contract. **A higher layer has a larger `id`; a lower
layer has a smaller `id`.** Layer 0 is the Go standard library. "Upward" means toward a larger `id`, "downward" toward a
smaller `id`, "same layer" means equal `id`. These ids are internal to this repository: the README numbers the whole
ecosystem from the top (1 = user applications, 6 = standard libraries), so the README's "Layer 5 Krewire Libraries"
and "Layer 4 App Runtime" are contract layers 1–2 and 3 here. Unit placement is generated from the contract:

<!-- archcontract:layers:begin -->
Generated from `internal/devtools/conformance/architecture.json` (contract version 3.0.0). Do not edit by hand.

| Layer | Name | Intra-layer policy | Units |
|---|---|---|---|
| 5 | Unified Apex Portals & Workspaces | isolated |  |
| 4 | Application Engines & PaaS | isolated |  |
| 3 | Universal Developer Driver & CLI | acyclic | `app`, `internal/devtools` |
| 2 | Modular Domain Libraries & Adapters | acyclic | `util`, `config`, `data`, `cache`, `web`, `security`, `async`, `messaging`, `observability`, `runtime`, `infra`, `ai`, `mcp`, `testing`, `kiw`, `github.com/krewire/ui` † |
| 1 | Core Foundation & Kernel | acyclic | `core` |
| 0 | Go Standard Library & OS Primitives | acyclic | Go standard library |

† placement taken from documentation; not verified against that repository's source.
<!-- archcontract:layers:end -->

Layers 4 and 5 hold products and platforms (separate repositories); they are `isolated`. Moving a unit to another layer
is an architecture decision that needs its own issue; it is never a way to make a violation disappear.

---

## 2. Rules

A governed module may import exactly three kinds of code:

1. **The Go standard library.** Always allowed.
2. **First-party Krewire Libraries** on the **same or a lower layer**, subject to rules 4–8.
3. **Approved official drivers**, only from the adapter packages named in the driver's record (§4).

Everything else is prohibited. In detail:

| # | Rule | Rule ID |
|---|---|---|
| 1 | **Standard library first.** Standard-library imports are always allowed. | — |
| 2 | **Same-layer interoperability.** A unit may import another unit of the same layer when the complete production-and-test graph stays acyclic (rule 5). This replaces the former categorical same-layer prohibition and the "ranked" kernel ordering, which are obsolete. | — |
| 3 | **Downward dependencies.** A unit may import any unit of a lower layer, subject to forbidden edges (rule 7). | — |
| 4 | **No upward dependencies.** No package imports a package of a higher layer, in production or test code. | `ARCH-L001` |
| 5 | **No cycles.** The unit (module) graph and the package graph are directed acyclic graphs. Direct and indirect cycles are forbidden within one layer and across layers. Test imports count: an external test package that closes a module cycle is a cycle. Same-layer permission never permits a cycle. | `ARCH-L003` (units), `ARCH-L006` (packages of one unit) |
| 6 | **Product/platform peer isolation (unchanged).** Units of an `isolated` layer (products, platforms, portals) never import each other; they collaborate through published APIs, token federation, or events. This is a rule between product repositories, separate from the library rules above. | `ARCH-L002` |
| 7 | **Explicitly forbidden edges.** The contract may forbid specific edges that the layer rules would allow (ownership or package-boundary decisions), each with a rationale. | `ARCH-L004` |
| 8 | **Foundation names no higher unit.** Layer-1 units do not name a higher unit even in string literals (no stringly-typed upward dependency). | `ARCH-L005` |
| 9 | **Third-party imports are prohibited** unless an approved official-driver record covers the imported package *and* the importing package. This applies to test files too. | `ARCH-P001` |
| 10 | **Manifests stay clean.** A governed `go.mod` requires only first-party modules, approved drivers at their exact recorded version, and the recorded transitive closure of those drivers. | `ARCH-P002` |

The standard-library-and-first-party restriction is a restriction on the governed modules. It never implies that a
module may import arbitrary external modules, and it is not relaxed for tests, examples, or build-tagged files.

### 2.1 Dependency matrix

Rows import, columns are imported. "acyclic" means allowed while rule 5 holds.

| Importer \ Imported | L0 stdlib | L1 `core` | L2 libraries | L3 `app`, `internal/devtools` | L4/L5 products, portals | Approved official driver | Any other third-party |
|---|---|---|---|---|---|---|---|
| **L1** `core` | allowed | same layer: acyclic | **forbidden** (upward) | **forbidden** (upward) | **forbidden** (upward) | adapter package only | **forbidden** |
| **L2** libraries | allowed | allowed | same layer: acyclic | **forbidden** (upward) | **forbidden** (upward) | adapter package only | **forbidden** |
| **L3** `app`, `internal/devtools` | allowed | allowed | allowed | same layer: acyclic | **forbidden** (upward) | adapter package only | **forbidden** |
| **L4/L5** products, portals | allowed | allowed | allowed | allowed | **forbidden** between different peers (isolated) | governed by the product's own policy | governed by the product's own policy |

### 2.2 Examples

Allowed:

- `pkg.krewire.com/go/web/server` → `pkg.krewire.com/go/security/http` — same layer (2), and no path leads back from
  `security` to `web`.
- `pkg.krewire.com/go/data` → `pkg.krewire.com/go/core/errors` — downward (2 → 1).
- `pkg.krewire.com/go/internal/devtools/...` → `pkg.krewire.com/go/web/...` — downward (3 → 2).
- `pkg.krewire.com/go/data/db/postgres` → `github.com/jackc/pgx/v5/stdlib` — permitted by the approved record DRV-002,
  and only from that adapter package (a blank import that registers a `database/sql` driver).

Forbidden:

- `pkg.krewire.com/go/core/...` → `pkg.krewire.com/go/data/...` — upward (1 → 2), `ARCH-L001`.
- `pkg.krewire.com/go/web/...` → `pkg.krewire.com/go/app/...` — upward (2 → 3), `ARCH-L001`.
- `security` importing `web` while `web` already imports `security` — a direct same-layer module cycle, `ARCH-L003`,
  even if only a `_test.go` file closes it.
- `pkg.krewire.com/go/web/docs` → `gopkg.in/yaml.v3` — a third-party utility, `ARCH-P001` (a real finding at the time of
  writing, recorded as a transitional exception; see the [Dependency Audit](dependency-audit.md)).
- `pkg.krewire.com/go/runtime/wasm/mount` → `golang.org/x/net/html` — `golang.org/x` is not the standard library,
  `ARCH-P001` (also a recorded transitional exception).
- Importing an approved driver from any package other than its recorded adapter (for example from the `data` root
  package), or importing a module of a driver's transitive closure directly — `ARCH-P001`.
- A product repository importing another product's packages — `ARCH-L002`.

---

## 3. Enforcement

The validator derives layers, units, rules, forbidden edges, driver records, and exceptions from
`internal/devtools/conformance/architecture.json` only; it carries no layer table of its own. It parses every Go file of
every `go.work` module (all build tags, tests included) with the standard library's `go/parser`, resolves import paths
to units by module-path prefix on path-element boundaries, confirms standard-library paths against `GOROOT/src`, and
reads each `go.mod` for `ARCH-P002`. It uses no third-party code.

Run it from the repository root before pushing (the repository has no hosted workflow for it):

```bash
go run ./internal/devtools/conformance/cmd/archcheck                # text; exit 0 clean, 1 violations, 2 usage/contract error
go run ./internal/devtools/conformance/cmd/archcheck -format json   # machine-readable report
go test ./internal/devtools/conformance/...                          # analyzer tests, policy fixtures, and the repository gate
```

Every finding names the file position, the importing package, the imported package (or required module), the rule ID,
and a fix. Each rule has its own wording so an upward dependency, a cycle, and a third-party dependency cannot be
confused:

| Rule ID | Message starts with | Example |
|---|---|---|
| `ARCH-L001` | `upward dependency:` | importer and imported package, both units, and both layers |
| `ARCH-L002` | `peer isolation:` | importer, imported, and both peer units |
| `ARCH-L003` | `module cycle:` | the shortest cycle through the strongly connected units, each hop with the file and import that witnesses it, test hops marked `[test]` |
| `ARCH-L004` | `forbidden edge:` | importer, imported, and the rationale from the contract |
| `ARCH-L005` | `foundation-literal:` | the literal and the package that contains it |
| `ARCH-L006` | `package cycle:` | the shortest package cycle inside one unit, with witnesses |
| `ARCH-P001` | `third-party dependency:` | importer, imported, and why no driver record covers it (none, not approved, expired, wrong package, wrong importer) |
| `ARCH-P002` | `manifest:` | the `go.mod` line, module, version, and direct/indirect |

`TestArchitectureAnalyzer` in `internal/devtools/conformance` runs the same scan as a test, so `go test ./...` in that
module fails on a violation. The table-driven policy fixtures in
`internal/devtools/conformance/archcheck/testdata/policy/` cover every allowed and forbidden case listed above.

---

## 4. Official-Driver Exception

The only third-party code a governed module may contain is a **verified official driver** for a supported external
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
5. **Compatibility**: the Go version the driver requires is at or below the workspace's `go` directive, and it builds with
   `CGO_ENABLED=0`.
6. **Closure**: its complete transitive dependency closure is known and recorded; nothing outside that closure enters the
   build through it.

Anything not verified is written as `unverified — needs maintainer decision` and the record stays `proposed`. The
validator rejects an `approved` record that still contains the word `unverified`.

**Maintainer decision (2026-12-22).** The Krewire maintainers allow the SQLite (`modernc.org/sqlite`), MySQL
(`github.com/go-sql-driver/mysql`), and PostgreSQL (`github.com/jackc/pgx/v5`) drivers as official drivers, scoped to the
`pkg.krewire.com/go/data/*` adapters (today `data/db/sqlite`, `data/db/mysql`, and `data/db/postgres`). For these three
modules the decision settles criterion 1 (provenance); the records keep the verified provenance facts and state
"provenance accepted by maintainer decision 2026-12-22". Criteria 2–6 still apply to every record, and the decision does
not extend to any other module or to importers outside `data/*`.

### 4.2 Scope inside the code

- The driver is imported only by the adapter packages listed in `importers` (for example
  `pkg.krewire.com/go/data/db/postgres`) and their tests, preferably as a blank import that registers a `database/sql`
  driver.
- No driver-specific type crosses the adapter's exported API; general-purpose APIs use standard-library interfaces
  (`database/sql`, `io`, `context`).
- Modules of the driver's closure may appear in `go.mod` but are never imported directly.

### 4.3 Registry

Driver records live in `drivers[]` of `internal/devtools/conformance/architecture.json`. Each record carries the
evidence #862 requires (upstream, owner, version, license, maintenance, compatibility, security posture, transitive
footprint, rationale, maintainer):

| Field | Meaning |
|---|---|
| `id` | `DRV-nnn` |
| `status` | `approved` (permits imports), `proposed` (candidate; permits nothing), `rejected` (does not qualify; kept so it is not re-proposed without new evidence) |
| `module`, `version` | the driver module and the exact version every importing unit must require |
| `packages` | import paths (path-element prefixes) of the driver that may be imported |
| `importers` | the exact first-party packages allowed to import them (the adapter boundary) |
| `integrationTarget` | the external system and integration point, followed by the compatibility evidence (required Go version, `CGO_ENABLED=0`) |
| `canonicalSource`, `owner` | canonical repository (with module-proxy origin and commit) and its verified owner |
| `license` | SPDX identifier, read at the exact version |
| `maintenanceReview`, `securityReview` | activity, releases, archive state; advisories and their resolution |
| `closure` | `module@version` of every module the driver brings into the build (the transitive footprint) |
| `rationale`, `maintainer` | why the system is supported, and who owns the record |
| `reviewedOn`, `reviewBy` | date of the last review and the inclusive date by which it must be renewed |
| `tracking` | the issue that tracks the record |

Lifecycle: a record starts `proposed`; a maintainer approves it by setting `status` to `approved` after every field is
verified. When `reviewBy` passes, the record permits nothing and the validator reports `ARCH-X001`; an approved record
that no listed importer uses is reported as stale (`ARCH-X002`). Current records:

<!-- archcontract:drivers:begin -->
Generated from `internal/devtools/conformance/architecture.json` (contract version 3.0.0). Do not edit by hand.

| ID | Status | Module | Version | Integration target | Permitted importers | Owner | License | Review by | Tracking |
|---|---|---|---|---|---|---|---|---|---|
| DRV-001 | approved | `github.com/go-sql-driver/mysql` | v1.11.0 | MySQL and MariaDB servers through database/sql (driver name "mysql"). Compatibility: upstream go.mod declares go 1.25.0 (workspace go 1.27.3); pure Go, builds with CGO_ENABLED=0; no driver type crosses the adapter API. | `data/db/mysql` | GitHub organization go-sql-driver ("Go SQL Drivers"), a community organization; it is not the MySQL vendor (Oracle). Provenance accepted by maintainer decision 2026-12-22: the Krewire maintainers recognize it as the official MySQL driver for pkg.krewire.com/go/data/*. | MPL-2.0 (LICENSE at tag v1.11.0) | 2027-03-31 | krewire/go#859 |
| DRV-002 | approved | `github.com/jackc/pgx/v5` | v5.14.0 | PostgreSQL servers through database/sql (driver name "pgx"). Compatibility: upstream go.mod declares go 1.25.0 (workspace go 1.27.3); pure Go, builds with CGO_ENABLED=0; no driver type crosses the adapter API. | `data/db/postgres` | GitHub user account jackc (Jack Christensen), an individual maintainer. Listed in the PostgreSQL wiki "List of drivers", which states the list is strictly informational; not published by the PostgreSQL Global Development Group. Provenance accepted by maintainer decision 2026-12-22: the Krewire maintainers recognize it as the official PostgreSQL driver for pkg.krewire.com/go/data/*. | MIT (LICENSE at tag v5.14.0) | 2027-03-31 | krewire/go#859 |
| DRV-003 | approved | `modernc.org/sqlite` | v1.64.0 | SQLite databases through database/sql (driver name "sqlite"). Compatibility: upstream go.mod declares go 1.26.0 (workspace go 1.27.3); pure Go (transpiled SQLite C sources), builds with CGO_ENABLED=0; no driver type crosses the adapter API. | `data/db/sqlite` | GitLab user namespace cznic. A third-party pure-Go port produced by transpiling the SQLite C sources; it is not maintained or published by the SQLite project (sqlite.org). Provenance accepted by maintainer decision 2026-12-22, which supersedes the earlier rejection under the provenance criterion. | BSD-3-Clause (LICENSE at tag v1.64.0) | 2027-03-31 | krewire/go#859 |

Only `approved` records permit imports. The full record (canonical source, maintenance and security review, transitive closure, rationale, maintainer) is in the contract.
<!-- archcontract:drivers:end -->

### 4.4 Other exceptions

`exceptions[]` keeps the owned, expiring exception model for any other rule (for example a time-boxed upward edge during
a migration): one bounded edge, an owner, a rationale, a scope, a `reviewBy` date, and a tracking issue. Expired
exceptions fail (`ARCH-X001`), unused ones fail as stale (`ARCH-X002`). Exceptions are not a way to approve third-party
utilities: a third-party dependency that is not an official driver is removed, not approved.

**Transitional exceptions (pending maintainer confirmation).** The contract currently records violations that exist on
`main` as exceptions with `reviewBy` 2027-03-31, so that the gate keeps failing on *new* violations while these are
remediated. They are a worklist, not an approval:

- third-party utilities still imported by library code (`gopkg.in/yaml.v3`, `golang.org/x/net/html`,
  `golang.org/x/image`, `github.com/tdewolff/minify/v2`, `github.com/chai2010/webp`) and the `go.mod` requirements they
  bring, tracked in [krewire/go#859](https://github.com/krewire/go/issues/859);
- driver closures required by `app` and `security` because the `data` root package registers drivers, tracked in
  [krewire/go#859](https://github.com/krewire/go/issues/859);
- imports of the separate `github.com/krewire/ui` repository from `app`, `security`, and `web`, and the
  `core/version` lifecycle literals that name `app` and `kiw`, which need a maintainer decision, tracked in
  [krewire/go#862](https://github.com/krewire/go/issues/862).

The generated list is in [Architecture Contract](architecture-contract.md); the remediation plan is in the
[Dependency Audit](dependency-audit.md).

---

## 5. Superseded Statements

- "Strict downward-only" and the ranked kernel ordering: replaced by rules 2–5. The contract rejects `"intra": "ranked"`.
- "Sibling domain modules may not import each other": replaced by rule 2 (same-layer imports are allowed while the
  graph stays acyclic).
- "The foundational monorepo is 100% Go Standard Library; drivers and frontend compilers enter through `krewire/hub`"
  (closed issue [#156](https://github.com/krewire/go/issues/156)): `krewire/hub` no longer exists. Official drivers live
  in `pkg.krewire.com/go/data/db/*` under §4, and the frontend compiler plugins were removed without replacement.
- `ARCH-P001` "core imports only the standard library and core units": now "governed units import only the standard
  library, first-party units, and approved official drivers".
- The rejection of `modernc.org/sqlite` (DRV-003, 2026-12-22, provenance criterion) and the pending provenance
  questions on DRV-001 and DRV-002: superseded by the maintainer decision of 2026-12-22 (§4.1); all three records are
  `approved` for their `data/*` adapters.

## 6. Inventory and Audit

The reproducible inventory of every workspace module's dependencies is [Dependency Inventory](dependency-inventory.md)
(generated by `go run ./internal/devtools/conformance/cmd/depinventory`); driver verification, open decisions, and the
remediation plan are in the [Dependency Audit](dependency-audit.md).

## 7. Issue Reconciliation

- [krewire/krewire#1](https://github.com/krewire/krewire/issues/1) and [#2](https://github.com/krewire/krewire/issues/2)
  described a strict stdlib-only rule; [#5](https://github.com/krewire/krewire/issues/5) narrows it with the
  official-driver exception. This page and the validator implement the narrowed policy: the "reject every third-party
  module" requirement of #2 reads "reject every third-party module without an approved driver record".
- [krewire/krewire#3](https://github.com/krewire/krewire/issues/3) tracks the audit and remediation;
  [#4](https://github.com/krewire/krewire/issues/4) was closed as its duplicate. The Go implementation of that audit is
  [krewire/go#859](https://github.com/krewire/go/issues/859).
- [krewire/go#862](https://github.com/krewire/go/issues/862) aligns the contributor guidance with the 18-entry workspace
  and this policy.
