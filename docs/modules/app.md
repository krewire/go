# `app`

Import: `pkg.krewire.com/go/app/kernel`

## Purpose

Dependency-injection container, application assembly, and service-provider lifecycle root for fullstack and backend applications.

## Main API

- `app.New(opts ...Option) *Container`: Creates an empty composition root (`NewContainer` is an alias). Bindings are added with `Provide`/`Singleton` and resolved with `Resolve`.
- `app.NewApp(providers ...Provider) *App`: Creates an application that assembles the given providers. `Register` then `Boot` run when `Build` or `Test` is called.
- `(*App).Build() (*Container, error)`: Runs every provider's `Register` in order, then every `Boot`, and returns the locked container.
- `(*App).Start(ctx, c) error` / `(*App).Stop(ctx, c) error`: Run registered start/stop hooks with `app.DefaultStopTimeout` (10s) as the shutdown budget.
- `(*App).OnStart(fn)` / `(*App).OnStop(fn)` / `(*App).AddHook(h)`: Register lifecycle hooks.
- `app.Provide[T](c, factory)`: Registers a factory for `T`; each `Resolve` builds a fresh value.
- `app.Singleton[T](c, factory)`: Registers a factory whose result is resolved once.
- `app.Resolve[T](c) (T, error)` / `app.ResolveNamed[T](c, name) (T, bool)`: Typed resolution.
- `app.Provider`: Interface with `Register(c *Container) error` and `Boot(c *Container) error`.
- `app.ProviderFunc`, `app.HttpRunner(handler, addr)`: Provider and HTTP runner helpers.

## Unified Runtime Contracts (`pkg.krewire.com/go/app`)

`pkg.krewire.com/go/app` exposes the unified contract surface aligned with the [Application Runtime Architecture Specification](../foundation/application-architecture.md):

- **Runtime & Lifecycle:** `App` (`Application`), `AppPhase` (`PhaseCreated`, `PhaseBeforeBoot`, `PhaseMigrating`, `PhaseRegistering`, `PhaseBooting`, `PhaseStarting`, `PhaseReady`, `PhaseDraining`, `PhaseStopping`, `PhaseStopped`, `(*Application).Phase()`, `(*Application).OnPhaseChange()`), `PlatformTarget` (`TargetWeb`, `TargetCLI`, `TargetService`, `TargetWorker`, `TargetDesktop`, `TargetNative`, `TargetMobile`, `TargetIoT`, `TargetCustom`), `PlatformKernel`, `PlatformRunner`, `RunnerFor`, `(*Application).UseRunner()`, `(*Application).UsePlatformKernel()`, `(*Application).Target()`, `(*Application).Runner()`, `Container`, `Kernel` (`(*Application).Kernel()`), `Config` (`config.Load`, `config.LoadWithEnv`, `(Config).ProjectEnv`, `(Config).ApplyEnv`), `Runner` / `RunnerFunc` (`(*Application).RunWith`, `(*Application).DefaultHTTPRunner`, `(*Application).DefaultTermRunner`, `(*Application).DefaultServiceRunner`), `Hook`, `OnBeforeBoot`, `OnStart`, `OnReady`, `OnBeforeShutdown`, `OnStop`.
- **Terminal / CLI Runtime (`pkg.krewire.com/go/app/term` → `pkg.krewire.com/go/tui`; `pkg.krewire.com/go/app/tui` is a deprecated alias shim):** `TermKernel` (`(*Application).TermKernel()`, `AsTUIApp`), `TermRouter` (`(*Application).TermRouter()`), `TermContext` (`Mode`, `Result`, `JSON` via `tui.WriteJSON`, `Screen` via `tui/screen.NewBufferScreen`, `Prompt` via `tui/core/prompt.IO`, `tui.Suggest` typo hints, `tui.Sanitize` error output), `TermCommand`, `TermMiddleware`, `UseTermArgs`, `UseTermIO`, `Terminal`, `Prompt`, `Banner`, `NewCLI`, `RunCLI`, `TUIRenderer` (`.tui` / `"tui"` / `"term"` supporting `tui.Result`, `[]prompt.Card`, and `func(*prompt.IO)`).
- **Providers & Plugins:** `Provider`, `BootableProvider`, `AppProvider` (supporting `OnRegister`, `OnBoot`, `Middlewares`, `Hooks`, `Plugins`, `Routes`), `Module`, `Plugin` (`PluginFunc`, `BasePlugin`, `(*Application).UsePlugin`).
- **HTTP Transport:** `Router`, `Middleware` (`(*Application).UseMiddleware`), `Request`, `Response`, `Handler`, `Adapt`, `AppError` (`BadRequest`, `Unauthorized`, `Forbidden`, `NotFound`, `Conflict`, `Unprocessable`, `InternalError`).
- **Logging & Fault Boundaries:** `Log` (`StandardLogger`, `NewLog`, `(*Application).Log()` with `Debug`, `Info`, `Warning`/`Warn`, `Error`, `Critical`, `Panic`, `With`, `WithContext`), `ErrorHandler`, `DefaultErrorHandler`, `ErrorReport`.
- **Application & Domain Orchestration:** `Controller`, `BaseController` (`Attach`, `Handle`, `BindAndValidate`, `DispatchEvent`, `Authorize`, `View`, `Render`, `Fail`), `Service`, `Action[In, Out]` / `ActionFunc[In, Out]`, `Event` / `BaseEvent`, `EventDispatcher`, `EventBus` (`(*Application).Events()`, `(*Application).DispatchEvent()`).
- **Security, DTOs & Persistence:** `DTO` / `Validatable` (`BindDTO[T]`), `Policy[T]` / `PolicyFunc[T]` / `Gate` / `PolicyGate` (`RegisterPolicy[T]`, `Authorize`, `(*Application).Gate()`), `DB` / `Db` / `Database`, `Tx`, `Query`, `Model`, `Entity` / `TableEntity` / `BaseEntity`, `Observer` / `BaseObserver` / `ObserverRegistry` (`(*DB).Observe`), `Repository[T]` / `BaseRepository[T]` / `Pagination[T]` (`NewRepository[T]`).
- **Frontend-Agnostic Presentation (`pkg.krewire.com/go/app/view`; `pkg.krewire.com/go/app/ui` is a deprecated alias shim):** `View`, `ViewLifecycle` / `BaseViewLifecycle`, `ViewPhase`, `RefreshMode` (`RefreshFull`, `RefreshPartial`, `RefreshStream`), `RenderResult`, `Renderer` / `RendererFunc`, `KiwRenderer`, `GoUIRenderer` / `GoComponentBuilder` (`.go` Flutter-style UI), `MarkdownRenderer` (`.md`/`.markdown`), `TUIRenderer` (`.tui`/`.term`), `IslandRenderer` (`.vue`, `.jsx`, `.tsx`, `.astro`, `.svelte`), `BladeRenderer` (`.blade.php`), `LivewireRenderer` (`.livewire.php`/`.livewire.blade.php`), `SSRFunc` / `SSRRequest` / `SSRResponse` / `HTTPSSRAdapter` / `CommandSSRAdapter` (`(*RendererRegistry).AttachSSR`), `DetectViewEngine`, `RegisterDefaultRenderers`, `RendererRegistry` (`(*Application).Renderers()`, `(*Application).UseRenderer()`, `(*Application).RenderViewResult()`).

## Example

```go
package main

import (
	"context"
	"log"

	"pkg.krewire.com/go/app/kernel"
)

type DatabaseProvider struct{}

func (d *DatabaseProvider) Register(c *app.Container) error {
	return c.Set("db", "postgres://localhost:5432/app")
}

func (d *DatabaseProvider) Boot(c *app.Container) error { return nil }

func main() {
	a := app.NewApp(&DatabaseProvider{})

	c, err := a.Build()
	if err != nil {
		log.Fatal(err)
	}
	if err := a.Start(context.Background(), c); err != nil {
		log.Fatal(err)
	}
	defer a.Stop(context.Background(), c)
}
```

## Automatic Error Handling & Logging (`pkg.krewire.com/go/app`)

Applications constructed with `app.New(app.Config{...})` automatically wire `LoggingServiceProvider`, structured `slog` logging, panic recovery, correlation IDs (`X-Request-Id`), and a debug-aware `ErrorHandler`:

- **Configuration (`pkg.krewire.com/go/app/config`)**:
  - `Debug` / `APP_DEBUG` — enables debug log level, source positions, and diagnostic error output (JSON stack/type/request or escaped HTML diagnostic page).
  - `LogDir` / `KREWIRE_LOG_DIR` — persisted error log directory (default: `data/logs`).
  - `LogLevel` / `LOG_LEVEL` — `debug`, `info`, `warn`, or `error` (defaults to `debug` when `Debug` is true, else `info`).
  - `LogFormat` / `LOG_FORMAT` — `json` (default in production) or `text`.
  - `DisableErrorFiles` — disables writing `krewire_<timestamp>_<log_id>.log` files for 5xx/panic errors (automatically disabled when `Environment` is `testing`).
- **Production vs. Debug responses**:
  - When `Debug` is `false`, 5xx and panic responses hide internal details and return a safe message with `log_id` (`X-Error-Id`). Full details are redacted and persisted to `data/logs/krewire_<timestamp>_<log_id>.log` for inspection via `krew log show <log_id>`.
  - When `Debug` is `true`, API responses include error type, path, and stack trace, and HTML responses render an escaped diagnostic page.
- **Application API**:
  - `(*Application).ErrorHandler()` / `(*Application).SetErrorHandler(h)` — read or replace the active `ErrorHandler` (also bound in DI as `"error_handler"`).
  - `(*Application).HandleError(w, r, status, err)` — delegate any HTTP error to the centralized handler.
  - `(*Application).ReportError(ctx, msg, err, attrs...) string` — log a correlated error and persist it under `LogDir`, returning the generated `log_id`.

## Scaffolding (`pkg.krewire.com/go/app/scaffold`)

Generates projects aligned with [`docs/directory-structure.md`](../directory-structure.md):

- **Single-app variants** (`app`, `cli`, `service`, `worker`, `gateway`): emit `cmd/<app>/main.go` (removing the bootstrap root `main.go`), `krewire.yaml`, multi-file `app/config/*.go` (`config.go`, `logging.go`, `config_test.go`), `app/providers/`, domain-first `app/modules/<domain>/`, `routes/`, `views/`, `public/assets/`, `lang/{en,id}/`, and root governance files (`.editorconfig`, `.gitattributes`, `.gitignore` ignoring `data/`, `.krewire/`, and `__pycache__/`, `README.md`, `SECURITY.md`, `CHANGELOG.md`).
- **Ecosystem add-ons**: `--orm` (`app/config/database.go`, `database/{migrations,seeds}/`), `--auth` (`app/middleware/auth.go`), `--mcp` (`app/modules/mcp/`), and `--docker` (`Dockerfile` targeting `./cmd/<app>`, `docker-compose.yml` mounting `./data:/app/data`, preserving existing `.env.example`).
- **Multi-app monorepo** (`VariantMonorepo`, `krew new <name> --monorepo --apps web,api`): creates `apps/<name>/` (each following the full single-app layout), `packages/shared/`, root `go.work` (no root `go.mod`), shared `deploy/docker/docker-compose.yml`, `.github/workflows/ci.yml`, `scripts/verify.sh`, `docs/index.md`, and `tests/index.md`, with `.gitignore` ignoring `**/.krewire/`, `**/data/`, and `__pycache__/`.

## Design boundary

`app` owns assembly order and lifecycle only. Domain rules stay in `model`; runtime mechanics stay in `lifecycle`. It never imports `krew`.
