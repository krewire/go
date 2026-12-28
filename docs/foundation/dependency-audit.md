# Krewire Go Libraries Dependency Audit

> Findings against the [Dependency Policy](dependency-policy.md) for the 18-entry `go.work`, revalidated on 2026-12-28
> after the replacements in §3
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

## 3. Replaced Third-Party Dependencies

No third-party import remains apart from the three official drivers of §2. The imports that earlier audits listed as
awaiting a maintainer decision were replaced with first-party, standard-library-only code on branch `fino`
([krewire/go#859](https://github.com/krewire/go/issues/859)):

| Former dependency | Former importers | Replacement | Commit |
| :--- | :--- | :--- | :--- |
| `golang.org/x/net/html` and `html/atom` | `runtime/wasm/mount`, `security/http`, `testing`, `testing/browser`, `web/markdown`, `web/server/ssg` | [`core/html`](../modules/core/html.md), a WHATWG tokenizer, parser and renderer with the same API minus `DataAtom`; differentially tested against `x/net/html` | `1a7cc93e` |
| `github.com/tdewolff/minify/v2` | `web/server/ssg` | Built-in CSS and JS minifiers in `web/server/ssg` (whitespace and comment removal that keeps strings, regular expressions and template literals intact); the output is valid but not byte-identical to tdewolff's | `b21bd436` |
| `golang.org/x/image/draw` | `web/server/ssg` | A standard-library Catmull-Rom scaler in `web/server/ssg`, a port of `draw.CatmullRom` whose output is byte-identical (golden pixel hashes in the tests) | `b8dcd889` |
| `github.com/chai2010/webp` (cgo builds only) | `web/server/ssg` | The `cwebp` tool from libwebp when it is on `PATH`; without it the pipeline logs that WebP output was skipped and keeps the original format, in every build mode | `275568e5` |
| `gopkg.in/yaml.v3` | `config`, `internal/devtools/toolchain/projctx`, `runtime/workgraph`, `web/assets`, `web/docs`, `web/i18n`, `web/server/ssg` | [`core/yaml`](../modules/core/yaml.md), a YAML decoder and encoder for the syntax Krewire uses; decoding and `Marshal` output checked against results recorded from `yaml.v3` | `d98c8531` |

`go mod tidy` then ran in every module (`b298bdc4`). The test-only requirements that came with these modules
(`github.com/kr/pretty`, `github.com/kr/text`, `github.com/rogpeppe/go-internal`, `gopkg.in/check.v1`) are gone. The only
`golang.org/x` requirements left are indirect ones of the drivers: `golang.org/x/sync` and `golang.org/x/text` (pgx),
`golang.org/x/sys` (modernc sqlite), and `golang.org/x/tools` in `app/go.mod`, which comes from the tests of
`modernc.org/libc`. `golang.org/x/crypto/acme/autocert` is not required anywhere; it was imported only by the former
`cloud` module, which is no longer in `go.work`.

## 4. Other Notes

- `core/version/lifecycle.go` names `pkg.krewire.com/go/app` and `pkg.krewire.com/go/kiw` as data in
  `EcosystemDeprecations`. These are strings, not imports, so they create no dependency edge.
- `internal/conformance` (the workload qualification harness) has no `go.mod` and is not a `go.work` entry, so no module
  build or test compiles it.
