# Phase 0 · Step 07 — AST Boundary Enforcer (`archcheck`)

Status: implemented (krewire/krewire#166). Consumes only the
[architecture contract](architecture-contract.md); it has no layer table,
inventory, or exception list of its own.

## Use

```bash
go run ./conformance/cmd/archcheck                    # full scan, text
go run ./conformance/cmd/archcheck -format json       # krewire.archcheck.report/v1
go run ./conformance/cmd/archcheck -cache .krewire/build/cache/archcheck.cache   # incremental
go run ./conformance/cmd/archcheck -repeat 20         # latency/allocation measurement
```

API: `archcheck.LoadContract(path)` → `(*Contract).Scan(root, Options)` →
`*Report` (`WriteText`, `WriteJSON`, `ExitCode`). `go test ./conformance`
runs the same scan (`TestArchitectureAnalyzer`).

| Exit code | Meaning |
|---|---|
| 0 | no blocking finding (excepted findings and warnings may exist) |
| 1 | at least one blocking finding |
| 2 | usage, contract, or I/O error |

Every finding carries rule ID, `file:line:col`, the offending import or
literal, the message, and the contract's remediation text; excepted findings
also carry the exception ID and owner.

## Coverage

- All `.go` files of every core unit, **regardless of build tags**
  (`//go:build cgo`, `ignore`, other OSes), test files (scope `test`), and
  generated files.
- Grouped, aliased, dot, and blank imports (positions point at the import path).
- String literals in foundation-layer (Layer 1) units that name a unit (ARCH-L005).
- Skipped: `testdata/`, `vendor/`, `node_modules/`, `.`/`_`-prefixed
  directories, and nested modules (directories with their own `go.mod`).
- Inventory (ARCH-C001): `go.work` vs. contract, module path vs. `go.mod`, and
  units with zero Go files (a guard that scans nothing fails).
- Go files outside any workspace module (ARCH-W001, warning).

## Incremental mode

The cache stores per-file size, mtime, SHA-256, and extracted edges, keyed by
the contract hash. A file is reparsed when its size/mtime changed and its
hash differs; deleted files drop out. A missing, corrupt, other-version, or
other-contract cache triggers a full scan and the report says why
(`fallback`). Evaluation always runs over the complete edge set, so results
are identical to a full scan; `TestIncrementalEquivalence` asserts this after
edits, additions, and deletions.

## First run on the live repository

Contract 1.1.0 at the #166 commit: 643 files, 3 150 edges, 0 blocking,
1 warning (`internal/`, baseline F6), 65 excepted findings. The analyzer found
two violations the `go list` baseline missed — the `runtime` ↔ `web` module
cycle through `runtime/conformance` tests and `web/gateway` tests importing
`cloud` — which were recorded as exceptions EXC-022 and a widened EXC-021
(baseline F12).

## Performance

`archcheck -repeat 20`, darwin/arm64 Apple M1 (8 cores), Go 1.27.4, same
snapshot as above:

| Mode | p50 | p95 | allocations/scan |
|---|---|---|---|
| full | 47.5 ms | 59.6 ms | 129 933 |
| incremental (warm cache, no changes) | 29.2 ms | 73.9 ms | 53 615 |

Single-machine measurement; CI runners will differ. The incremental mode
still walks and stats every file and re-evaluates the whole graph.

## Tests

`archcheck/scan_test.go` plants one violation per category in source
(upward import, aliased third-party import in a grouped block, test-only
adapter import, build-tag-excluded file, generated file, rank inversion,
foundation literal, forbidden edge, cycle through a test) and asserts rule,
location, and exit code; also orphan/empty-unit detection and incremental
equivalence/fallback. `cmd/archcheck/main_test.go` pins exit codes 0/1/2,
removing a contract exception to plant a real violation.
