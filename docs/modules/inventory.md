# Go Module Inventory

<!-- Generated from go.work by internal/devtools/conformance/docscheck. Do not edit by hand.
     Regenerate: cd internal/devtools/conformance && DOCSCHECK_UPDATE=1 go test ./docscheck -run TestModuleInventory -->

This is the single source for module and package counts. `go.work` declares **18 modules** containing **178 Go packages** (directories with non-test Go files, excluding `testdata`): 16 libraries, 1 application runtime module, and 1 internal tooling module. Layer placement and the import rules are in the [Dependency Policy](../foundation/dependency-policy.md). UI and TUI packages live in the separate [`krewire/ui`](https://github.com/krewire/ui) repository.

## Library modules

| Module | Import path | Packages | Reference |
|---|---|---:|---|
| `ai` | `pkg.krewire.com/go/ai` | 7 | [ai](./ai.md) |
| `async` | `pkg.krewire.com/go/async` | 11 | [async](./async.md) |
| `cache` | `pkg.krewire.com/go/cache` | 1 | [cache](./cache.md) |
| `config` | `pkg.krewire.com/go/config` | 1 | [config](./config.md) |
| `core` | `pkg.krewire.com/go/core` | 11 | [core](./core.md) |
| `data` | `pkg.krewire.com/go/data` | 18 | [data](./data.md) |
| `infra` | `pkg.krewire.com/go/infra` | 10 | [infra](./infra.md) |
| `kiw` | `pkg.krewire.com/go/kiw` | 1 | [kiw](./kiw.md) |
| `mcp` | `pkg.krewire.com/go/mcp` | 3 | [mcp](./mcp.md) |
| `messaging` | `pkg.krewire.com/go/messaging` | 9 | [messaging](./messaging.md) |
| `observability` | `pkg.krewire.com/go/observability` | 2 | [observability](./observability.md) |
| `runtime` | `pkg.krewire.com/go/runtime` | 15 | [runtime](./runtime.md) |
| `security` | `pkg.krewire.com/go/security` | 18 | [security](./security.md) |
| `testing` | `pkg.krewire.com/go/testing` | 8 | [testing](./testing.md) |
| `util` | `pkg.krewire.com/go/util` | 4 | [util](./util.md) |
| `web` | `pkg.krewire.com/go/web` | 26 | [web](./web.md) |

## Application runtime module

| Module | Import path | Packages | Reference |
|---|---|---:|---|
| `app` | `pkg.krewire.com/go/app` | 12 | [app](./app.md) |

## Internal tooling modules

| Module | Import path | Packages | Reference |
|---|---|---:|---|
| `internal/devtools` | `pkg.krewire.com/go/internal/devtools` | 21 | [devtools](./devtools.md) |
