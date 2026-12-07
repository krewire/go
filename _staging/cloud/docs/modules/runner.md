# `runner` — Hermetic CGO-Free Workload Builder

**Import path:** `github.com/krewire/services/cloud/runner`  
**Source directory:** `cloud/runner/`

## Purpose & PaaS Role

`runner` compiles tenant Go `main` packages into standalone, stripped, CGO-free binaries (`go build -trimpath -ldflags="-s -w"`) ready for execution by `supervisor`. Because builds run on the host as the server user, `runner` enforces strict build-time isolation:

1. **Source confinement (`CheckSourceConfinement`):** When `Confine: true`, rejects symlinks pointing outside `SourceDir`, `go.work`/`go.work.sum` files, and `go.mod` `replace` directives targeting local paths outside `SourceDir`.
2. **Build environment sanitization (`BuildEnv`):** Never passes the server's full `os.Environ()`. Only allow-listed toolchain variables (`BuildEnvPassthrough`) and non-reserved project variables pass through, with `GOWORK=off`, `CGO_ENABLED=0`, `GOOS`, and `GOARCH` appended last.

## Architectural Position

- **Layer:** Layer 4 (PaaS subsystem).
- **Dependencies (`go.mod`):** 100% Go standard library. Zero external dependencies.
- **Layering rules (`conformance/layering_test.go`):** Leaf subsystem; must never import `api`, `cmd`, or `internal`.

## Core Concepts & APIs

### Builder & Options (`build.go`)

- Constants: `DefaultBinaryName = "app"`, `DefaultTargetOS = runtime.GOOS`, `DefaultTargetArch = runtime.GOARCH`, `DefaultDistSubdir = ".krewire/dist"`, `DefaultDirPerm = 0755`.
- `Builder` (`NewBuilder()`, `NewBuilderForTarget(goos, goarch string)`): Holds default `TargetOS` and `TargetArch` (empty falls back to host `runtime.GOOS` / `runtime.GOARCH`).
- `BuildOptions`: `SourceDir`, `OutputDir`, `BinaryName`, `TargetOS`, `TargetArch`, `Env`, `LogWriter` (`io.Writer`), and `Confine` (`bool`).
- `BuildResult`: `Success`, `BinaryPath`, `Duration`, `OutputLogs`, `ErrorMessage`.
- `(*Builder).Build(ctx context.Context, opt BuildOptions) (*BuildResult, error)`: Runs `CheckSourceConfinement` if `opt.Confine` is true, creates `OutputDir`, constructs the sanitized environment via `BuildEnv`, streams combined stdout/stderr to `opt.LogWriter` and `BuildResult.OutputLogs`, and returns the built binary path.

### Source Confinement (`confine.go`)

- `ErrSourceEscapesRoot`: Returned when a confined source tree refers to files outside itself.
- `CheckSourceConfinement(dir string) error`: Walks `dir` (skipping `.krewire` build outputs) and rejects:
  - Symlinks whose resolved target escapes `dir`.
  - `go.work` or `go.work.sum` files.
  - `go.mod` `replace` directives whose target is a local filesystem path (`./`, `../`, `/`, `.`, `..`) outside `dir`.

### Environment Sanitization (`env.go`)

- `BuildEnvPassthrough`: Server variables a build may inherit (`PATH`, `HOME`, `TMPDIR`, `GOROOT`, `GOPATH`, `GOCACHE`, `GOMODCACHE`, `GOTOOLCHAIN`, `GOPROXY`, `GONOPROXY`, `GOPRIVATE`, `GONOSUMDB`, `GOSUMDB`, `GOINSECURE`, `GOFLAGS`, `HTTP_PROXY`, `HTTPS_PROXY`, `NO_PROXY`, `SSL_CERT_FILE`, `SSL_CERT_DIR`).
- `IsReservedBuildEnv(key string) bool`: Blocks project-supplied variables that could steer the toolchain into executing arbitrary host commands (e.g., `GO*`, `CGO_*`, `LD_*`, `DYLD_*`, `PATH`, `HOME`, `TMPDIR`, `CC`, `CXX`, `AR`, `PKG_CONFIG`, `GCCGO`, proxy/SSL cert vars).
- `BuildEnv(host []string, project map[string]string, goos, goarch string) (env, dropped []string)`: Assembles the final `exec.Cmd.Env` slice and reports dropped reserved keys.

## Realistic Usage Example

```go
package main

import (
	"context"
	"fmt"
	"log"
	"os"

	"github.com/krewire/services/cloud/runner"
)

func main() {
	b := runner.NewBuilder()
	res, err := b.Build(context.Background(), runner.BuildOptions{
		SourceDir:  "/var/lib/krewire/sources/ten_acme/my-app",
		BinaryName: "my-app",
		Confine:    true,
		LogWriter:  os.Stdout,
	})
	if err != nil {
		log.Fatal(err)
	}
	if !res.Success {
		log.Fatalf("build failed: %s\n%s", res.ErrorMessage, res.OutputLogs)
	}
	fmt.Printf("built %s in %s\n", res.BinaryPath, res.Duration)
}
```

## Verification

```bash
cd /home/krewire/workspace/krewire/cloud/runner
gofmt -l .
go vet ./...
go test -v ./...
CGO_ENABLED=0 go build ./...
```
