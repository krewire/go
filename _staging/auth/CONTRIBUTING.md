# Contributing to Krewire Auth

Guidelines for contributing to **Krewire Auth** (`github.com/krewire/services/auth`, [krewire.com](https://krewire.com)).

> All code, comments, docstrings, commit messages, and documentation are strictly in **English**.

## Invariants

1. **Pure Multi-Module Monorepo**: Each module has its own `go.mod`. Never add a `go.mod` to the root of the repository.
2. **Pure Go**: Always compile with `CGO_ENABLED=0`.
3. **Database Drivers**: Always decouple database drivers via `github.com/krewire/hub/*`.
4. **Security by Construction**: Passwords use PBKDF2/crypto stdlib, never raw string comparisons.

## Quality Gates

```bash
gofmt -l .
for mod in $(awk '/^\t\.\//{print $1"/..."}' go.work); do
  go vet "$mod"
  go test "$mod"
  CGO_ENABLED=0 go build "$mod"
done
```
