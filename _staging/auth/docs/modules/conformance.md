# Module `conformance`

**Import path:** `github.com/krewire/services/auth/conformance`

## Purpose & Security Role

The `conformance` module enforces the architectural and build invariants of the `github.com/krewire/services/auth` repository. Rather than exporting runtime APIs, it houses automated Go test suites (`package auth_test`) that act as continuous quality gates against architectural drift, upward dependency leaks, and CGO contamination.

Specifically, it verifies:

- **Downward-Only Layering (`TestLayering`)**: Parses AST imports of all non-test `.go` files across `identity`, `rbac`, `audit`, `state`, `delegation`, `sso`, `webauth`, and `middleware` to guarantee leaf domain subsystems never import transport middleware, CLI entrypoints, or internal wiring.
- **Pure-Go Invariant (`TestPlatform_PureGo`)**: Compiles `./server` with `CGO_ENABLED=0`, guaranteeing zero C or native shared-library dependencies.
- **Cross-Compilation (`TestPlatform_CrossCompileServer`)**: Builds `./server` with `CGO_ENABLED=0` for `linux/amd64`, `darwin/arm64`, and `windows/amd64`.

## Architectural Position

- **Layer**: Repository-wide Governance & Quality Gate (Layer 4 IAM verification).
- **Dependencies**: Pure Go standard library (`go/parser`, `go/token`, `os/exec`, `testing`). Zero internal or third-party dependencies.
- **Layering & Lateral Decoupling**: Isolated in its own `go.mod` so governance tests do not pollute runtime module dependency graphs.

## Core Concepts & APIs

`conformance` contains test-only files (`layering_test.go`, `platform_test.go`) with no exported runtime symbols:

- `TestLayering(t *testing.T)`: Enforces `bannedInLeaf` rules:
  - `identity`, `rbac`, `audit`: cannot import `middleware`, `cmd`, or `internal`.
  - `state`: cannot import `middleware`, `webauth`, `cmd`, or `internal`.
  - `delegation`: sits above `identity`, `rbac`, and `audit`, but cannot import `middleware`, `webauth`, `cmd`, or `internal`.
- `TestPlatform_PureGo(t *testing.T)`: Verifies `CGO_ENABLED=0 go build ./server` (skipped in `-short` mode).
- `TestPlatform_CrossCompileServer(t *testing.T)`: Verifies static cross-compilation across `linux/amd64`, `darwin/arm64`, and `windows/amd64` (skipped in `-short` mode).

## Realistic Usage Examples

Run the full conformance suite (including cross-compilation checks):

```bash
cd /home/krewire/workspace/krewire/auth
go test -v ./conformance/...
```

Run only the fast AST layering check during local iteration:

```bash
cd /home/krewire/workspace/krewire/auth
go test -v -short ./conformance/...
```

## Verification

```bash
cd /home/krewire/workspace/krewire/auth
gofmt -l ./conformance
go vet ./conformance/...
go test -v ./conformance/...
```
