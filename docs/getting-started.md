# Getting Started with Krewire Core Monorepo

This guide helps developers get up and running with the **Krewire core monorepo** (`github.com/krewire/krewire`), containing 18 Go modules (16 libraries, the `app` runtime, and `internal/devtools`) without root `go.mod`, standard library and first-party code only (see the [Dependency Policy](./foundation/dependency-policy.md)), CGO-free, and autonomous AI engine.

## Prerequisites

- **Go**: Version 1.27.1 or newer.
- **Git**: Configured for your GitHub account.
- **Make / Bash**: For executing development targets.

## Local Setup

1. **Clone the repository** (or navigate to `krewire/` within the workspace):
   ```bash
   git clone https://github.com/krewire/krewire.git
   cd krewire
   ```

2. **Build the `krew` CLI**:
   The `krew` CLI is the unified entrypoint for the ecosystem:
   ```bash
   cd ../krew && go build -o ../bin/krew ./cli
   ```
   Verify that `krew` runs:
   ```bash
   ../bin/krew version
   ```

3. **Verify Go Modules**:
   ```bash
   go work sync
   ```

## Running the Automated Test Suite

Run tests across all modular packages:

```bash
go test ./...
```

For package-specific testing:

```bash
go test -v ./web/...
go test -v ./model/...
```

## First-Project Quickstart (Zero to Shipped in 60 Seconds)

Krewire enables an immediate, reproducible onboarding experience with Go-first toolchain:

Steps 1–3 are executable documentation: CI runs them in a clean temporary
directory with `GOWORK=off` (see [Executable Documentation](verification/executable-docs.md)).

### 1. Scaffold a New Project
<!-- docs:run id=quickstart-new session=quickstart requires=krew,go expect="created hello-world/go.mod" -->
```bash
krew new hello-world --no-input
cd hello-world
```
*Expected Output* (excerpt):
```text
created hello-world/go.mod
created hello-world/main.go
...
Next steps:
  cd hello-world
  krew dev
```

### 2. Inspect Project Shape
<!-- docs:run id=quickstart-info session=quickstart requires=krew expect="Module path" -->
```bash
krew info
```
*Expected Output* (excerpt):
```text
─ Project ────────────────────────────────────
  Directory        /path/to/hello-world
  Module path      hello-world
```

### 3. Build Production Artifacts
<!-- docs:run id=quickstart-build session=quickstart requires=krew,go timeout=5m -->
```bash
krew build
```
*Expected Output* (excerpt):
```text
INFO building binary entry=. output=/path/to/hello-world/.krewire/build/bin/hello-world
created /path/to/hello-world/.krewire/build/bin/hello-world
```

### 4. Run the Application
```bash
krew run
```
*Expected Output*:
```text
Starting hello-world...
HTTP server listening on http://127.0.0.1:8080
```

### 5. Everyday Commands
`krew help` lists the core workflow first (`new`, `dev`, `build`, `test`, `add`,
`make`); `krew help --all` describes every command. While editing, use
`krew dev` (watches and reloads); `krew run` runs once without watching, and
`krew serve` previews a finished `krew build`. Run `krew new` without arguments to
be asked for the name and kind, or `krew init` to set up an existing directory.
Add ready-made UI components with `krew add ui/<name>` (browse with `krew ui list`).
See the [command reference](tools/krew/commands.md).

### 6. Troubleshooting & FAQ
- **Error: `krew: command not found`**: Ensure `$(go env GOPATH)/bin` or `./bin` is added to your `$PATH`.
- **Port Conflict (`bind: address already in use`)**: Specify a custom port via `PORT=8088 krew run` or configure `dev.port: 8088` via directory conventions or CLI flags.
- **Go-First Invariant**: All builds enforce `CGO_ENABLED=0` by default; no host C compilers or native shared libraries are required.

---

## Developing with `krew`

Use the local `krew` binary to test project lifecycle operations:

- `bin/krew new my-app --app`: Scaffolds a new fullstack application.
- `bin/krew info`: Inspects the detected project shape and workload kind.
- `bin/krew dev`: Starts development server with live reload.
- `bin/krew build`: Builds production release artifacts.

## Next Steps

- Explore the [Architecture Specification](foundation/architecture.md) for layering rules.
- Review [Contributing Guidelines](../CONTRIBUTING.md) before submitting code changes.
