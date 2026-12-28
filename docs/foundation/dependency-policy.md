# Krewire Go Libraries Dependency Policy

> Normative dependency policy for the Krewire Go Libraries (`pkg.krewire.com/go/*`, repository
> [`krewire/go`](https://github.com/krewire/go)). Where another document disagrees with this page, this page wins.

## 1. Layers

Every entry of `go.work` (18 modules) is governed by this policy and sits on exactly one layer. A **larger number is a
higher layer**; "upward" means toward a larger number. Layer 0 is the Go standard library (`golang.org/x/...` is not part
of it).

| Layer | Modules | May import |
| :--- | :--- | :--- |
| **3** | `app` (application runtime), `internal/devtools` (internal tooling, not public API) | Layers 0–2, and Layer 3 while acyclic |
| **2** | `ai`, `async`, `cache`, `config`, `data`, `infra`, `kiw`, `mcp`, `messaging`, `observability`, `runtime`, `security`, `testing`, `util`, `web` | Layers 0–1, and Layer 2 while acyclic |
| **1** | `core` | Layer 0, and Layer 1 while acyclic |
| **0** | Go standard library | — |

`kiw` is the `.kiw` template DSL (standard library only); [`krewire/ui`](https://github.com/krewire/ui) and
[`krewire/krew`](https://github.com/krewire/krew) consume it. The [Go Module Inventory](../modules/inventory.md) lists
every entry with its class.

**Separately governed code.** UI and TUI packages (`github.com/krewire/ui/{css,ts,web,tui}`) are owned by the standalone
[`krewire/ui`](https://github.com/krewire/ui) repository and follow that repository's rules. They are first-party code
that Layer 2 and Layer 3 modules may import; `krewire/ui` itself imports only `core` and `kiw`, so it sits beside the
Layer 2 libraries and the same no-cycle rule applies across both repositories. Products and platforms
(`krewire/auth`, `krewire/cloud`, `krewire/dash`, `krewire/course`, `krewire/note`, `krewire.com`, `krewire.github.io`) and the CLI
(`krewire/krew`) consume the libraries; no governed module imports them.

Moving a module to another layer is an architecture decision with its own issue, never a way to make a violation
disappear.

## 2. Rules

A governed package may import **only**:

1. **The Go standard library.**
2. **First-party Krewire Libraries on the same or a lower layer.** Same-layer imports are allowed only while the complete
   production-and-test dependency graph stays acyclic.
3. **Approved official drivers**, only from the adapter package named in the driver's record (§3).

Prohibited, in production and test code, for every build tag:

- **Upward imports**: importing a package of a higher layer (for example `core` → `data`, or `web` → `app`).
- **Cycles**: any direct or indirect cycle between modules or packages, within one layer or across layers, including
  cycles closed only by `_test.go` imports. Same-layer permission never permits a cycle.
- **Unapproved third-party code**: utilities, convenience wrappers, ORMs, frameworks, broad SDKs, and `golang.org/x/...`
  modules, unless covered by an approved driver record.

**Current state (2026-12-28):** no governed module imports third-party code other than the three approved drivers
DRV-001 to DRV-003 (§3). The last other third-party imports were replaced by first-party code in December 2026; the
[Dependency Audit](dependency-audit.md#3-replaced-third-party-dependencies) records each replacement.

**Product/platform peer isolation** is a separate rule between product repositories (Layers 4–5): peers never import each
other and collaborate through published APIs, token federation, or events. It does not restrict same-layer imports
between libraries.

Examples: `web/server` → `security/http` is allowed (same layer, no path back from `security` to `web`);
`data` → `core/errors` is allowed (downward); `security` importing `web` while `web` imports `security` is a forbidden
cycle, even if only a test closes it.

## 3. Official-Driver Exception

A **verified official driver** is a Go module whose canonical upstream is the vendor of the external system or the
project the Krewire maintainers recognize as its Go driver, verified from the module proxy origin, repository owner, and
license file at the exact version (never by popularity or name). It implements one system's protocol; it is not a
utility, wrapper, ORM, or SDK.

Scope: the driver is imported only by its adapter package (a blank `database/sql` registration import) and that
package's tests. No driver type crosses the adapter API; general-purpose APIs use standard-library interfaces. Modules of
the driver's transitive footprint may appear in `go.mod` but are never imported directly.

**Maintainer decision (2026-12-22):** the MySQL, PostgreSQL, and SQLite drivers below are approved as official drivers,
scoped to the `pkg.krewire.com/go/data/*` adapters. The decision does not extend to any other module or importer. Each
record is re-reviewed by **2027-03-31** (tracking [krewire/go#859](https://github.com/krewire/go/issues/859)); the
facts below were verified on 2026-12-28.

### DRV-001 — MySQL

| Field | Record |
| :--- | :--- |
| Module, version | `github.com/go-sql-driver/mysql` v1.11.0 |
| Adapter package | `pkg.krewire.com/go/data/db/mysql` (imports `github.com/go-sql-driver/mysql`) |
| Upstream | https://github.com/go-sql-driver/mysql — module proxy origin tag v1.11.0, commit `059c148ad1dba66df62c0d4723736ad21f707f3c` |
| Owner | GitHub organization `go-sql-driver` (community organization, not Oracle); recognized by the maintainer decision of 2026-12-22 |
| License | MPL-2.0 (LICENSE at v1.11.0) |
| Maintenance | Active, not archived; v1.11.0 (2026-11-27) is the latest release |
| Compatibility | Upstream `go 1.25.0` (workspace `go 1.27.3`); pure Go, builds with `CGO_ENABLED=0`; driver name `mysql` via `database/sql` |
| Security posture | GitHub Advisory Database: no advisory for this module (2026-12-28); no govulncheck run recorded |
| Transitive footprint | `filippo.io/edwards25519` v1.2.0 |
| Rationale | MySQL and MariaDB support for `data`; blank import registers the `database/sql` driver |
| Maintainer | Krewire maintainers (decision 2026-12-22) |

### DRV-002 — PostgreSQL

| Field | Record |
| :--- | :--- |
| Module, version | `github.com/jackc/pgx/v5` v5.14.0 |
| Adapter package | `pkg.krewire.com/go/data/db/postgres` (imports `github.com/jackc/pgx/v5/stdlib`) |
| Upstream | https://github.com/jackc/pgx — module proxy origin tag v5.14.0, commit `7847462b0ad64788bdc0bf94855645dbc4b4177f` |
| Owner | GitHub user `jackc` (Jack Christensen), individual maintainer; listed in the PostgreSQL wiki driver list (informational); recognized by the maintainer decision of 2026-12-22 |
| License | MIT (LICENSE at v5.14.0) |
| Maintenance | Active, not archived; latest release v5.14.1 (2026-12-26), workspace pins v5.14.0 |
| Compatibility | Upstream `go 1.25.0` (workspace `go 1.27.3`); pure Go, builds with `CGO_ENABLED=0`; driver name `pgx` via `database/sql` |
| Security posture | GitHub Advisory Database (2026-12-28): v5.14.0 is outside every affected range (latest fixes GHSA-xgrm-4fwx-7qm8 and GHSA-9jj7-4m8r-rfcm in 5.9.0, GHSA-j88v-2chj-qfwx in 5.9.2); no govulncheck run recorded |
| Transitive footprint | `github.com/jackc/pgpassfile` v1.0.0, `github.com/jackc/pgservicefile` v0.0.0-20240606120523-5a60cdf6a761, `github.com/jackc/puddle/v2` v2.2.4, `golang.org/x/sync` v0.25.0, `golang.org/x/text` v0.45.0 |
| Rationale | PostgreSQL support for `data`; blank import of `pgx/v5/stdlib` registers the `database/sql` driver |
| Maintainer | Krewire maintainers (decision 2026-12-22) |

### DRV-003 — SQLite

| Field | Record |
| :--- | :--- |
| Module, version | `modernc.org/sqlite` v1.64.0 |
| Adapter package | `pkg.krewire.com/go/data/db/sqlite` (imports `modernc.org/sqlite`) |
| Upstream | https://gitlab.com/cznic/sqlite (go-import target of `modernc.org/sqlite`) — module proxy origin tag v1.64.0, commit `6a88625bbbb68b6e93f486ee2a6b04e00126e683`; `github.com/modernc-org/sqlite` is a mirror |
| Owner | GitLab namespace `cznic`; a pure-Go transpilation of SQLite, not published by sqlite.org; recognized by the maintainer decision of 2026-12-22 |
| License | BSD-3-Clause (LICENSE at v1.64.0) |
| Maintenance | Active; v1.64.0 (2026-12-01) is the latest tag |
| Compatibility | Upstream `go 1.26.0` (workspace `go 1.27.3`); pure Go, builds with `CGO_ENABLED=0`; driver name `sqlite` via `database/sql` |
| Security posture | GitHub Advisory Database: no advisory for this module (2026-12-28); upstream SQLite advisories that apply to the transpiled sources were not reviewed |
| Transitive footprint | `github.com/dustin/go-humanize` v1.1.0, `github.com/google/uuid` v1.6.0, `github.com/mattn/go-isatty` v0.0.24, `github.com/ncruces/go-strftime` v1.1.0, `github.com/remyoudompheng/bigfft` v0.0.0-20230129092748-24d4a6f8daec, `golang.org/x/sys` v0.51.0, `modernc.org/libc` v1.80.1, `modernc.org/mathutil` v1.7.1, `modernc.org/memory` v1.12.1 |
| Rationale | Embedded SQLite support for `data` without cgo; blank import registers the `database/sql` driver |
| Maintainer | Krewire maintainers (decision 2026-12-22) |

A new driver needs the same record, reviewed and approved by a maintainer, before any code imports it.

## 4. Checking a Change

Run these from the module you changed before pushing; no hosted workflow is assumed:

```bash
gofmt -l .
go vet ./...
go test ./...
go list -test -f '{{.ImportPath}}: {{join .Imports " "}} {{join .TestImports " "}} {{join .XTestImports " "}}' ./...
```

Review the import list for upward imports, new cycles, and third-party paths; any third-party path outside the driver
adapters of §3 is a violation. The current findings are in the [Dependency Audit](dependency-audit.md).
