# Core Module Inventory

<!-- Generated from go.work by conformance/docscheck. Do not edit by hand.
     Regenerate: cd conformance && DOCSCHECK_UPDATE=1 go test ./docscheck -run TestModuleInventory -->

This is the single source for Core module and package counts. `go.work` declares **36 Core modules** containing **126 Go packages** (directories with non-test Go files, excluding `testdata`), plus **7 sibling modules** resolved from neighbouring repositories.

| Module | Import path | Packages | Reference |
|---|---|---:|---|
| `apicontract` | `github.com/krewire/krewire/apicontract` | 9 | [apicontract](./apicontract.md) |
| `app` | `github.com/krewire/krewire/app` | 1 | [app](./app.md) |
| `assets` | `github.com/krewire/krewire/assets` | 1 | [assets](./assets.md) |
| `auth` | `github.com/krewire/krewire/auth` | 2 | [auth](./auth.md) |
| `book` | `github.com/krewire/krewire/book` | 2 | [book](./book.md) |
| `cache` | `github.com/krewire/krewire/cache` | 1 | [cache](./cache.md) |
| `cloud` | `github.com/krewire/krewire/cloud` | 20 | [cloud](./cloud.md) |
| `collab` | `github.com/krewire/krewire/collab` | 1 | [collab](./collab.md) |
| `commerce` | `github.com/krewire/krewire/commerce` | 6 | [commerce](./commerce.md) |
| `config` | `github.com/krewire/krewire/config` | 1 | [config](./config.md) |
| `conformance` | `github.com/krewire/krewire/conformance` | 12 | [conformance](./conformance.md) |
| `env` | `github.com/krewire/krewire/env` | 1 | [env](./env.md) |
| `errs` | `github.com/krewire/krewire/errs` | 1 | [errs](./errs.md) |
| `file` | `github.com/krewire/krewire/file` | 1 | [file](./file.md) |
| `fs` | `github.com/krewire/krewire/fs` | 1 | [fs](./fs.md) |
| `functional` | `github.com/krewire/krewire/functional` | 1 | [functional](./functional.md) |
| `i18n` | `github.com/krewire/krewire/i18n` | 1 | [i18n](./i18n.md) |
| `lifecycle` | `github.com/krewire/krewire/lifecycle` | 2 | [lifecycle](./lifecycle.md) |
| `log` | `github.com/krewire/krewire/log` | 1 | [log](./log.md) |
| `mail` | `github.com/krewire/krewire/mail` | 2 | [mail](./mail.md) |
| `markdown` | `github.com/krewire/krewire/markdown` | 1 | [markdown](./markdown.md) |
| `model` | `github.com/krewire/krewire/model` | 1 | [model](./model.md) |
| `observe` | `github.com/krewire/krewire/observe` | 1 | [observe](./observe.md) |
| `orm` | `github.com/krewire/krewire/orm` | 8 | [orm](./orm.md) |
| `resilience` | `github.com/krewire/krewire/resilience` | 1 | [resilience](./resilience.md) |
| `router` | `github.com/krewire/krewire/router` | 1 | [router](./router.md) |
| `runtime` | `github.com/krewire/krewire/runtime` | 12 | [runtime](./runtime.md) |
| `sec` | `github.com/krewire/krewire/sec` | 1 | [sec](./sec.md) |
| `storage` | `github.com/krewire/krewire/storage` | 1 | [storage](./storage.md) |
| `templates` | `github.com/krewire/krewire/templates` | 1 | [templates](./templates.md) |
| `testing` | `github.com/krewire/krewire/testing` | 8 | [testing](./testing.md) |
| `toolchain` | `github.com/krewire/krewire/toolchain` | 9 | [toolchain](./toolchain.md) |
| `validation` | `github.com/krewire/krewire/validation` | 2 | [validation](./validation.md) |
| `version` | `github.com/krewire/krewire/version` | 1 | [version](./version.md) |
| `web` | `github.com/krewire/krewire/web` | 8 | [web](./web.md) |
| `workgraph` | `github.com/krewire/krewire/workgraph` | 3 | [workgraph](./workgraph.md) |

## Sibling workspace modules

These are `go.work` members that live in other repositories. They are not Core modules; the [source distribution](../foundation/release-and-compatibility.md#11-source-distribution-contract-workspace-complete) bundles them.

- `../hub/mysql`
- `../hub/postgres`
- `../hub/redis`
- `../hub/sqlite`
- `../ui/core`
- `../ui/kiw`
- `../ui/node`
