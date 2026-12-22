# `conformance`

Location: `devtools/conformance` in the `pkg.krewire.com/go/devtools` module (test-only; it has no importable root package).

## Purpose

Test-only module that enforces repository-wide invariants. It ships no runtime API; its tests run in every CI test job and in the Workload Conformance workflow.

## Checks

- **Layering** (`layering_test.go`): foundation packages never import higher layers, no Core package imports the `krew` toolchain, the SQLite driver stays opt-in, `web` does not import `orm`/`cloud`, and `go.mod` files carry no relative `replace` directives.
- **Platform** (`platform_test.go`): pure-Go (`CGO_ENABLED=0`) and WebAssembly compilation.
- **Toolchain contract** (`toolchain_contract_test.go`): project-context lint and the toolchain contract specification match the code.
- **Documentation** (`docscheck/`): local Markdown links and anchors resolve, the [module inventory](./inventory.md) and every module/workload count are derived from `go.work` and code, module reference pages name real import paths, and the [`krew` command reference](../tools/krew/commands.md) agrees with the recorded command registry. Deviations are recorded with an owner and review date in [`docs/verification/exceptions.json`](../verification/exceptions.json).

## Running

```bash
cd conformance && go test ./...
DOCSCHECK_UPDATE=1 go test ./docscheck -run TestModuleInventory   # regenerate docs/modules/inventory.md
```
