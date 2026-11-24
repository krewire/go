# Contributing to Krewire Cloud

Guidelines for contributing to **Krewire Cloud** (`github.com/krewire/cloud`).

> All code, comments, docstrings, commit messages, and documentation are strictly in **English**.

## Invariants

1. **Pure Multi-Module Monorepo**: Each module has its own `go.mod`. Never add a `go.mod` to the root of the repository.
2. **Pure Go**: Always compile with `CGO_ENABLED=0`.
3. **Lateral Independence**: Never introduce direct dependencies on peer platforms (`auth`, `dash`).

## Quality Gates

```bash
gofmt -l .
go vet ./...
go test ./...
CGO_ENABLED=0 go build ./...
```
