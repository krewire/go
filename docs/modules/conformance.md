# `conformance` — Architectural Boundary, Layering & Platform Verification

**Import path:** `github.com/krewire/services/cloud/conformance` (package `cloud_test`)  
**Source directory:** `cloud/conformance/`

## Purpose & PaaS Role

`conformance` is an automated test-only module that enforces Krewire's architectural invariants across all 13 modules in `cloud`. Rather than relying on manual code review alone, CI and developers run `conformance` to prove that:

1. Cloud never depends on lateral/higher product modules such as Krewire Dash.
2. Leaf subsystems never import higher-level orchestrators (`api`, `cmd`, `internal`).
3. The `server` binary builds cleanly with `CGO_ENABLED=0` and cross-compiles for Linux, macOS, and Windows.

## Architectural Position

- **Layer:** Cross-cutting verification suite (Layer 4).
- **Dependencies (`go.mod`):** Requires all 12 sibling modules in `cloud` via local `replace` directives so `go test` has visibility into the entire repository.
- **Test files:** `boundary_test.go`, `layering_test.go`, `platform_test.go`.

## Core Checks & Test Suites

### Lateral Boundary Guard (`boundary_test.go`)

- `TestBoundary_NoPanelOrDashInGoMod`: Walks every `go.mod` in `cloud` and fails if any `require` or `replace` line references `github.com/krewire/dash`.
- `TestBoundary_NoPanelOrDashTransitiveDeps`: Runs `go list -deps -test ./...` inside `cloud/server` and verifies no transitive dependency comes from `github.com/krewire/dash` (skipped under `-short`).
- `TestIsForbiddenImport`: Unit-tests prefix matching so `github.com/krewire/dash` and `github.com/krewire/dash/pkg/deploy` are rejected while unrelated names like `github.com/krewire/dashboard` are not.

### Downward-Only Layering (`layering_test.go`)

- `TestLayering`: Parses non-test `.go` imports using `go/parser` across `agentruntime`, `controlplane`, `gateway`, `runner`, `supervisor`, `billing`, `compliance`, `mtls`, and `secrets`. Enforces that leaf subsystems never import higher-level packages:
  - `controlplane` cannot import `api`, `cmd`, `internal`, or `agentruntime`.
  - `runner`, `supervisor`, `gateway`, `billing`, and `agentruntime` cannot import `api`, `cmd`, or `internal`.

### Pure-Go & Cross-Compilation (`platform_test.go`)

- `TestPlatform_PureGo`: Builds `./server` with `CGO_ENABLED=0` (skipped under `-short`).
- `TestPlatform_CrossCompileServer`: Cross-compiles `./server` with `CGO_ENABLED=0` for `linux/amd64`, `darwin/arm64`, and `windows/amd64` (skipped under `-short`).

## Usage

Run the full conformance suite (including transitive dependency scans and cross-compilation):

```bash
cd /home/krewire/workspace/krewire/cloud/conformance
go test -v ./...
```

Run only fast static AST and `go.mod` checks:

```bash
cd /home/krewire/workspace/krewire/cloud/conformance
go test -short -v ./...
```

## Verification

```bash
cd /home/krewire/workspace/krewire/cloud/conformance
gofmt -l .
go vet ./...
go test -v ./...
```
