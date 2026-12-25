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

## Design boundary

`app` owns assembly order and lifecycle only. Domain rules stay in `model`; runtime mechanics stay in `lifecycle`. It never imports `krew`.
