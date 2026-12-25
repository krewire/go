# Krewire Go Libraries — Module Reference

Reference catalog for all **18 public Go domain modules** declared in `go.work` under `pkg.krewire.com/go/*` (`CGO_ENABLED=0`, MIT licensed).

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

## 2. Domain Module Catalog (18 Public `go.work` Modules)

See [inventory.md](./inventory.md) for module details and [directory-structure.md](../directory-structure.md) for the canonical domain-first layout.

| Module | Import Root | Key Submodules |
|---|---|---|
| `core` | `pkg.krewire.com/go/core` | `env`, `errors`, `lifecycle`, `log`, `model`, `plugin`, `version` |
| `util` | `pkg.krewire.com/go/util` | `functional`, `id`, `money`, `pagination` |
| `config` | `pkg.krewire.com/go/config` | Typed YAML/env config loader and precedence helpers |
| `cache` | `pkg.krewire.com/go/cache` | Memory, file, Redis, and Memcached cache drivers |
| `security` | `pkg.krewire.com/go/security` | `auth` (`identity`, `sso`, `webauth`, `rbac`, `audit`), `crypto`, `http`, `license`, `validation` |
| `data` | `pkg.krewire.com/go/data` | ORM root, `db/{sqlite,postgres,mysql,mongodb,elasticsearch,redis,search}`, `faker`, `file`, `fs`, `media`, `migrate`, `repository`, `schema`, `seeder`, `storage` |
| `web` | `pkg.krewire.com/go/web` | `assets`, `contract`, `docs`, `i18n`, `inertia`, `markdown`, `router`, `server` (`ssg`, `gateway`, `landing`, `qr`), `vanity` |
| `ui` | `pkg.krewire.com/go/ui` | `components` (`.kiw`), `core`, `dsl`, `editors`, `form`, `kiw`, `node`, `pages`, `panel`, `styles`, `ts`, `widget` |
| `tui` | `pkg.krewire.com/go/tui` | `core` (`prompt`, 6 output modes: `--colored`, `--plain`, `--ui`, `--json`, `--agent`, `--compact`), `screen`, `term` |
| `testing` | `pkg.krewire.com/go/testing` | BDD/assertions, `browser`, `gotest`, `http`, `mutate`, `perturb`, `quarantine`, `synctime`, `ui` |
| `app` | `pkg.krewire.com/go/app` | `config`, `data`, `http` (centralized debug-aware `ErrorHandler`), `infra`, `kernel`, `mail`, `scaffold`, `security`, `testkit`, `tui`, `ui`, `worker`, `LoggingServiceProvider` |
| `async` | `pkg.krewire.com/go/async` | `bus`, `feature`, `lock`, `process`, `queue`, `resilience`, `schedule`, `task`, `worker`, `workflow` |
| `messaging` | `pkg.krewire.com/go/messaging` | `broadcast`, `collab`, `event`, `mail` (`marketing`), `notification`, `sms`, `webhook` |
| `observability` | `pkg.krewire.com/go/observability` | `telemetry` (structured logs, file persistence in `data/logs/`, metrics, traces, health probes) |
| `runtime` | `pkg.krewire.com/go/runtime` | `wasm`, `workgraph` |
| `infra` | `pkg.krewire.com/go/infra` | `conformance`, `contract`, `deploy`, `engine`, `providers/localfile`, `store` |
| `ai` | `pkg.krewire.com/go/ai` | `conformance`, `core`, `memory`, `persona`, `providers`, `sdlc`, `tools` |
| `mcp` | `pkg.krewire.com/go/mcp` | Model Context Protocol server and client helpers |

> Internal tooling packages live under `go/internal/devtools` (not part of the public module surface).

---

## 3. Detailed Package Guides

- **Core, Config & Utilities**: [`core/model.md`](./core/model.md), [`lifecycle.md`](./lifecycle.md), [`model.md`](./model.md), [`errs.md`](./errs.md), [`log.md`](./log.md), [`env.md`](./env.md), [`config.md`](./config.md), [`util.md`](./util.md), [`version.md`](./version.md), [`observe.md`](./observe.md)
- **App Runtime & Tooling**: [`app.md`](./app.md), [`infra.md`](./infra.md), [`toolchain.md`](./toolchain.md), [`workgraph.md`](./workgraph.md), [`testing.md`](./testing.md), [`templates.md`](./templates.md), [`conformance.md`](./conformance.md)
- **Web, UI & TUI**: [`web-runtime/web.md`](./web-runtime/web.md), [`web.md`](./web.md), [`router.md`](./router.md), [`assets.md`](./assets.md), [`book.md`](./book.md), [`markdown.md`](./markdown.md), [`i18n.md`](./i18n.md), [`apicontract.md`](./apicontract.md), [`kiw.md`](./kiw.md), [`tui.md`](./tui.md), [`term.md`](./term.md)
- **Security & Data**: [`system/security-and-auth.md`](./system/security-and-auth.md), [`sec.md`](./sec.md), [`auth.md`](./auth.md), [`authz.md`](./authz.md), [`validation.md`](./validation.md), [`orm.md`](./orm.md), [`storage.md`](./storage.md), [`fs.md`](./fs.md), [`file.md`](./file.md), [`cache.md`](./cache.md), [`redis.md`](./redis.md)
- **AI, Async & Messaging**: [`ai.md`](./ai.md), [`async.md`](./async.md), [`mail.md`](./mail.md), [`messaging.md`](./messaging.md), [`whatsapp.md`](./whatsapp.md), [`collab.md`](./collab.md), [`resilience.md`](./resilience.md), [`mcp.md`](./mcp.md)
