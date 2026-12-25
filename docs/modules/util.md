# `util`

Import root: `pkg.krewire.com/go/util`

## Purpose

Universal, zero-dependency helper packages shared across Krewire libraries and applications without polluting `go/core` contracts.

## Subpackages

- `pkg.krewire.com/go/util/id`: Identifiers (UUID/ULID/nanoid-style random tokens).
- `pkg.krewire.com/go/util/money`: Exact integer minor-unit currency amounts and formatting helpers.
- `pkg.krewire.com/go/util/pagination`: Cursor and offset pagination request/response types.
- `pkg.krewire.com/go/util/functional`: Pure generic collection utilities (`Map`, `Filter`, `Reduce`, `Keys`, `Chunk`).

## Verification

```bash
cd go/util
gofmt -l .
go vet ./...
go test -cover ./...
CGO_ENABLED=0 go build ./...
```
