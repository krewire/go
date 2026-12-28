# `conformance`

Import: `pkg.krewire.com/go/internal/devtools/conformance/archcheck`

## Purpose

Internal repository conformance tooling (part of `internal/devtools`, not public API). `archcheck` enforces the [Dependency Policy](../foundation/dependency-policy.md) from `internal/devtools/conformance/architecture.json`, `docscheck` keeps the documentation consistent with `go.work`, and `depinventory` generates the [Dependency Inventory](../foundation/dependency-inventory.md). Run `go test ./internal/devtools/conformance/...` from the repository root.

## Checks

- **Layering** (`layering_test.go`, `contract_test.go`): runs `archcheck` over every `go.work` module against the contract (no upward imports, no cycles, no unapproved third-party imports), keeps the contract and `go.work` in agreement, and keeps the generated layer, driver, and exception tables and the dependency inventory current.
- **Platform** (`platform_test.go`): Go-first (`CGO_ENABLED=0`) and WebAssembly compilation.
- **Toolchain contract** (`toolchain_contract_test.go`): project-context lint and the toolchain contract specification match the code.

## Running

```bash
cd internal/devtools/conformance && go test ./...
```
