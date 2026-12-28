# Krewire Go Libraries Dependency Audit

> Dependency classification, official-driver verification, and remediation plan for `pkg.krewire.com/go/*` (tracked
> with [krewire/go#859](https://github.com/krewire/go/issues/859)). Revalidated on 2026-12-28 against the 18-entry
> `go.work` for [krewire/go#862](https://github.com/krewire/go/issues/862). Normative rules: [Dependency Policy](dependency-policy.md).

## 1. Method

- `go run ./internal/devtools/conformance/cmd/archcheck` (full scan, architecture contract 3.0.0, Go 1.27.4): every Go
  file of every `go.work` module, all build tags, tests included, plus every governed `go.mod`.
- `go run ./internal/devtools/conformance/cmd/depinventory`: production, test, and manifest closures per module; the
  result is the generated [Dependency Inventory](dependency-inventory.md).
- Driver provenance from the module proxy (`.info` origin and commit), the license file at the exact tag, the upstream
  repository state, and the GitHub Advisory Database, all queried on 2026-12-28.

## 2. Summary

- **18 workspace modules**: 16 libraries (`core` on layer 1; `ai`, `async`, `cache`, `config`, `data`, `infra`,
  `kiw`, `mcp`, `messaging`, `observability`, `runtime`, `security`, `testing`, `util`, `web` on layer 2), the `app`
  runtime, and `internal/devtools` (both layer 3).
- **29 external modules**: 3 approved official drivers, 15 modules of their recorded closures, 6 prohibited third-party
  modules, and 5 manifest-only requirements.
- **Layer and cycle rules**: 0 upward imports (`ARCH-L001`), 0 peer-isolation findings (`ARCH-L002`), 0 module cycles
  (`ARCH-L003`), 0 package cycles (`ARCH-L006`).
- **Recorded as transitional exceptions** (61 contract exceptions covering 141 findings, review by 2027-03-31):
  third-party imports and manifests (`ARCH-P001`, `ARCH-P002`), imports of the separate `github.com/krewire/ui`
  repository, and four `core/version` literals (`ARCH-L005`). See §4–§6.
- **Warning** (`ARCH-W001`): the 12 Go files under `internal/conformance` (the workload qualification harness) belong to
  no `go.work` module, so no gate compiles them.

## 3. Verified Official-Driver Exceptions

Full records (canonical source and commit, owner, maintenance and security review, closure, rationale, maintainer) are in
`drivers[]` of `internal/devtools/conformance/architecture.json` and rendered in [Dependency Policy §4.3](dependency-policy.md#43-registry).

| Record | Adapter package | Driver module and version | Integration target | Upstream owner | License | Go / CGO | Advisories at this version | Closure | Review by |
|---|---|---|---|---|---|---|---|---|---|
| DRV-001 | `data/db/mysql` | `github.com/go-sql-driver/mysql` v1.11.0 | MySQL, MariaDB (`database/sql`) | go-sql-driver (community organization) | MPL-2.0 | go 1.25.0, CGO-free | none | 1 module | 2027-03-31 |
| DRV-002 | `data/db/postgres` | `github.com/jackc/pgx/v5` v5.14.0 | PostgreSQL (`database/sql`) | jackc (Jack Christensen) | MIT | go 1.25.0, CGO-free | none (all known advisories fixed in ≤ 5.9.2) | 5 modules | 2027-03-31 |
| DRV-003 | `data/db/sqlite` | `modernc.org/sqlite` v1.64.0 | SQLite (`database/sql`) | cznic (GitLab) | BSD-3-Clause | go 1.26.0, CGO-free (transpiled C) | none recorded | 9 modules | 2027-03-31 |

Provenance of all three is accepted by the maintainer decision of 2026-12-22 (official drivers are allowed in
`pkg.krewire.com/go/data/*`). Measured closures equal the recorded closures ([Dependency Inventory §3](dependency-inventory.md)).

## 4. Third-Party Packages Pending Remediation

These imports are prohibited by the policy (`ARCH-P001`) and are recorded as transitional exceptions only so that new
violations still fail the gate. Earlier standard-library replacements written on the `fino` branch for the former layout
can be re-ported: `core/html` for `golang.org/x/net/html` (1a13e4e), a standard-library minifier (405070f), a Lanczos
resampler (0c7ddd9), and an external `cwebp` encoder (4cae420).

| Imported module | Importing packages | Proposed remediation |
|---|---|---|
| `gopkg.in/yaml.v3` | `config`, `internal/devtools/toolchain/projctx`, `runtime/workgraph`, `web/assets`, `web/docs`, `web/i18n`, `web/server/ssg` | First-party YAML subset parser, or a standard-library format such as JSON |
| `golang.org/x/net/html` | `runtime/wasm/mount`, `security/http`, `testing`, `testing/browser`, `web/markdown`, `web/server/ssg` | First-party HTML tokenizer and parser |
| `github.com/tdewolff/minify/v2` | `web/server/ssg` | Standard-library CSS/JS minification in the SSG pipeline |
| `github.com/chai2010/webp` | `web/server/ssg` | External encoder or drop WebP output |
| `golang.org/x/image` | `web/server/ssg` | Standard-library resampler |
| `github.com/krewire/ui` | `app`, `app/http`, `app/term`, `app/view`, `security/auth/webauth`, `web/assets`, `web/docs`, `web/server`, `web/server/landing`, `web/server/ssg`, `web/vanity` | Maintainer decision required (§6) |

Manifest-only requirements (`github.com/kr/pretty`, `github.com/kr/text`, `github.com/rogpeppe/go-internal`,
`golang.org/x/tools`, `gopkg.in/check.v1`) disappear with `go mod tidy` once the imports above are gone.

## 5. Phase-2 Remediation Plan

1. Remove the third-party utilities of §4 package by package, deleting the matching exception from the contract in the
   same change (`ARCH-X002` reports an exception that no longer matches anything).
2. Keep driver registration inside `data/db/*`: the `data` root package currently registers the SQLite and PostgreSQL
   drivers, so `app` and `security` carry the driver closures in their `go.mod` (exceptions for `ARCH-P002`).
3. Resolve the maintainer decisions of §6 and either govern `github.com/krewire/ui` explicitly or remove the imports.
4. Re-run `go run ./internal/devtools/conformance/cmd/depinventory` and `go test ./internal/devtools/conformance/...`
   after every step.

## 6. Open Maintainer Decisions

- **`github.com/krewire/ui`**: governed modules import the separate UI repository (moved there on `main` in dcac6c1 and
  a90e8ac). The policy defines first-party as `pkg.krewire.com/go/*`; decide whether `krewire/ui` is a first-party Krewire
  Library that governed modules may import (and on which layer), or whether the imports move out of the libraries.
- **`core/version` lifecycle literals**: `core/version/lifecycle.go` names `pkg.krewire.com/go/app` and
  `pkg.krewire.com/go/kiw` (`ARCH-L005`). Decide whether per-module lifecycle data belongs in the foundation layer.
- **`internal/conformance`**: the workload qualification harness has no `go.mod`, so it is outside every gate.
- **Transitional exceptions**: confirm that the 61 exceptions may stay until 2027-03-31 as a worklist.

## 7. Layer & Cycle Audit Baseline

Auditing all 18 modules in `go.work` at contract 3.0.0 reports no upward imports, no product/platform peer imports, no
module cycles, and no package cycles, test imports included. The per-module closures are in the generated
[Dependency Inventory](dependency-inventory.md).
