# Configuration Reference — Zero-Configuration Conventions

## Description
Krewire uses zero-configuration conventions (`go.mod`, directory layout, `.env`, and CLI flags) as the Single Source of Truth (SSOT) for project metadata, workload kind, port assignments, and build settings across all Krewire projects. Defaults are resolved by [`krew/core/config/config.go`](https://github.com/krewire/krew/blob/main/core/config/config.go).

Inspect the resolved configuration from the command line:

```bash
krew config                 # print resolved zero-config values
krew config --json          # emit resolved configuration as JSON
krew vet                    # go vet + zero-configuration conventions + .kiw templates
krew doctor                 # reports schema issues in the Project section
```

Issues carry line and column. Wrong types, values outside an enum or range,
and pattern mismatches are **errors**; unknown and deprecated keys are
**warnings** (they are ignored by `krew`), with a suggestion when one is likely:

```text
```

Suggestions come from common synonyms listed in the schema (`x-aliases`, e.g.
`outdir`, `dist` → `output`), close spellings, and keys that belong one level
down. Tests keep the schema in step with `config.go` and validate the
zero-configuration layouts of the ecosystem repositories.

---

## Minimal Configuration

Every Krewire project requires a minimal zero-configuration conventions defining the project name:

```yaml
version: "0.1.0"
project:
  name: my-app
```

---

## Full Schema Reference

A complete `krew` conventions with all supported options and multi-runtime controls:

```yaml
version: "0.1.0"          # Top-level product version (injected into builds)

# Project metadata
project:
  name: my-service          # Required: kebab-case ^[a-z][a-z0-9-]*$
  version: "v0.1.0"         # Alternative version location (folds into top-level version)
  dirs:
    cmd: "cmd/app"          # Custom entrypoint directory
    internal: "internal"    # Internal package directory
    web: "web"              # Web templates & components directory
    public: "public"        # Static public assets directory

# Environment & diagnostics
env: local                  # local | production | testing
debug: false

# Shared site/book metadata
title: "My Service"
author: "Krewire Contributors"
base: "/"                   # Deprecated: use build.base
input: "content"            # Content directory (default: content)
output: ".krewire/build"    # Output directory (default: .krewire/build)

# Light/dark theme switcher (shared by site and book)
theme:
  default: "auto"           # auto | light | dark
  light:
    primary: "#7c3aed"
  dark:
    primary: "#a78bfa"

# Automatic CSS/JS injection and bundling (top-level; ssg.auto_assets wins when both are set)
auto_assets:
  enabled: true
  exclude: ["*.min.css"]
  js_placement: "head"      # head | body
  bundle: true

# Build pipeline & foreign dependency orchestration
build:
  base: "/"
  output: ".krewire/build"
  include: ["**/*.md"]      # Content globs; unset uses book defaults
  exclude: ["**/README.md"] # Removed after include filtering
  depends_on:               # Ordered pre-build shell commands
    - "npm run build"
    - "go generate ./..."
  outputs:                  # Runtime name -> output directory
    nodejs: "dist"

# Development server
dev:
  port: 8080

# Primary HTTP server settings (for app, service, site)
server:
  host: "0.0.0.0"
  port: 8080                # Default port (must be between 1 and 65535)

# Database for `kiw migrate` (env APP_DATABASE_DRIVER / _DSN / _MIGRATIONS override)
database:
  driver: sqlite            # database/sql driver; kiw links only "sqlite"
  dsn: app.db               # SQLite file relative to the project root, or a connection URL
  migrations: migrations    # where `krew make migration` writes (default)

# Multi-runtime coordination & environment binding
runtime:
  namespace: "api"          # Prefix for environment variables: KREWIRE_API_<KEY>
  env_file: ".env.local"    # Custom dotenv file path (defaults to .env)
  port: 8080                # Default runtime port

# Single microservice descriptor
service:
  name: "auth"
  port: 8081

# Co-located microservices with distinct port allocations
services:
  - name: "auth"
    port: 8081
  - name: "billing"
    port: 8082

# API gateway reverse proxy configuration
gateway:
  host: "0.0.0.0"
  port: 8080
  routes:
    - path: "/api/auth"
      service: "auth"
      timeout: "5s"
    - path: "/api/billing"
      service: "billing"
      strip_prefix: true
      rate_limit: 100
    - path: "/api/external"
      target_url: "https://api.external.com"
      method: "GET"
      prefix: true
      middleware: ["cors"]

# Internationalization settings
i18n:
  default_locale: "en"
  fallback_locale: "en"
  base_path: "lang"
  locales: ["en", "id"]

# SSG static site settings
ssg:
  description: "Product documentation"
  layouts: []               # {name, body, style} or {name, ui}
  components: []            # {name, body, style}
  pages: []                 # Declarative output pages
  assets: {}                # Output path -> file contents
  auto_assets:              # Optional override of the top-level block
    enabled: true
    bundle: true

# Technical book settings
# Title, author, input, output, base, version, nav, footer, and theme are
# shared top-level keys. The book block only controls placement and TOC.
book:
  mount: "/docs"            # Export the book under a sub-path
  toc: true                 # Force the generated root table of contents

# Background worker settings
worker:
  concurrency: 4
  queues: ["default", "critical"]

# WASM client build
wasm:
  entry: "./wasm"           # Main package path (default: ./wasm)
  name: "runtime"           # Output module name (default: runtime)

# Cloud infrastructure blueprint
infra:
  provider: "aws"
  region: "ap-southeast-1"
  state: ".krewire/infra/state.json"
  resources:
    - kind: "service"
      id: "api"
      properties:
        image: "krewire/api:latest"

# Custom project tasks executable via `krew run <task>`
scripts:
  migrate: "go run ./cmd/migrate"
  seed: "go run ./cmd/seed"
  lint: "golangci-lint run"
  test-e2e: "go test -tags=e2e ./..."
```

> The `ssg:` block carries only the keys `krew/internal/config` parses: `description`, `layouts`, `components`, `pages`, `assets`, and `auto_assets`. Content collections, asset pipelines, and draft/future toggles exist on `web/ssg.Config` for programmatic callers; `krew` does not read them from directory conventions. A file-based site (`pages/`, `layouts/`, `components/`, `public/`) needs no `ssg:` block at all.

---

## Multi-Runtime & Environment Coordination

Krewire coordinates cleanly with other runtimes (Node.js, Laravel/PHP) in the same directory:

### 1. Dotenv Loading & Precedence
- `krew` loads `.env` files automatically on boot (`krew run`, `krew dev`, `krew build`).
- If `runtime.env_file` is specified, that file is loaded with higher precedence over `.env`.
- If the target env file is missing but `.env.example` exists, `krew` logs a warning and scaffolds a template `.env`.

### 2. Namespace Prefixing & Synchronization
When `runtime.namespace` is declared (e.g. `namespace: "api"`):
- All keys are mirrored into the prefixed form: `PORT=8080` is synchronized to `KREWIRE_API_PORT=8080`.
- Conversely, external systems setting `KREWIRE_API_DATABASE_URL` will have it available to the application as both `KREWIRE_API_DATABASE_URL` and `DATABASE_URL`.
- This eliminates variable collisions between Node.js/Laravel host applications and co-located Go services.

### 3. Port Allocation & Conflict Detection
- `krew info` and runtime boot (`krew dev`, `krew run`) automatically detect ports declared across:
  - zero-configuration conventions (`runtime.port`, `dev.port`, `server.port`, `services[].port`)
  - Node.js `package.json` (scripts containing `--port`, `PORT=`)
  - Laravel/PHP `composer.json` or `artisan serve` defaults (:8000)
  - Active `.env` files (`PORT=`, `APP_PORT=`, `SERVER_PORT=`)
- If two services or runtimes claim the same port without explicit disambiguation, `krew` warns of the conflict immediately (`FRK-CONF-030`).
- The `--addr` command-line flag (`krew run --addr :9000`) always takes precedence over all configuration and environment declarations.

---

## Database (`database:`)

`kiw migrate` reads the database to migrate from the `database:` section. The
keys follow the same environment overlay an app gets from `config`
(`APP_<SECTION>_<KEY>`), so one `.env` serves both:

| Key | Environment override | Default | Meaning |
| :--- | :--- | :--- | :--- |
| `database.driver` | `APP_DATABASE_DRIVER` | `sqlite` | `database/sql` driver name |
| `database.dsn` | `APP_DATABASE_DSN` | — (required) | SQLite file path relative to the project root, or a connection URL |
| `database.migrations` | `APP_DATABASE_MIGRATIONS` | `migrations` | Directory `krew make migration` writes and `kiw migrate` reads |

Command-line flags (`--driver`, `--dsn`, `--dir`) win over both. `krew` itself
links only the SQLite driver; a project on PostgreSQL runs `migrate.Up` from
its own binary, where its driver is imported.

## Build Orchestration (`build.depends_on`)

When building fullstack applications composed of a Node.js frontend and a Go backend, declare dependencies in `build.depends_on`:
- Commands are executed sequentially in the project root prior to Go compilation.
- If any command fails with a non-zero exit code, the build aborts immediately with that exact exit code.
- Control flags:
  - `krew build --skip-deps`: Skips pre-build dependencies and builds only Krewire targets.
  - `krew build --deps-only`: Executes pre-build dependency scripts without running Krewire compiler.

---

## Quick References

- [`krew` Commands Reference](./commands.md) — CLI flags and operational commands.
- [Development & Build Pipelines](./dev-and-build.md) — Compilation, dev watch mode, and artifact staging.
- [Multi-Runtime Coexistence Guide](../../guides/multi-runtime-coexistence.md) — Node.js and Laravel architectural patterns.
