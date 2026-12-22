# Core Module Inventory

<!-- Generated from go.work by conformance/docscheck. Do not edit by hand.
     Regenerate: cd conformance && DOCSCHECK_UPDATE=1 go test ./docscheck -run TestModuleInventory -->

This is the single source for Core module and package counts. `go.work` declares **36 Core modules** containing **126 Go packages** (directories with non-test Go files, excluding `testdata`), plus **7 sibling modules** resolved from neighbouring repositories.

| Module | Import path | Packages | Reference |
|---|---|---:|---|
| `apicontract` | `pkg.krewire.com/go/api/contract` | 9 | [apicontract](./apicontract.md) |
| `app` | `pkg.krewire.com/go/core/app` | 1 | [app](./app.md) |
| `assets` | `pkg.krewire.com/go/web/assets` | 1 | [assets](./assets.md) |
| `auth` | `pkg.krewire.com/go/security/auth` | 2 | [auth](./auth.md) |
| `book` | `pkg.krewire.com/go/web/docs` | 2 | [book](./book.md) |
| `cache` | `pkg.krewire.com/go/data/cache` | 1 | [cache](./cache.md) |
| `cloud` | `pkg.krewire.com/go/cloud` | 20 | [cloud](./cloud.md) |
| `collab` | `pkg.krewire.com/go/messaging/collab` | 1 | [collab](./collab.md) |
| `commerce` | `pkg.krewire.com/go/api/commerce` | 6 | [commerce](./commerce.md) |
| `config` | `pkg.krewire.com/go/core/config` | 1 | [config](./config.md) |
| `conformance` | `pkg.krewire.com/go/devtools/conformance` | 12 | [conformance](./conformance.md) |
| `env` | `pkg.krewire.com/go/core/env` | 1 | [env](./env.md) |
| `errs` | `pkg.krewire.com/go/core/errors` | 1 | [errs](./errs.md) |
| `file` | `pkg.krewire.com/go/data/file` | 1 | [file](./file.md) |
| `fs` | `pkg.krewire.com/go/data/fs` | 1 | [fs](./fs.md) |
| `functional` | `pkg.krewire.com/go/core/functional` | 1 | [functional](./functional.md) |
| `i18n` | `pkg.krewire.com/go/web/i18n` | 1 | [i18n](./i18n.md) |
| `lifecycle` | `pkg.krewire.com/go/core/lifecycle` | 2 | [lifecycle](./lifecycle.md) |
| `log` | `pkg.krewire.com/go/core/log` | 1 | [log](./log.md) |
| `mail` | `pkg.krewire.com/go/messaging/mail` | 2 | [mail](./mail.md) |
| `markdown` | `pkg.krewire.com/go/web/markdown` | 1 | [markdown](./markdown.md) |
| `model` | `pkg.krewire.com/go/core/model` | 1 | [model](./model.md) |
| `observe` | `pkg.krewire.com/go/observability/telemetry` | 1 | [observe](./observe.md) |
| `orm` | `pkg.krewire.com/go/data/orm` | 8 | [orm](./orm.md) |
| `resilience` | `pkg.krewire.com/go/async/resilience` | 1 | [resilience](./resilience.md) |
| `router` | `pkg.krewire.com/go/web/router` | 1 | [router](./router.md) |
| `runtime` | `pkg.krewire.com/go/runtime` | 12 | [runtime](./runtime.md) |
| `sec` | `pkg.krewire.com/go/security/http` | 1 | [sec](./sec.md) |
| `storage` | `pkg.krewire.com/go/data/storage` | 1 | [storage](./storage.md) |
| `templates` | `pkg.krewire.com/go/devtools/templates` | 1 | [templates](./templates.md) |
| `testing` | `pkg.krewire.com/go/testing` | 8 | [testing](./testing.md) |
| `toolchain` | `pkg.krewire.com/go/devtools/toolchain` | 9 | [toolchain](./toolchain.md) |
| `validation` | `pkg.krewire.com/go/security/validation` | 2 | [validation](./validation.md) |
| `version` | `pkg.krewire.com/go/core/version` | 1 | [version](./version.md) |
| `web` | `pkg.krewire.com/go/web` | 8 | [web](./web.md) |
| `workgraph` | `pkg.krewire.com/go/runtime/workgraph` | 3 | [workgraph](./workgraph.md) |

## Sibling workspace modules

These are `go.work` members that live in other repositories. They are not Core modules; the [source distribution](../foundation/release-and-compatibility.md#11-source-distribution-contract-workspace-complete) bundles them.

- `../hub/mysql`
- `../hub/postgres`
- `../hub/redis`
- `../hub/sqlite`
- `../ui/core`
- `../ui/kiw`
- `../ui/node`
