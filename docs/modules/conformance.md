# `conformance`

Import: `pkg.krewire.com/go/internal/devtools/conformance`

## Purpose

Test-only module that enforces repository-wide invariants. It ships no runtime API; its tests run in every CI test job and in the Workload Conformance workflow.

## Checks

- **Layering** (`layering_test.go`): foundation packages never import higher layers, no Core package imports the `krew` toolchain, the SQLite driver stays opt-in, `web` does not import `orm`/`cloud`, and `go.mod` files carry no relative `replace` directives.
- **Platform** (`platform_test.go`): Go-first (`CGO_ENABLED=0`) and WebAssembly compilation.
- **Toolchain contract** (`toolchain_contract_test.go`): project-context lint and the toolchain contract specification match the code.

## Running

```bash
cd devtools/conformance && go test ./...
```
