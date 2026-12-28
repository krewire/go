# `conformance`

Import: `pkg.krewire.com/go/internal/devtools/conformance`

## Purpose

Internal repository conformance tests and helpers (part of `internal/devtools`, not public API). The import rules they
protect are in the [Dependency Policy](../foundation/dependency-policy.md).

## Contents

- **Platform** (`platform_test.go`): Go-first (`CGO_ENABLED=0`) and WebAssembly compilation.
- **Toolchain contract** (`toolchain_contract_test.go`): project-context lint and the toolchain contract specification match the code.
- **`starter`**: generates a starter project and runs its lint and smoke probes.
- **`procbench`** (`cmd/procbench`): process-level cold start, memory, and binary-size measurements for
  [process-baseline](../benchmarks/process-baseline.md).

## Running

```bash
cd internal/devtools/conformance && go test ./...
```
