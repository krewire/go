# Directory Structure Standard

This document is the single canonical directory specification for **User Applications**, **Krewire Products**, and **Krewire Libraries**. Every application and product shares one uniform, **domain-first** layout designed for real production engineering — from minimal prototypes to enterprise systems.

> **Progressive Rule**: Start with only the directories your project needs (`cmd/`, `app/config/`, `app/modules/<domain>/`, `views/`, `public/`, `data/`). Add optional directories (`api/`, `deploy/`, `tests/e2e/`, `app/jobs/`, etc.) as complexity grows — never create empty placeholder folders.

---

## 1. Complete Production Layout (User Apps & Krewire Products)

```text
<project>/
├── .github/                    # CI/CD workflows, PR/issue templates, CODEOWNERS
│   ├── workflows/
│   └── CODEOWNERS
├── .env.example                # Documented environment variable keys (committed)
├── .env                        # Local secret overrides (gitignored)
├── .editorconfig               # Shared editor formatting rules
├── .gitattributes              # Line-ending & binary file rules
├── .gitignore                  # Ignores .env, .krewire/, data/
├── go.mod                      # Go module manifest (or go.work for multi-module repos)
├── go.sum
├── krewire.yaml                # Project metadata & workload configuration
├── Makefile                    # Optional shortcut targets (build, test, lint, deploy)
├── README.md                   # Project overview & quickstart
├── CONTRIBUTING.md             # Contribution workflow
├── SECURITY.md                 # Vulnerability disclosure policy
├── CHANGELOG.md                # Release history
├── LICENSE
│
├── cmd/                        # Thin executable entry points (wire & run only)
│   ├── <app>/                  # Primary web/API server or CLI binary
│   │   └── main.go
│   └── <worker>/               # Optional dedicated worker/scheduler binary
│       └── main.go
│
├── app/                        # Domain-first application code
│   ├── config/                 # Typed configuration (pkg.krewire.com/go/config)
│   │   ├── config.go           # Struct defaults < YAML file < env overrides
│   │   ├── config_test.go
│   │   ├── app.yaml            # Optional non-secret default config
│   │   └── app.production.yaml # Optional environment override file
│   ├── providers/              # Service provider registration & lifecycle hooks
│   ├── modules/                # Vertical domain slices (business core)
│   │   └── <domain>/           # e.g., users/, orders/, billing/, notes/, agencies/
│   │       ├── entity.go       # Pure domain entities (no transport/db tags)
│   │       ├── model.go        # Data models & entity conversion helpers
│   │       ├── store.go        # Persistence port & repository implementation
│   │       ├── service.go      # Business rules, use cases, transactions
│   │       ├── handler.go      # HTTP / API / RPC handlers & request binding
│   │       ├── dto.go          # Request/response DTOs & Data conversions (generated with model/resource or `krew make dto`/`data`)
│   │       ├── policy.go       # Authorization / RBAC rules (optional)
│   │       ├── events.go       # Domain events, commands, queries (optional)
│   │       ├── module.go       # Route, job & provider registration
│   │       └── <domain>_test.go # Colocated unit tests
│   ├── middleware/             # App-specific HTTP/RPC middleware (optional)
│   ├── jobs/                   # Background workers, cron jobs, event listeners (optional)
│   ├── console/                # App-specific CLI/maintenance commands (optional)
│   ├── mail/                   # Mailable builders & notification payloads (optional)
│   └── errors/                 # Domain error codes & HTTP problem mapping (optional)
│
├── api/                        # External API & protocol contracts (optional)
│   ├── openapi.yaml            # OpenAPI / REST specification
│   ├── proto/                  # gRPC / Protobuf definitions
│   ├── graphql/                # GraphQL schemas
│   └── webhooks/               # Outgoing webhook payload schemas
│
├── database/                   # Schema evolution & sample data
│   ├── migrations/             # Ordered up/down SQL or Go migrations
│   ├── seeds/                  # Repeatable local/demo seeders
│   └── factories/              # Test and seed data factories
│
├── routes/                     # Top-level route composition (optional split)
│   ├── web.go                  # Browser SSR routes
│   ├── api.go                  # JSON / REST API routes
│   ├── webhook.go              # Incoming webhook routes
│   └── mcp.go                  # MCP tool routes (optional)
│
├── views/                      # Server-rendered UI templates (.kiw)
│   ├── layouts/                # Shared HTML document shells (Base.kiw, App.kiw)
│   ├── pages/                  # File-based & rendered pages
│   ├── components/             # Reusable scoped UI components (.kiw)
│   └── mail/                   # HTML/text email templates (optional)
│
├── resources/                  # Uncompiled frontend source assets (optional)
│   ├── ts/                     # TypeScript browser scripts (bundled to public/assets/)
│   ├── css/                    # Source stylesheets & design tokens
│   └── images/                 # Source graphics, SVGs, icons
│
├── lang/                       # Localization catalogs (i18n)
│   ├── en/*.json
│   └── id/*.json
│
├── content/                    # Markdown docs, manuscripts, or articles (optional)
│
├── public/                     # Compiled & raw static assets served verbatim
│   ├── favicon.svg
│   ├── robots.txt
│   ├── sitemap.xml
│   └── assets/                 # Bundled/hashed JS, CSS, images, fonts
│
├── deploy/                     # Deployment, container & infrastructure definitions
│   ├── docker/                 # Dockerfile, docker-compose.yml, reverse proxy configs
│   ├── k8s/                    # Kubernetes manifests or Helm charts (optional)
│   ├── systemd/                # Service unit files (optional)
│   └── infra/                  # Declarative IaC blueprints (pkg.krewire.com/go/infra)
│
├── scripts/                    # Operational automation (backup, restore, release)
│
├── docs/                       # Technical docs, ADRs, runbooks
│   ├── adr/                    # Architecture Decision Records
│   ├── api/                    # API integration guides
│   └── runbooks/               # Incident response, backup/restore, deploy guides
│
├── tests/                      # Cross-module verification pyramid
│   ├── integration/            # DB, cache, queue & API integration tests
│   ├── e2e/                    # Full end-to-end user flow tests
│   ├── fixtures/               # Shared test data & golden files
│   └── load/                   # Load & stress test profiles (optional)
│
├── data/                       # Unified runtime state (gitignored, /app/data in Docker)
│   ├── db/                     # Local SQLite databases
│   ├── media/                  # Uploaded media assets
│   ├── cache/                  # Application file-based cache
│   ├── logs/                   # Runtime logs (*.log)
│   ├── backups/                # Local database/state snapshots
│   └── app/                    # Workspaces, certificates, generated state
│
├── AGENTS.md                   # Repository instructions for coding agents (optional)
├── .mcp.json                   # MCP server configuration (optional)
├── llms.txt                    # Compact repository context index (optional)
│
└── .krewire/                   # Toolchain output & build cache (gitignored)
    └── build/
        └── cache/              # Incremental SSG depgraph & workgraph build caches
```

> **Root Convenience**: Single-service repositories may keep `Dockerfile` and `docker-compose.yml` at the repository root instead of `deploy/docker/`.

---

## 2. Non-Negotiable Architecture Rules

1. **Domain-first vertical slices**: Business logic lives inside `app/modules/<domain>/`. Avoid splitting features across horizontal `internal/{domain,service,handler}` directories.
2. **Typed configuration**: Define application defaults in `app/config/*.go` with `pkg.krewire.com/go/config` (precedence: struct defaults < YAML file < environment overrides). Keep `docker-compose.yml` limited to topology, ports, volumes, and secret injection — never duplicate app defaults there.
3. **Runtime state vs build cache**: `data/` (mounted at `/app/data`) holds runtime state only (`db/`, `media/`, `cache/`, `logs/`, `backups/`, `app/`). `.krewire/build/cache/` holds build caches only. Never mix them.
4. **Source vs compiled assets**: Put uncompiled TypeScript/CSS sources in `resources/`; output served/hashed bundles in `public/assets/`.
5. **Testing pyramid**: Keep unit tests colocated (`<domain>_test.go`); place cross-module integration, E2E, fixtures, and load tests under `tests/`.
6. **Contracts & governance**: Publish external schemas under `api/`, ADRs & operational runbooks under `docs/{adr,runbooks}/`, and CI/CD + ownership under `.github/`.
7. **No `src/` in Go**: Packages live at module root or domain folders; executables live strictly under `cmd/<app>/`.
8. **Localization**: Store i18n JSON catalogs under `lang/<locale>/*.json`.
9. **Zero lateral product imports**: First-party products communicate only via APIs, OIDC, or async events.

---

## 3. Krewire Products Alignment Map

| Product | Current Domain Layout | Target Domain-First Layout |
|---|---|---|
| `auth/` | `account/`, `audit/`, `delegation/`, `device/`, `identity/`, `rbac/`, `session/`, `sso/`, `webauth/`, `middleware/`, `server/` | `app/config/`, `app/modules/{account,audit,delegation,device,identity,rbac,session,sso,webauth}/`, `app/middleware/`, `routes/`, `views/`, `database/`, `deploy/` |
| `cloud/` | `agentruntime/`, `api/`, `billing/`, `compliance/`, `controlplane/`, `gateway/`, `mtls/`, `runner/`, `secrets/`, `supervisor/` | `app/config/`, `app/modules/{agentruntime,billing,compliance,controlplane,gateway,mtls,runner,secrets,supervisor}/`, `api/`, `routes/`, `views/`, `database/`, `deploy/` |
| `dash/` | `app/config/`, `agencies/`, `notes/`, `landing/`, `views/`, `data/` | `app/config/`, `app/modules/{agencies,notes,media}/`, `routes/`, `views/`, `database/`, `deploy/` (remove legacy `storage/`) |
| `note/` | `store/`, `views/`, `cmd/` | `app/config/`, `app/modules/notes/`, `routes/`, `views/`, `database/`, `deploy/` |
| `course/` | `app/`, `cmd/`, `content/`, `docs/`, `public/`, `views/` | Already aligned (`app/modules/<domain>/`); standardize `app/config/`, `database/`, `tests/` |
| `krewire.com/` | `components/`, `layouts/`, `pages/`, `lang/`, `mcp/`, `public/`, `web/` | Move templates to `views/{components,layouts,pages}/`, keep `lang/`, `public/`, `cmd/`, `app/config/`, `app/modules/mcp/`, `deploy/` |

---

## 4. Krewire Libraries Structure (Polyglot Standard)

Every library repository follows `<lang>/<capability>/<submodule>/` with native manifests and zero product-specific names:

- **Go (`go/`)** — one `go.mod` per module, `go.work` at repo root (no root `go.mod`, no `src/`):
  - **Ecosystem contracts**: `core/` (`errors`, `model`, `env`, `log`, `service`, `runner`, `lifecycle`, `plugin`, `version`)
  - **Configuration & utilities**: `config/`, `util/` (`id`, `money`, `pagination`, `functional`)
  - **Persistence & caching**: `data/` (ORM root, `db/{sqlite,postgres,mysql,mongodb,elasticsearch,redis,search}`, `migrate`, `schema`, `repository`, `seeder`, `faker`, `fs`, `file`, `storage`, `media`), `cache/`
  - **Web & presentation**: `web/`, `ui/`, `tui/`
  - **Security & quality**: `security/`, `observability/`, `testing/`
  - **Execution & communication**: `async/` (`bus`, `feature`, `lock`, `process`, `queue`, `resilience`, `schedule`, `task`, `worker`, `workflow`), `messaging/` (`broadcast`, `collab`, `event`, `mail`, `notification`, `sms`, `webhook`), `runtime/`, `infra/`
  - **AI & protocols**: `ai/`, `mcp/`
  - **Composite runtime**: `app/`
- **TypeScript (`ts/`)** — npm workspaces `<capability>/src/*.ts` → `dist/`, strict ESM (`package.json`, `tsconfig.base.json`): `ai`, `app`, `core`, `mcp`, `security`, `test`, `tui`, `ui`, `web`.
- **Rust (`rs/`)** — Cargo workspace `<capability>/<submodule>/`, root `Cargo.toml`: `core/{bridge,config,env,errors,log}`, `mcp/src`, `security/{http,validation}`, `web/src`.
- **PHP (`php/`)** — PSR-4 packages `<capability>/<submodule>/`, root `composer.json` + `tests/`: `core/{bridge,config,env,errors,log}`, `mcp/src`, `security/{http,validation}`, `web/src`.
- **Python (`py/`)** — namespace packages `<capability>/`, root `pyproject.toml` + `tests/`: `ai`, `core`, `web`.

---

## Monorepo Standard (Multiple Applications)

When a repository contains **more than one independently deployable application**, use the monorepo layout instead of mixing multiple apps at the repository root:

```text
<monorepo>/
├── .github/                  # Shared CI workflows & CODEOWNERS
├── .editorconfig
├── .gitattributes
├── .gitignore
├── go.work                   # Coordinates Go modules across apps/ and packages/ (no root go.mod)
├── krewire.yaml              # Workspace-level metadata & shared settings
├── README.md
├── SECURITY.md
├── CHANGELOG.md
├── LICENSE
├── apps/                     # Each app follows the full single-app domain-first standard
│   ├── <app-a>/
│   │   ├── go.mod
│   │   ├── krewire.yaml
│   │   ├── cmd/<app-a>/main.go
│   │   ├── app/{config/*.go,modules/<domain>/}
│   │   ├── routes/
│   │   ├── views/{layouts,pages,components}/
│   │   ├── public/
│   │   ├── content/          # Optional (docs, books, static sites)
│   │   └── data/             # Runtime state (gitignored)
│   └── <app-b>/
│       └── ...
├── packages/                 # Shared internal libraries (never import apps/)
│   └── <pkg>/
│       └── go.mod
├── deploy/                   # Shared deployment configs (docker/, k8s/, systemd/, infra/)
├── scripts/                  # Workspace-wide helper scripts
├── docs/                     # Workspace-level ADRs, runbooks, architecture docs
└── tests/                    # Cross-app integration & E2E suites
```

### Monorepo Invariants

1. **Isolation**: Each `apps/<name>/` owns its own `cmd/`, `app/config/*.go`, `app/modules/`, `views/`, `public/`, `data/`, and manifest (`go.mod` / `package.json`).
2. **Downward Sharing**: Shared code lives in `packages/<name>/`. Apps may import `packages/`; packages never import `apps/`, and sibling apps do not laterally import each other.
3. **Workspace Coordination**: Use `go.work` at the monorepo root with no root `go.mod`. Shared deployment topology, cross-app tests, and automation scripts belong at root (`deploy/`, `tests/`, `scripts/`).
4. **Build & Runtime Isolation**: Each app keeps its own `data/` (mounted at `/app/data`) and `.krewire/build/cache/` (gitignored).
