# Krewire Packages — Technical Reference

Comprehensive catalog and architectural guide for all 17 Go domain modules in `pkg.krewire.com/go` (repository `github.com/krewire/go`).

---

## 1. Architectural Scope Levels: Go Modules vs. Go Packages

To adhere strictly to standard Golang idioms and the Krewire Scope Model (`model/scope.go`), the ecosystem enforces explicit distinctions across architectural levels:

$$\text{Workspace} \supset \text{Module} \supset \text{Domain / Package} \supset \text{Service} \supset \text{Unit}$$

- **Workspace (`go.work`)**:
  - The multi-repository development workspace at the repository hub root (`https://github.com/krewire`).
  - Unifies all 11 ecosystem repositories with seamless local cross-module dependency resolution.
- **Go Module (`go.mod`)**:
  - The canonical unit of versioning (Semantic Versioning `vX.Y.Z`), external dependency tracking, and independent distribution.
  - Each ecosystem platform repository (`krewire`, `krew`, `cloud`, `auth`, `dash`, `ui`, `tui`, `internal`, `krewire.com`, `krewire.github.io`) is an independent Go Module with its own `go.mod`.
- **Go Package (`package <name>`)**:
  - A directory of Go source files sharing the same `package <name>` declaration.
  - Every library under `krewire/*` (`web`, `orm`, `cache`, `model`, `errs`, etc.) is a **Go Package**, *not* a separate Go module. Consumers import them under the `github.com/krewire/krewire` module namespace:
    ```go
    import (
        "pkg.krewire.com/go/web"
        "pkg.krewire.com/go/data/orm"
        "pkg.krewire.com/go/core/model"
    )
    ```
- **Service (`ScopeService`)**:
  - An executable application or deployable runtime component (e.g. `cmd/ai`, `krew`).
- **Unit (`ScopeUnit`)**:
  - The smallest cohesive code element inside a package (a Go function, struct, interface, or single file).

---

## 2. Architecture & Layering Invariants

All domain packages strictly conform to the downward-only dependency hierarchy described in [Architecture & Layering](../foundation/architecture.md):

```text
krew ──► Domain Modules ──► model, errs ──► Go Standard Library
```

1. **Strict Downward-Only**: Packages at higher layers import lower layers; lower layers (`model`, `errs`) never import domain packages.
2. **Standard-Library-First**: Foundational packages depend primarily on the Go standard library.
3. **Pure-Go Invariant**: All packages compile with `CGO_ENABLED=0` without native C dependencies.

---

## 3. Package Domains & Reference Guides

### A. [Core & Control Plane](./core/model.md)
The bedrock runtime executor, declarative domain models, application container, and diagnostics:
- [Execution & Lifecycle Supervision (`lifecycle`)](./lifecycle.md)
- [Declarative Models & Workload Matrix (`model`)](./model.md)
- [Errors & Diagnostic Exit Codes (`errs`)](./errs.md)
- [Workload Observability & Diagnostics (`observe`)](./observe.md)
- [Environment Resolution & Structured Logging (`env`, `log`)](./log.md)
- [Ecosystem Versioning & Signature (`version`)](./version.md)
- [Application Assembly & Container (`app`)](./app.md)

### B. [Web & Client Runtime](./web-runtime/web.md)
Fullstack web routing, component templates, static site generation, and interactive client WebAssembly:
- [HTTP Router, SSG, SSR & Gateway (`web`)](./web.md)
- [Typed Service Contracts, OpenAPI & Compatibility (`apicontract`)](./apicontract.md)
- [WebAssembly VDOM Engine (`runtime`)](./runtime.md)
- [Asset Management & Bundling Pipeline (`assets`)](./assets.md)
- [Markdown Content & Book Compiler (`book`)](./book.md)

### C. [System, Security & Storage](./system/security-and-auth.md)
Defensive security, configuration parsing, and persistence abstractions:
- [Security Defaults & Authentication (`sec`, `auth`)](./sec.md)
- [Declarative Config & Struct Validation (`config`, `validation`)](./config.md)
- [Object Storage & Testable Filesystem (`storage`, `fs`, `file`)](./storage.md)

### D. [Platform, AI & Utilities](./platform/cloud.md)
Cloud orchestration, AI capabilities, testing infrastructure, and modular utilities:
- [Native AI SDK (`ai`, in `krewire/agent`)](./ai.md)
- [AI-Native Toolchain Contract (`toolchain`)](./toolchain.md)
- [Cloud Orchestration & Infra Blueprints (`cloud`)](./cloud.md)
  - [Local Application Host & Topology Orchestrator (`cloud/apphost`)](./apphost.md)
  - [Infrastructure Engine: Plan, Apply, Drift & Providers (`cloud/infra`)](../workloads/infra.md)
- [Workspace Graph & Affected-Task Engine (`workgraph`)](./workgraph.md)
- [Test Harness & Browser Automation (`testing`)](./testing.md)
- [Caching, Redis & ORM (`cache`, `redis`, `orm`)](./orm.md)
- [Mail Delivery & Commerce (`mail`, `commerce`)](./mail.md)
- [Team Collaboration & Policies (`collab`)](./collab.md)
- [Hub, Resilience, Markdown, Functional, i18n (`utilities`)](./platform/utilities.md)

---

## 4. Comprehensive Core Module Catalog (Core Modules in `pkg.krewire.com/go`)

One row per `go.work` Core module (subpackage rows such as `cloud/apphost` are allowed). Counts and import paths are generated in the [Core Module Inventory](./inventory.md); `conformance/docscheck` fails when this table and `go.work` disagree.

| Package | Documentation | Focus |
|---|---|---|
| `ai` | [`ai.md`](./ai.md) | AI SDK (`ai/core`), providers, agents, memory, personas, tools, and AI conformance |
| `api` | [`api.md`](./api.md) | API surface: typed service contracts (`api/contract`) and Niaga commerce (`api/commerce`) |
| `api/commerce` | [`commerce.md`](./commerce.md) | Provider-neutral payments: integer money, status-confirmed settlement, refunds, invoice IDs, Midtrans adapter |
| `api/commerce/whatsapp` | [`whatsapp.md`](./whatsapp.md) | WhatsApp customer-service channel: Cloud API adapter, shared inbox, opt-in broadcasts, outbox with dead-letter |
| `api/contract` | [`apicontract.md`](./apicontract.md) | Typed service contracts, OpenAPI 3.1, typed clients, compatibility checks |
| `app` | [`app.md`](./app.md) | Application container, dependency injection, and service provider lifecycle |
| `async` | [`async.md`](./async.md) | Asynchronous work: queues, tasks, schedules, workflows, processes, feature flags, and resilience policies |
| `async/resilience` | [`resilience.md`](./resilience.md) | Retry policies with exponential backoff and circuit breakers |
| `cloud` | [`cloud.md`](./cloud.md) | Cloud execution plane: runners, microservices, workers, infra blueprints; [`cloud/apphost`](./apphost.md) local topology orchestrator; [`cloud/infra`](../workloads/infra.md) plan/apply/drift engine with versioned provider contract |
| `core` | [`core.md`](./core.md) | Foundation: app container, config, env, errors, lifecycle, logging, model, plugin, resolver, version |
| `core/config` | [`config.md`](./config.md) | Declarative configuration loader (zero-configuration conventions), `.env`, environment overlays |
| `core/env` | [`env.md`](./env.md) | Target environment resolution (`local`, `production`, `testing`) |
| `core/errors` | [`errs.md`](./errs.md) | POSIX exit codes, diagnostic attributes, and stack traces |
| `core/functional` | [`functional.md`](./functional.md) | Generic closure-based utilities (`Map`, `Filter`, `Reduce`, `Chunk`, `Find`) |
| `core/lifecycle` | [`lifecycle.md`](./lifecycle.md) | Workload execution dispatch, registry resolution, and supervisor lifecycle |
| `core/log` | [`log.md`](./log.md) | Structured `slog` logging tailored to environments and source tagging |
| `core/model` | [`model.md`](./model.md) | Pure data models, workload matrix, scopes, tiers, and opt-in rules |
| `core/version` | [`version.md`](./version.md) | Semantic versioning, compatibility checks, and build watermark signature |
| `data` | [`data.md`](./data.md) | Data access: ORM, SQLite/Postgres/MySQL/Redis drivers, cache, storage, filesystem |
| `data/cache` | [`cache.md`](./cache.md) | Multi-driver caching (Memory, File, Redis/Valkey, Memcached) with TTL eviction |
| `data/file` | [`file.md`](./file.md) | File-oriented operations, safe paths, and atomic replacement |
| `data/fs` | [`fs.md`](./fs.md) | Testable filesystem abstraction boundary |
| `data/orm` | [`orm.md`](./orm.md) | Pure-Go multi-driver ORM & SQL Query Builder (SQLite, Postgres, MySQL); opt-in SQLite driver (`orm/sqlite`) and migration runner (`orm/migrate`) |
| `data/storage` | [`storage.md`](./storage.md) | Backend-independent object storage (disk, memory, cloud) |
| `devtools` | [`devtools.md`](./devtools.md) | Developer tooling: AI-native toolchain, project templates, and the test-only conformance suite (`devtools/conformance`, see [`conformance.md`](./conformance.md)) |
| `devtools/templates` | [`templates.md`](./templates.md) | Embedded project starters ([store](../templates/store.md)) and their renderer |
| `devtools/toolchain/contract` | [`toolchain.md`](./toolchain.md) | AI-native toolchain contract: project context, task briefs, policy, engine adapter protocol, governed workflow, evidence reports |
| `mcp` | [`mcp.md`](./mcp.md) | Model Context Protocol transports (`mcp/transport`) |
| `messaging` | [`messaging.md`](./messaging.md) | Messaging: mail and marketing mail, SMS, notifications, events, broadcast, and team collaboration |
| `messaging/collab` | [`collab.md`](./collab.md) | Team membership, hierarchical roles, and per-environment deploy policies |
| `messaging/mail` | [`mail.md`](./mail.md) | Multi-driver email delivery system (SMTP, Resend, SendGrid, Postmark, Memory) |
| `observability` | [`observability.md`](./observability.md) | Cross-workload telemetry contract (`observability/telemetry`) |
| `observability/telemetry` | [`observe.md`](./observe.md) | Cross-workload observability contract: W3C trace context, redacting logs, bounded metrics, health probes, diagnostics bundle |
| `runtime` | [`runtime.md`](./runtime.md) | Client WebAssembly VDOM engine, component mounting, reactive widgets |
| `runtime/workgraph` | [`workgraph.md`](./workgraph.md) | Workspace graph (`go.work`), affected-task selection, deterministic task ordering |
| `security` | [`security.md`](./security.md) | Security: HTTP defenses (`security/http`), auth (identity, RBAC, SSO, authz, audit), crypto, and validation |
| `security/auth` | [`auth.md`](./auth.md) | Basic Authentication, JWT, identity, claims, and HTTP errors |
| `security/auth/authz` | [`authz.md`](./authz.md) | Resource-scoped authorization: policies, deterministic evaluator, `sec`/`web` enforcement, audit decisions |
| `security/http` | [`sec.md`](./sec.md) | Security middleware, policies, SSRF validation, and PII masking |
| `security/validation` | [`validation.md`](./validation.md) | Struct-tag validation and extensible rules |
| `testing` | [`testing.md`](./testing.md) | Test assertions, HTTP testing harnesses, headless browser automation |
| `tui` | [`tui.md`](./tui.md) | Terminal UI toolkit and terminal primitives (`tui/term`) |
| `ui` | [`ui.md`](./ui.md) | Krewire UI: components, `.kiw` templates (`ui/kiw`), styles, and the browser runtime |
| `web` | [`web.md`](./web.md) | HTTP router, middleware stack, SSG, SSR, HMR, and API Gateway |
| `web/assets` | [`assets.md`](./assets.md) | Static asset pipeline, bundling, minification, and fingerprinting |
| `web/docs` | [`book.md`](./book.md) | Markdown content compiler: chapters, TOC, search, and book-shaped sites |
| `web/i18n` | [`i18n.md`](./i18n.md) | Internationalization, localized message catalogs, pluralization, middleware |
| `web/markdown` | [`markdown.md`](./markdown.md) | Markdown-to-HTML rendering and relative link prefixing |
| `web/router` | [`router.md`](./router.md) | Standalone stdlib HTTP router: params, groups, middleware, named routes |

---

## 5. Sibling Domain Packages & Repositories

Domain components in this workspace's UI modules and in dedicated sibling repositories. The former `ui`, `tui`, and `hub` repositories no longer exist; their code lives in this repository.

| Component | Repository | Focus |
|---|---|---|
| **UI Components** | [`pkg.krewire.com/go/ui`](https://github.com/krewire/go/tree/main/ui) (`ui/` in this repository) | 66 clean, modern `.kiw` UI components, Model C Go package distribution (`ui/components`, `ui/styles`) |
| **.kiw Compiler** | [`pkg.krewire.com/go/ui/kiw`](https://github.com/krewire/go/tree/main/ui/kiw) (`ui/kiw` in this repository) | Single-File Component (.kiw) AST parser, desugarer, and template engine |
| **Terminal UI** | [`pkg.krewire.com/go/tui`](https://github.com/krewire/go/tree/main/tui) (`tui/` in this repository) | Lightweight pure-Go TUI toolkit and command dispatching (`tui`, `tui/term`) |
| **AI SDK** ([`ai.md`](./ai.md)) | [`github.com/krewire/agent/core`](https://github.com/krewire/agent) | Native AI SDK: providers, streaming, tools, schema, object generation |
| **Drivers and plugin registry** ([`hub.md`](./hub.md), [`redis.md`](./redis.md)) | `data/*` and `devtools/resolver`, `core/plugin` in this repository (formerly `github.com/krewire/hub`) | Database drivers (`data/mysql`, `data/postgres`, `data/sqlite`, `data/redis`) and the package resolver/plugin registry |
| **Developer Toolchain** | [`github.com/krewire/krew`](https://github.com/krewire/krew) | Unified developer CLI, code generator, migrations, and autonomous agent runtime |
