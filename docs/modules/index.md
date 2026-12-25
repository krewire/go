# Krewire Go Libraries — Module Reference

Reference catalog for all **17 Go domain modules** declared in `go.work` under `pkg.krewire.com/go/*` (`CGO_ENABLED=0`, MIT licensed).

---

## 1. Architecture & Layering Invariants

All domain modules follow the downward-only layering hierarchy:

```text
User Applications → Products → krew CLI → go/app (Runtime) → Domain Modules → core/errors, core/model → Go Stdlib
```

1. **Strict Downward-Only**: Higher layers import lower layers; `core/errors` depends only on the Go standard library, and `core/model` depends only on stdlib and `core/errors`.
2. **Go-First Invariant**: All modules compile with `CGO_ENABLED=0`.
3. **One Manifest per Domain**: Each top-level domain directory has one `go.mod`, coordinated via `go.work` with no root `go.mod`.

---

## 2. Domain Module Catalog (17 `go.work` Modules)

See [inventory.md](./inventory.md) for the generated module and package counts.

| Module | Import Root | Key Submodules |
|---|---|---|
| `core` | `pkg.krewire.com/go/core` | `app`, `config`, `env`, `errors`, `functional`, `lifecycle`, `log`, `model`, `plugin`, `resolver`, `version` |
| `security` | `pkg.krewire.com/go/security` | `auth`, `crypto`, `http`, `validation` |
| `data` | `pkg.krewire.com/go/data` | `cache`, `db`, `file`, `fs`, `mysql`, `orm`, `postgres`, `redis`, `search`, `sqlite`, `storage` |
| `web` | `pkg.krewire.com/go/web` | `assets`, `docs`, `http`, `i18n`, `inertia`, `markdown`, `media`, `registry`, `router`, `server`, `svelte`, `tailwind`, `vanity`, `vue` |
| `ui` | `pkg.krewire.com/go/ui` | `components` (`.kiw`), `core`, `dsl`, `editors`, `form`, `kiw`, `node`, `pages`, `panel`, `styles`, `ts`, `widget` |
| `tui` | `pkg.krewire.com/go/tui` | `core` (`prompt`), `term` |
| `testing` | `pkg.krewire.com/go/testing` | BDD/assertions, `browser`, `gotest`, `http`, `mutate`, `perturb`, `quarantine`, `synctime`, `ui` |
| `app` | `pkg.krewire.com/go/app` | `config`, `container`, `data`, `http`, `infra`, `mail`, `scaffold`, `security`, `testkit`, `tui`, `ui`, `worker` |
| `devtools` | `pkg.krewire.com/go/internal/devtools` | `conformance`, `templates`, `toolchain` |
| `ai` | `pkg.krewire.com/go/ai` | `agent`, `boost`, `conformance`, `core`, `memory`, `persona`, `providers`, `sdlc`, `tools` |
| `mcp` | `pkg.krewire.com/go/mcp` | `transport` |
| `api` | `pkg.krewire.com/go/api` | `commerce`, `contract` |
| `async` | `pkg.krewire.com/go/async` | `feature`, `process`, `queue`, `resilience`, `schedule`, `task`, `workflow` |
| `messaging` | `pkg.krewire.com/go/messaging` | `broadcast`, `collab`, `event`, `mail`, `notification`, `sms` |
| `observability` | `pkg.krewire.com/go/observability` | `telemetry` |
| `runtime` | `pkg.krewire.com/go/runtime` | `wasm`, `workgraph` |
| `cloud` | `pkg.krewire.com/go/cloud` | `agentruntime`, `api`, `apphost`, `billing`, `builder`, `compliance`, `controlplane`, `deploy`, `gateway`, `infra`, `mtls`, `runner`, `secrets`, `service`, `storage`, `supervisor`, `worker` |

---

## 3. Detailed Package Guides

- **Core & Control Plane**: [`core/model.md`](./core/model.md), [`lifecycle.md`](./lifecycle.md), [`model.md`](./model.md), [`errs.md`](./errs.md), [`log.md`](./log.md), [`env.md`](./env.md), [`config.md`](./config.md), [`version.md`](./version.md), [`observe.md`](./observe.md)
- **Web, UI & TUI**: [`web-runtime/web.md`](./web-runtime/web.md), [`web.md`](./web.md), [`router.md`](./router.md), [`assets.md`](./assets.md), [`book.md`](./book.md), [`markdown.md`](./markdown.md), [`i18n.md`](./i18n.md), [`apicontract.md`](./apicontract.md)
- **Security & Data**: [`system/security-and-auth.md`](./system/security-and-auth.md), [`sec.md`](./sec.md), [`auth.md`](./auth.md), [`authz.md`](./authz.md), [`validation.md`](./validation.md), [`orm.md`](./orm.md), [`storage.md`](./storage.md), [`fs.md`](./fs.md), [`file.md`](./file.md), [`cache.md`](./cache.md), [`redis.md`](./redis.md)
- **Cloud, AI, Messaging & Tooling**: [`platform/cloud.md`](./platform/cloud.md), [`cloud.md`](./cloud.md), [`apphost.md`](./apphost.md), [`ai.md`](./ai.md), [`toolchain.md`](./toolchain.md), [`workgraph.md`](./workgraph.md), [`testing.md`](./testing.md), [`mail.md`](./mail.md), [`commerce.md`](./commerce.md), [`whatsapp.md`](./whatsapp.md), [`collab.md`](./collab.md), [`resilience.md`](./resilience.md), [`templates.md`](./templates.md), [`conformance.md`](./conformance.md)
