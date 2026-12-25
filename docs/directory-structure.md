# Directory Structure Standard

This document is the single canonical directory specification for **User Applications**, **Krewire Products**, and **Krewire Libraries**. Every application and product follows the same uniform, **domain-first** layout.

---

## 1. Applications & Products (Uniform Domain-First Layout)

User applications created with `krew new` and first-party Krewire products (`auth/`, `cloud/`, `dash/`, `note/`, `course/`, `krewire.com/`, `krewire.github.io/`) share one layout:

```text
<project>/
├── go.mod                      # Module manifest (or go.work for multi-module repos)
├── go.sum
├── krewire.yaml                # Project metadata & workload settings
├── .env.example                # Documented environment variable keys (committed)
├── .env                        # Local secret overrides (gitignored)
├── .gitignore                  # Ignores .env, .krewire/, data/
├── Dockerfile                  # Container image definition
├── docker-compose.yml          # Topology, ports, volumes, and secret injection only
│
├── cmd/                        # Thin executable entry points (wire & run only)
│   └── <app>/
│       └── main.go
│
├── app/                        # Domain-first application code (single home)
│   ├── config/                 # Typed configuration (pkg.krewire.com/go/config)
│   │   ├── config.go           # Struct defaults < YAML file < env overrides
│   │   └── config_test.go
│   ├── modules/                # Vertical domain slices
│   │   └── <domain>/           # e.g., users/, billing/, notes/, agencies/
│   │       ├── model.go        # Domain entities & ORM models
│   │       ├── store.go        # Persistence port & repository implementation
│   │       ├── service.go      # Business rules & use cases
│   │       ├── handler.go      # HTTP / API / RPC handlers
│   │       ├── module.go       # Route & provider registration
│   │       └── <domain>_test.go
│   ├── middleware/             # App-specific HTTP/RPC middleware (optional)
│   └── jobs/                   # Background workers, cron tasks, listeners (optional)
│
├── database/                   # Schema evolution & sample data
│   ├── migrations/             # Ordered up/down SQL or Go migrations
│   ├── seeds/                  # Demo and local seeders
│   └── factories/              # Test and seed factories
│
├── routes/                     # Route composition (optional split for larger apps)
│   ├── web.go                  # Browser SSR routes
│   ├── api.go                  # JSON / REST API routes
│   └── mcp.go                  # MCP tool routes (optional)
│
├── views/                      # .kiw templates & UI presentation
│   ├── layouts/                # Shared document shells (Base.kiw, App.kiw)
│   ├── pages/                  # File-based & rendered pages
│   └── components/             # Reusable scoped UI components (.kiw)
│
├── lang/                       # Localization catalogs
│   ├── en/*.json
│   └── id/*.json
│
├── content/                    # Markdown docs, manuscripts, or articles (optional)
│
├── public/                     # Uncompiled static assets served verbatim
│   ├── favicon.svg
│   ├── robots.txt
│   └── assets/                 # Client scripts, stylesheets, images
│
├── data/                       # Unified runtime state (gitignored, /app/data in Docker)
│   ├── db/                     # Local SQLite databases
│   ├── media/                  # Uploaded media files
│   ├── cache/                  # Application file-based cache
│   ├── logs/                   # Runtime logs (*.log)
│   └── app/                    # Workspaces, certificates, generated runtime state
│
├── docs/                       # Technical documentation
├── tests/                      # Cross-module integration & E2E tests (optional)
│
└── .krewire/                   # Toolchain output & build cache (gitignored)
    └── build/
        └── cache/              # Incremental SSG depgraph & workgraph build caches
```

### Core Rules

1. **Domain-first vertical slices**: Place domain logic in `app/modules/<domain>/` (`model.go`, `store.go`, `service.go`, `handler.go`, `module.go`, `<domain>_test.go`). Avoid splitting business logic across horizontal `internal/{domain,service,handler}` directories.
2. **Typed configuration**: Define application defaults in `app/config/*.go` with `pkg.krewire.com/go/config` (precedence: struct defaults < YAML file < environment overrides). Keep `docker-compose.yml` limited to topology, ports, volumes, and secret injection.
3. **Runtime state vs build cache**: Never mix build caches into `data/cache/`. Application runtime state always lives under `data/` (mounted at `/app/data`); build caches always live under `.krewire/build/cache/`.
4. **No `src/` in Go**: Public Go packages sit at module root or domain folders; executables live under `cmd/<app>/`.
5. **Localization**: Store i18n JSON catalogs under `lang/<locale>/*.json`.
6. **Zero lateral product imports**: First-party products communicate only via HTTP APIs, OIDC, or async events.

---

## 2. Krewire Products Alignment Map

| Product | Current Top-Level Domain Folders | Target Domain-First Location |
|---|---|---|
| `auth/` | `account/`, `audit/`, `delegation/`, `device/`, `identity/`, `rbac/`, `session/`, `sso/`, `webauth/`, `middleware/`, `server/` | `app/modules/{account,audit,delegation,device,identity,rbac,session,sso,webauth}/`, `app/middleware/`, `app/config/`, `routes/`, `views/` |
| `cloud/` | `agentruntime/`, `api/`, `billing/`, `compliance/`, `controlplane/`, `gateway/`, `mtls/`, `runner/`, `secrets/`, `supervisor/` | `app/modules/{agentruntime,billing,compliance,controlplane,gateway,mtls,runner,secrets,supervisor}/`, `app/config/`, `routes/`, `views/` |
| `dash/` | `app/config/`, `agencies/`, `notes/`, `landing/`, `views/`, `data/` | `app/config/`, `app/modules/{agencies,notes,media}/`, `routes/`, `views/` (remove legacy `storage/`) |
| `note/` | `store/`, `views/`, `cmd/` | `app/config/`, `app/modules/notes/`, `routes/`, `views/` |
| `course/` | `app/`, `cmd/`, `content/`, `docs/`, `public/`, `views/` | Already aligned (`app/modules/<domain>/`); standardize `app/config/` |
| `krewire.com/` | `components/`, `layouts/`, `pages/`, `lang/`, `mcp/`, `public/`, `web/` | Move templates to `views/{components,layouts,pages}/`, keep `lang/`, `public/`, `cmd/`, `app/config/`, `app/modules/mcp/` |

---

## 3. Krewire Libraries Structure (`go/`)

Libraries follow `<lang>/<capability>/<submodule>/` with one manifest (`go.mod`) per module and `go.work` at the repo root (no root `go.mod`):

- **Ecosystem contracts**: `core/` (`errors`, `model`, `env`, `log`, `service`, `runner`, `lifecycle`, `plugin`, `version`)
- **Configuration & utilities**: `config/`, `util/` (`id`, `money`, `pagination`, `functional`)
- **Persistence & caching**: `data/` (ORM root, `db/{sqlite,postgres,mysql,mongodb,elasticsearch,redis,search}`, `migrate`, `schema`, `repository`, `seeder`, `faker`, `fs`, `file`, `storage`, `media`), `cache/`
- **Web & presentation**: `web/`, `ui/`, `tui/`
- **Security & quality**: `security/`, `observability/`, `testing/`
- **Execution & communication**: `async/` (`bus`, `feature`, `lock`, `process`, `queue`, `resilience`, `schedule`, `task`, `worker`, `workflow`), `messaging/` (`broadcast`, `collab`, `event`, `mail`, `notification`, `sms`, `webhook`), `runtime/`, `infra/`
- **AI & protocols**: `ai/`, `mcp/`
- **Composite runtime**: `app/`
