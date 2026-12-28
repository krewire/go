# Krewire Go Libraries Dependency Audit

> Findings against the [Dependency Policy](dependency-policy.md) for the 18-entry `go.work`, revalidated on 2026-12-28
> (tracked with [krewire/go#859](https://github.com/krewire/go/issues/859) and
> [krewire/go#862](https://github.com/krewire/go/issues/862)).

Method: `go list -json` over every `go.work` module (production, in-package test, and external test imports; default
build plus `GOOS=windows` and `GOOS=js GOARCH=wasm`), with module-level and package-level cycle detection.

## 1. Layers and Cycles

- **Upward imports**: none. No Layer 1 or Layer 2 module imports `app` or `internal/devtools`, and `core` imports no
  other module.
- **Cycles**: none between modules or packages, test imports included.
- **`krewire/ui`**: imports only `core/errors` and `kiw`; the Layer 2 and Layer 3 modules that import it
  (`app`, `security/auth/webauth`, `web/...`) are not imported by `core` or `kiw`, so no cross-repository cycle exists.
- **Product/platform peers**: no governed module imports a product, platform, or `krewire/krew`.

## 2. Official Drivers

`github.com/go-sql-driver/mysql` v1.11.0 (DRV-001), `github.com/jackc/pgx/v5` v5.14.0 (DRV-002), and
`modernc.org/sqlite` v1.64.0 (DRV-003) are imported only by `data/db/mysql`, `data/db/postgres`, and `data/db/sqlite`.
Their records are in [Dependency Policy §3](dependency-policy.md#3-official-driver-exception).

## 3. Third-Party Imports Awaiting a Maintainer Decision

These imports are not official drivers. They stay in place until the maintainers decide whether to replace or keep them.

| Module | Importing packages |
| :--- | :--- |
| `gopkg.in/yaml.v3` | `config`, `internal/devtools/toolchain/projctx`, `runtime/workgraph`, `web/assets`, `web/docs`, `web/i18n` |
| `golang.org/x/net/html` (and `html/atom`) | `runtime/wasm/mount`, `security/http`, `testing`, `testing/browser`, `web/markdown`, `web/server/ssg` |
| `golang.org/x/image/draw` | `web/server/ssg` |
| `github.com/tdewolff/minify/v2` | `web/server/ssg` |
| `github.com/chai2010/webp` | `web/server/ssg` (cgo builds only) |

`golang.org/x/crypto/acme/autocert` and `golang.org/x/sys/unix` were imported by the former `cloud` module, which is no
longer in `go.work`. Requirements such as `github.com/kr/pretty`, `github.com/rogpeppe/go-internal`, `golang.org/x/tools`,
and `gopkg.in/check.v1` appear in `go.mod` files only as the test closure of the modules above.

## 4. Other Notes

- `core/version/lifecycle.go` names `pkg.krewire.com/go/app` and `pkg.krewire.com/go/kiw` as data in
  `EcosystemDeprecations`. These are strings, not imports, so they create no dependency edge.
- `internal/conformance` (the workload qualification harness) has no `go.mod` and is not a `go.work` entry, so no module
  build or test compiles it.
