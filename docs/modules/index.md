# Krewire Go Libraries — Module Reference

Reference catalog for the **18 modules** declared in `go.work` under `pkg.krewire.com/go/*` (`CGO_ENABLED=0`, MIT licensed): 16 libraries, the `app` runtime module, and the `internal/devtools` tooling module. UI and TUI live in [`github.com/krewire/ui`](https://github.com/krewire/ui).

---

## 1. Architecture & Layering Invariants

The normative rules are in the [Dependency Policy](../foundation/dependency-policy.md):

```text
Layer 3: app, internal/devtools  ->  Layer 2: domain libraries  ->  Layer 1: core  ->  Layer 0: Go standard library
```

1. **No upward imports, no cycles**: a module imports the standard library, first-party modules on the same or a lower layer (same-layer only while the complete production-and-test graph stays acyclic), and approved official drivers from their `data/db/*` adapter package. Upward imports and direct or indirect cycles are forbidden, test imports included.
2. **Go-First Invariant**: All modules compile with `CGO_ENABLED=0`.
3. **One Manifest per Module**: Each module directory has one `go.mod`, coordinated via `go.work` with no root `go.mod`.

---

## 2. Module Catalog (18 `go.work` Modules)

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
| `testing` | `pkg.krewire.com/go/testing` | BDD/assertions, `browser`, `gotest`, `http`, `mutate`, `perturb`, `quarantine`, `synctime`, `ui` |
| `app` | `pkg.krewire.com/go/app` | `config`, `data`, `http` (centralized debug-aware `ErrorHandler`), `infra`, `kernel`, `mail`, `scaffold`, `security`, `term`, `testkit`, `view`, `worker`, `LoggingServiceProvider` |
| `async` | `pkg.krewire.com/go/async` | `bus`, `feature`, `lock`, `process`, `queue`, `resilience`, `schedule`, `task`, `worker`, `workflow` |
| `messaging` | `pkg.krewire.com/go/messaging` | `broadcast`, `collab`, `event`, `mail` (`marketing`), `notification`, `sms`, `webhook` |
| `observability` | `pkg.krewire.com/go/observability` | `telemetry` (structured logs, file persistence in `data/logs/`, metrics, traces, health probes) |
| `runtime` | `pkg.krewire.com/go/runtime` | `wasm`, `workgraph` |
| `infra` | `pkg.krewire.com/go/infra` | `conformance`, `contract`, `deploy`, `engine`, `providers/localfile`, `store` |
| `ai` | `pkg.krewire.com/go/ai` | `conformance`, `core`, `memory`, `persona`, `providers`, `sdlc`, `tools` |
| `mcp` | `pkg.krewire.com/go/mcp` | Model Context Protocol server and client helpers |
| `kiw` | `pkg.krewire.com/go/kiw` | `.kiw` template DSL: parser, desugarer, formatter, linter (standard library only; consumed by `krewire/ui` and `krew`) |
| `internal/devtools` | `pkg.krewire.com/go/internal/devtools` | Internal tooling, not public API: `conformance`, `templates`, `toolchain` |

> `core` is on contract layer 1, `app` and `internal/devtools` on layer 3, every other module on layer 2. `internal/devtools` is not part of the public module surface (Go's `internal/` rule).

---

## 3. Detailed Package Guides

- **Core, Config & Utilities**: [`core/model.md`](./core/model.md), [`lifecycle.md`](./lifecycle.md), [`model.md`](./model.md), [`errs.md`](./errs.md), [`log.md`](./log.md), [`env.md`](./env.md), [`config.md`](./config.md), [`util.md`](./util.md), [`version.md`](./version.md), [`observe.md`](./observe.md)
- **App Runtime & Tooling**: [`app.md`](./app.md), [`infra.md`](./infra.md), [`toolchain.md`](./toolchain.md), [`workgraph.md`](./workgraph.md), [`testing.md`](./testing.md), [`templates.md`](./templates.md), [`conformance.md`](./conformance.md)
- **Web, UI & TUI**: [`web-runtime/web.md`](./web-runtime/web.md), [`web.md`](./web.md), [`router.md`](./router.md), [`assets.md`](./assets.md), [`book.md`](./book.md), [`markdown.md`](./markdown.md), [`i18n.md`](./i18n.md), [`apicontract.md`](./apicontract.md), [`kiw.md`](./kiw.md), [`tui.md`](./tui.md), [`term.md`](./term.md)
- **Security & Data**: [`system/security-and-auth.md`](./system/security-and-auth.md), [`sec.md`](./sec.md), [`auth.md`](./auth.md), [`authz.md`](./authz.md), [`validation.md`](./validation.md), [`orm.md`](./orm.md), [`storage.md`](./storage.md), [`fs.md`](./fs.md), [`file.md`](./file.md), [`cache.md`](./cache.md), [`redis.md`](./redis.md)
- **AI, Async & Messaging**: [`ai.md`](./ai.md), [`async.md`](./async.md), [`mail.md`](./mail.md), [`messaging.md`](./messaging.md), [`collab.md`](./collab.md), [`resilience.md`](./resilience.md), [`mcp.md`](./mcp.md)
