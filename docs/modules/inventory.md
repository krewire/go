# Go Module Inventory

`go.work` declares **18 public domain modules** plus **1 internal tooling module** (`internal/devtools`), totalling **195 Go packages** (directories with non-test Go files, excluding `testdata`).

## Public Modules

| Module | Import path | Packages | Reference |
|---|---|---:|---|
| `ai` | `pkg.krewire.com/go/ai` | 7 | [ai](./ai.md) |
| `app` | `pkg.krewire.com/go/app` | 16 | [app](./app.md) |
| `async` | `pkg.krewire.com/go/async` | 11 | [async](./async.md) |
| `cache` | `pkg.krewire.com/go/cache` | 1 | [cache](./cache.md) |
| `config` | `pkg.krewire.com/go/config` | 1 | [config](./config.md) |
| `core` | `pkg.krewire.com/go/core` | 11 | [core](./core.md) |
| `data` | `pkg.krewire.com/go/data` | 18 | [data](./data.md) |
| `infra` | `pkg.krewire.com/go/infra` | 10 | [infra](./infra.md) |
| `mcp` | `pkg.krewire.com/go/mcp` | 3 | [mcp](./mcp.md) |
| `messaging` | `pkg.krewire.com/go/messaging` | 9 | [messaging](./messaging.md) |
| `observability` | `pkg.krewire.com/go/observability` | 2 | [observability](./observability.md) |
| `runtime` | `pkg.krewire.com/go/runtime` | 15 | [runtime](./runtime.md) |
| `security` | `pkg.krewire.com/go/security` | 18 | [security](./security.md) |
| `testing` | `pkg.krewire.com/go/testing` | 8 | [testing](./testing.md) |
| `tui` | `pkg.krewire.com/go/tui` | 5 | [tui](./tui.md) |
| `ui` | `pkg.krewire.com/go/ui` | 14 | [ui](./ui.md) |
| `util` | `pkg.krewire.com/go/util` | 4 | [util](./util.md) |
| `web` | `pkg.krewire.com/go/web` | 26 | [web](./web.md) |

## Internal Tooling Modules

| Module | Import path | Packages | Reference |
|---|---|---:|---|
| `internal/devtools` | `pkg.krewire.com/go/internal/devtools` | 16 | [devtools](./devtools.md) |
