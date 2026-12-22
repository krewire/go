# `core`

Import: `pkg.krewire.com/go/core`

Module overview for the `core` Core module (a `go.work` member). Import its packages individually; the module root itself has no Go package.

Package and module counts are generated in the [module inventory](./inventory.md).

## Packages

| Package | Summary | Reference |
|---|---|---|
| `pkg.krewire.com/go/core/app` | Package app provides the Krewire app container: a typed dependency container and service-provider assembly (KWF-D1CNT). | — |
| `pkg.krewire.com/go/core/config` | Package config provides typed configuration loading from YAML files with environment-variable overlay for the Krewire ecosystem. | [config](./config.md) |
| `pkg.krewire.com/go/core/discovery` | Package discovery defines the service-discovery read contract shared by the packages that resolve upstreams (for example the web API gateway) and the packages that implement a registry (cloud/service/registry and its backends). | — |
| `pkg.krewire.com/go/core/env` | Package env defines the target environments a Krewire workload runs in and how they are resolved from configuration. | [env](./env.md) |
| `pkg.krewire.com/go/core/errors` | — | [errs](./errs.md) |
| `pkg.krewire.com/go/core/functional` | Package functional provides small, generic function-composition utilities. | [functional](./functional.md) |
| `pkg.krewire.com/go/core/lifecycle` | Package lifecycle provides the imperative control plane that boots, supervises, and executes projects: Kernel, Registry, Executor, and Supervisor. | [lifecycle](./lifecycle.md) |
| `pkg.krewire.com/go/core/lifecycle/handoff` | Package handoff passes listening sockets to a successor process for zero-downtime restarts (contracts HAND-* and architecture.md §5 in docs/foundation/phase1). | — |
| `pkg.krewire.com/go/core/log` | Package log configures the process-wide structured logger and renders errors into it. | [log](./log.md) |
| `pkg.krewire.com/go/core/model` | — | [model](./model.md) |
| `pkg.krewire.com/go/core/plugin` | — | — |
| `pkg.krewire.com/go/core/runner` | Package runner defines the runtime contract for Krewire workloads. | — |
| `pkg.krewire.com/go/core/service` | Package service defines contracts for application service providers. | — |
| `pkg.krewire.com/go/core/version` | — | [version](./version.md) |
