# `krew` CLI Command Reference

Comprehensive command-line reference for the unified developer devtool (`krew`).

---

## Command Groups Overview

`krew help` uses progressive disclosure: commands registered as core are
described in full, everything else is listed by name under its group. `krew help --all`
(or `krew help -a`) describes every command; `krew help <command>` shows one.
This overview and every section below are checked against the recorded command
registry ([`registry.json`](./registry.json), generated from `krew/core/cli/app.go`)
by `conformance/docscheck`.

```text
CORE WORKFLOW
  chat · agent · new · dev · build · run · test · verify · add · dash · make · pkg · plugin · auth

ADVANCED CAPABILITIES
  project   init · remove · update · migrate · seed · ui · tui
  inspect   version · info · compat · context · bench · tier · config · doctor · self-update · compact
  build     bundle · serve
  develop   vet · fmt · worker · gateway · mcp · agent
  ship      deploy · ws · boost · release · publish
  agent     daemon · sessions · export
```

Typing a command from another tool prints the krew equivalent, e.g.
`krew start` → `krew dev` or `krew run`, `krew install` → `krew add`,
`krew generate` → `krew make`, `krew preview` → `krew serve`, `krew lint` → `krew vet`.

### Choosing a run mode: `dev` vs `run` vs `serve`

| Command | What it does | Watches files? | Use it for |
|---|---|---|---|
| `krew dev` | Live development server: builds, then rebuilds and hot-reloads a site/book or restarts an app/service on every change | Yes | Day-to-day development |
| `krew run` | Runs once: builds and executes the app or CLI binary, a Go file (`krew run tool.go`), or a `scripts:` task | No | Executing a program or task |
| `krew serve` | Previews production output: serves the built site/book from `.krewire/build` (apps and CLIs run as with `krew run`) | No | Checking a `krew build` result before deploying |

`krew run` on a site or book project explains this and points to `krew dev`, or
to `krew build` followed by `krew serve`.

### Starting a project: `new` vs `init`

| | `krew new <name>` | `krew init` |
|---|---|---|
| Where | Creates a **new directory** `<name>` | Uses the **current directory** (or the path given) |
| Default kind | `app` | none: only zero-configuration conventions, `.gitignore`, `git init` |
| Kind flags | `--app --site --book --cli --worker --service --gateway --infra --template <url>` (same set) | same set |
| Run bare in a terminal | asks for the project name, then the kind | asks for the kind (Enter keeps the minimal setup) |

Both write the same zero-configuration conventions (with the JSON Schema modeline). Prompts
appear only when stdin is a terminal; `--no-input` disables them for scripts.

---

## 1. Project Commands

### `krew new [project-name] [flags]`
Creates the project directory and scaffolds it in one step. The default variant is a fullstack `app`; choose another kind with a variant flag (at most one). Run without a name in a terminal, it asks for the name and the kind.
- `--module <path>`: Go module path (defaults to the project name).
- `--dir <dir>`: Parent directory (defaults to the current directory).
- `--site` / `--book` / `--cli` / `--app` / `--worker` / `--service` / `--gateway` / `--infra`: Variant to scaffold.
- `--template <git-url>`: Clone a remote starter instead of generating files.
- `--title <title>`: Title for the `--site` and `--book` variants.
- `--no-input`: Never prompt (fail with usage when the name is missing).
```bash
krew new                         # interactive: name and kind
krew new my-service
krew new my-site --site --title "My Site"
```

### `krew init [flags]`
Initializes Krewire in the current directory in place: `git init`, `.gitignore`, and a default zero-configuration conventions. Without a variant flag it stops there (in a terminal it first asks which kind to equip; Enter keeps the minimal setup); with one it also equips the project for that kind.
- `--site`: Equips Static Site Generation (SSG) layout.
- `--book`: Equips a `content/` directory for technical books.
- `--cli`: Equips Terminal UI command scaffolding.
- `--app`: Equips a fullstack monolith application.
- `--worker`: Equips a background job-queue worker.
- `--service`: Equips a standalone microservice.
- `--gateway`: Equips an API gateway deployment.
- `--infra`: Equips a cloud infrastructure blueprint.
- `--template <git-url>`: Scaffolds from a remote git template.
- `--force` / `-f`: Reset an existing zero-configuration conventions without prompting.
- `--no-input`: Never prompt for the kind.
```bash
krew init           # interactive: choose a kind or keep the minimal setup
krew init --site
```

### `krew add <package[@version] | ui/<component> | ui:<pack>>`
Installs a Go module or activates an opt-in ecosystem plugin (such as Tailwind CSS, Svelte, or Vue), or copies Krewire UI (kui) components into `./components` (see [`krew ui`](#krew-ui-subcommand)).
- **Go-First by Default**: Krewire projects default to Go-first with native CSS design tokens and zero external toolchains.
- **Opt-In Technology**: 
  - Adding `twcss` configures the Tailwind plugin and auto-detects runners (standalone binary in `bin/tailwindcss`, Bun, PNPM, or npm/npx).
  - Adding `svelte` installs Svelte 5, configures `svelte.config.js` and `vite.config.js`, and sets up starter components in `components/`.
  - Adding `vue` installs Vue 3, configures `@vitejs/plugin-vue`, and sets up starter components in `components/`.
```bash
krew add twcss@latest
krew add svelte@latest              # Opt-in modular Svelte 5 integration
krew add vue@latest                 # Opt-in modular Vue 3 integration
krew add ui/button ui/card         # kui components (plus the components they nest)
krew add ui:dashboard              # starter pack: Table, Stat, Sidebar, Modal
krew add github.com/krewire/krewire@v0.2.0
```

### `krew remove <package>`
Uninstalls an external package or deactivates an opt-in plugin.
```bash
krew remove twcss
krew remove svelte
krew remove vue
```

### `krew update [packages...] [flags]`
Updates project dependencies to their latest compatible versions. When run without arguments, updates all direct and indirect dependencies in `go.mod` and tidies the module files.
- `--dry-run`: Previews available dependency updates without modifying `go.mod`.
- `--tidy`: Runs `go mod tidy` after updating (default `true`).
```bash
krew update                      # Update all dependencies in project
krew update --dry-run            # Preview available updates
krew update krewire ui           # Update specific ecosystem packages
krew update github.com/foo/bar   # Update specific external dependency
```

### `krew ui <subcommand>`
Discovers and installs Krewire UI (kui) components, copy-and-own style. The
catalog (props, defaults, dependencies, preview snippets, starter packs) comes
from the `components.json` manifest of the `pkg.krewire.com/go/ui` version krew
was built with.
- `krew ui list [--json]`: catalog by category, starter packs, and the state of each installed component (`up to date`, `modified`, `update available`).
- `krew ui info <name>`: props, class defaults, dependencies and a preview snippet.
- `krew ui add <name|ui:pack>... [--force] [--dry-run]`: same as `krew add ui/<name>`. Dependencies are installed too. Unmodified copies are updated in place; a locally modified copy is kept (exit 1) unless `--force`.
- `krew ui diff <name>`: unified diff from the upstream component to your copy (`git diff --no-index`).

Copies are recorded in `components/.kui-lock.json` (kui version and SHA-256);
commit it with your components. Starter packs: `minimal` (Button, Card, Input),
`base` (Container, Button, Card, Input), `dashboard` (Table, Stat, Sidebar, Modal).
```bash
krew ui list
krew add ui:minimal
krew ui diff Card
```

### `krew tui <demo|info>`
Previews and inspects Krewire TUI components (`pkg.krewire.com/go/tui`) in the terminal.
- `krew tui demo` (default): renders a showcase of the TUI components.
- `krew tui info`: describes the available components.
```bash
krew tui demo
```

### `krew make <kind> <name>`
Scaffolds code boilerplate (components, pages, handlers, migrations, models, middleware, services, jobs, chapters, docs). All paths are bounded and validated with `sec.SafePath` to prevent directory traversal escapes. `krew make component <Name>` creates a blank component; to start from a ready-made one, use `krew add ui/<name>`. Compound dotted names (`Card.Header`) scaffold nested subdirectories (`components/Card/Header.kiw`) for seamless `<Card.Header />` compound component invocation.
```bash
krew make component Card            # creates components/Card.kiw
krew make component Card.Header     # creates components/Card/Header.kiw
krew make page about
krew make handler CreateUser
krew make migration create_users_table
krew make model Account
krew make seeder User
krew make factory User
krew make repository User
krew make middleware Auth
krew make service Billing
krew make job SendInvoice
krew make chapter introduction
krew make doc architecture
```

### `krew migrate <up [n] | down [n] | redo | status | create <name>>`
Applies the SQL files `krew make migration` writes (`migrations/<timestamp>_<name>.sql`, with `-- +up` and `-- +down` sections) using [`orm/migrate`](../../modules/orm.md#migrations-ormmigrate).
```bash
krew migrate create create_users   # same file as krew make migration
krew migrate up                    # apply every pending migration
krew migrate up 1                  # apply only the next one
krew migrate status                # STATE / MIGRATION / APPLIED AT
krew migrate down                  # roll back the last migration (down 3: the last three)
krew migrate redo                  # roll back the last migration and apply it again
```
- **Database**: `--dsn`, `--driver`, and `--dir` win over `APP_DATABASE_DSN`, `APP_DATABASE_DRIVER`, and `APP_DATABASE_MIGRATIONS` (`.env` is loaded), which win over the [`database:` section](./configuration.md#database-database) of zero-configuration conventions. The driver defaults to `sqlite` and the directory to `migrations`; a relative SQLite path is resolved from the project root.
- **Drivers**: `krew` links only the Go-first SQLite driver ([`orm/sqlite`](../../modules/orm.md#sqlite-driver-ormsqlite)). For PostgreSQL, import a driver in your app and call `migrate.Up` from it.
- **Safety**: each migration runs in a transaction with its `schema_migrations` row; concurrent runners wait for one another (`--lock-timeout`, default 30s); an applied file that was edited stops `up` and `down`, and `status` exits 1 when an applied file was edited (`modified`) or deleted (`missing`).

### `krew seed [--class <name>] [--dsn <dsn>] [--driver <driver>] [--dir <dir>]`
Alias: `krew db:seed` (hidden).
Seeds the database with records via Go seeders and model factories using [`orm/seeder`](../../modules/orm.md#seeder--model-factory-engine-ormseeder).
```bash
krew seed                       # runs DatabaseSeeder (default)
krew seed --class UserSeeder    # runs a specific seeder class
krew db:seed                    # shorthand alias
krew seed --dsn test.db         # override target database DSN
```
- **Database**: Inherits settings from directory conventions (`database:` section), environment variables (`APP_DATABASE_DSN`, `APP_DATABASE_DRIVER`), or explicit CLI flags.
- **Directory**: Resolves from `seeds/` or `data/seeds/` (overridable via `database.seeds` via directory conventions or CLI flags or `--dir`).

### `krew pkg <init <name> | pack [dir] | add <src> | list | export <comp|dir>>`
Manages standalone `.kiw` component packages and distributed UI kits. Enables modular packaging, tar.gz (`.kpkg`) archiving with SHA-256 integrity verification, local installation into `./.krewire/`, and automated style injection with native Go packaging.
```bash
krew pkg init @acme/ui             # Scaffolds standalone package with components.json
krew pkg pack ./my-kit              # Packs package into .kpkg distributable archive
krew pkg add ./dist/ui-1.0.0.kpkg   # Installs package into ./.krewire/
krew pkg list                       # Lists installed component packages
krew pkg export Card                # Validates and exports self-contained component
```
- **Manifest (`components.json`)**: Declares package metadata, exported component paths, and package stylesheets (`styles`).
- **Namespace & Aliasing**: Components from installed packages can be invoked using their package namespace (e.g. `<acme:Button />`) or imported directly via `<script> import Button from '@acme/ui'; </script>`.
- **Integrity**: `krew pkg pack` and `add` enforce SHA-256 checksums and `sec.SafePath` bounds to prevent ZipSlip and directory traversal vulnerabilities.

### `krew plugin <subcommand> [--registry <url|path>] [--json]`
Manages external `krew-*` plugins and searches the community ecosystem registry.
- `--registry <url|path>`: Ecosystem registry URL or local JSON file (default `https://krewire.github.io/registry/ecosystem.json`).
- `--json`: Machine-readable output.
```bash
krew plugin search postgres
```

### `krew auth <login|logout|status> [flags]`
Manages developer authentication.
- `--token <token>`: API token or personal access token.
- `--user <user>` / `--email <email>`: User name or email (`--email` is an alias for `--user`).
- `--password <password>`: Account password (non-interactive).
- `--browser`: Launch the browser for interactive authentication.
- `--endpoint <url>`: Custom identity/auth API endpoint.
```bash
krew auth login --token <token>
krew auth status
krew auth logout
```

---

## 2. Inspect Commands

### `krew version`
Prints CLI, ecosystem version, Go runtime, and the verified build signature (`Built with Krewire`).
```bash
krew version
```

### `krew info`
Inspects and reports complete environment and project metadata:
- **Environment**: CLI version, ecosystem version, verifiable signature, Go version, active environment (`local`, `production`), and debug status.
- **Project**: Working directory, Go module path, Krewire foundation status, workload kind (`app`, `cli`, `site`, `book`, `worker`, `service`, `gateway`, `infra`), and detection marker.
- **Host Ecosystem**: Automatically detects foreign platforms (`Node.js`, `Laravel`, `PHP/Composer`), active package manager (`pnpm`, `yarn`, `npm`, `bun`, `composer`), and framework (`SvelteKit`, `Nuxt`, `Next.js`, `Remix`, `Astro`, `Laravel`).
- **Co-located Krewire**: Discovers and lists any Krewire sub-projects co-located in the directory tree.
- **Ports & Coexistence**: Displays allocated ports across Krewire and foreign runtimes, reporting any conflicting port bindings.
- **Multi-Runtime Build Suggestions**: Detects foreign build scripts (e.g. `npm run build`, `composer install`) and advises on `build.depends_on` orchestration.
```bash
krew info
```

### `krew doctor [--json]`
Diagnoses the developer environment: toolchain prerequisites, workspace layout, and the checks needed before a project can build.
```bash
krew doctor
krew doctor --json   # Machine-readable report for CI
```

### `krew compat`
Audits version compatibility across all imported packages and ecosystem modules.
```bash
krew compat
```

### `krew tier`
Inspects the current project's open-core tier (`free` $\rightarrow$ `pro` $\rightarrow$ `team` $\rightarrow$ `enterprise`) and validates open-core boundary invariants (single source of truth: `internal/docs/open-core.md`).
```bash
krew tier
krew tier --check free  # Assert project does not exceed specified tier
krew tier --json        # Machine-readable output for CI/CD gates
```

### `krew self-update [flags]`
Checks for and installs the latest stable release of the `krew` devtool binary.
- `--check`: Checks if a newer stable version is available without installing.
- `--force`: Reinstalls or updates even if the tool is already on the latest version.
- `--dry-run`: Simulates the update process without replacing the binary.
- `--version <ver>`: Installs a specific target version.
```bash
krew self-update          # Update krew to latest stable release
krew self-update --check  # Check for updates
krew self-update --force  # Force reinstall
```

### `krew context [--json] [--lint] [--scope <scope>]`
Inspects, validates, and lints the authoritative project context for humans and AI agents.
- `--json`: Complete project context as structured JSON.
- `--lint`: Run context integrity checks; exit non-zero when context is missing or conflicting.
- `--scope <scope>`: Filter context rules by architectural scope (`workspace`, `module`, `domain`, `service`, `unit`).
```bash
krew context --lint
```

### `krew bench [flags]`
Runs performance benchmarks and evaluates them against a baseline.
- `--core` / `--cli` / `--workflow`: Run only the Core primitive, CLI latency, or end-to-end workflow benchmarks.
- `--iterations <n>`: Iterations per benchmark (default `50`).
- `--save <path>`: Save the benchmark report (e.g. `--save baseline.json`).
- `--compare`: Compare against the baseline report and report regressions.
- `--json`: JSON output.
```bash
krew bench --json
```

### `krew compact <subcommand> [--dir <dir>]`
Token-efficient wrappers around common development commands, for humans and AI agents.
- `go-test` / `go-vet`: summarized `go test` / `go vet` results (failing lines or first diagnostics only).
- `git-status` / `git-diff`: compact branch and dirty status; diff stat plus the first patch lines.
- `map [dir]`: Go/KIW package and command index. `stats [dir]`: source statistics.
- `slice <file> <start> <end>`: print a line range of a file.
- `guard`: read a command line on stdin and print token-saving tips.
- `run -- <cmd>`: run any command and cap long output.
- `--dir <dir>`: working directory for the subcommand (default `.`).
```bash
krew compact go-test
krew compact slice main.go 1 40
```

---

## 3. Build & Serve Commands

### `krew build [flags]`
Builds the project according to its detected capabilities:
- `site` / `book` $\rightarrow$ Compiles static assets into `.krewire/build` and stamps 8-char SHA-256 content hashes (`?v=<hash>`) onto local CSS, JS, image, font, and icon URLs.
- `app` / `cli` / `service` / `worker` / `gateway` $\rightarrow$ Compiles standalone Go binary with embedded `-ldflags` signature (`Built with Krewire`).
- `infra` $\rightarrow$ Compiles and plans infrastructure state.

**Flags:**
- `--bin`: Builds an executable binary (shorthand for `--target=binary`).
- `--backend <name>`: Selects the binary compilation backend (`go`, `static`, `debug`, `race`, `gccgo`, `tinygo`, `rust`/`cargo`, `c`/`cc`, `zig`; default: `go`).
- `--env <name>`: Target environment output directory (`local`, `staging`, `testing`, `production`, or custom; default: `local`).
- `--skip-deps`: Skips pre-build dependency commands declared in `build.depends_on`.
- `--deps-only`: Runs only `build.depends_on` commands without building Krewire artifacts.
- `--plan`: Generates an infrastructure execution plan (`infra` kind).
- `--bundle`: Bundles all eligible CSS and JS assets into `assets/krewire.css` and `assets/krewire.js`.
```bash
krew build
krew build --skip-deps
krew build --plan
krew build --bundle
```

### `krew bundle [flags]`
Bundles static CSS and JS assets into unified `assets/krewire.css` and `assets/krewire.js` bundles, hoisting `@charset` and `@import` rules, and ensuring semicolon isolation.

**Flags:**
- `--output, -o <dir>`: Target output directory (default: `.krewire/build`).
- `--minify, -m`: Enable safe minification for stylesheets and scripts.
```bash
krew bundle
krew bundle --minify
krew bundle -o dist --minify
```

### `krew serve [--addr <addr>]`
Previews production output without watching files: serves the built site/book from `.krewire/build` (run `krew build` first), or runs apps and CLIs as `krew run` does. For live reload while editing, use `krew dev`.
```bash
krew serve --addr :3000
```

---

## 4. Develop Commands

### `krew run [task|file.go] [-- args]`
Runs once, without watching files: executes the application or CLI binary, a standalone Go script, or a named task from directory conventions. On a site or book project it explains the alternatives (`krew dev`, or `krew build` then `krew serve`).
- **Process Bridge**: Passes through standard input (`os.Stdin`), allowing Node.js `child_process` or Laravel Symfony `Process` to stream JSON IPC directly to/from the running binary.
- **Signature Injection**: Compiles with canonical `Built with Krewire` ldflags.
```bash
krew run                 # Run project binary
krew run script.go       # Run standalone script with project environment
krew run migrate         # Run named script defined under 'scripts:' in zero-configuration conventions
```

### `krew dev`
Live development server: builds the project, then watches files and rebuilds with hot reload (sites and books) or restarts the process (apps, services, workers, gateways) on every change.
```bash
krew dev
```

### `krew test [--filter <pattern>]`
Runs Go unit and integration tests:
```bash
krew test
krew test --filter Unit
```

### `krew vet [--sec] [--vuln]`
Runs `go vet`, validates zero-configuration conventions against its JSON Schema (errors fail,
unknown/deprecated keys warn), lints every `.kiw` template (unbalanced
`{#if}`/`{#each}`, control blocks inside component attributes, invalid
frontmatter) with `file:line:col` diagnostics, and optionally runs the security
(`--sec`) and vulnerability (`--vuln`) audits.
```bash
krew vet --sec
```

### `krew config [--json]`
Inspects the resolved zero-configuration settings inferred from `go.mod`, directory conventions, and environment variables.
```bash
krew config
krew config --json
```

### `krew fmt [--write]`
Audits formatting via `gofmt`. With `--write`, automatically formats files.
```bash
krew fmt --write
```

### `krew worker`
Runs background queue workers in local supervision mode.
```bash
krew worker
```

### `krew dash` (alias: `krew dashboard`)
Opens an interactive local developer dashboard and telemetry server visualizing microservices, background jobs, detected routes, memory metrics, and real-time SSE telemetry pulses, or manages AI-native virtual developer workspaces and isolated execution sandboxes.
```bash
krew dash
krew dash --port 4000 --host 127.0.0.1
krew dash start --sandbox=go-1.27
krew dash list
krew dash status
krew dash console
krew dash stop
```

**Options & Subcommands:**
- `krew dash` / `--port`, `--host`: Launch local dev dashboard & MCP telemetry server (default port `4000`).
- `start [--sandbox=<image>]`: Mount and attach to an isolated developer workspace sandbox.
- `list`: List active developer workspaces and sandboxes.
- `status`: Inspect Dash server connectivity, quota, and health.
- `console`: Open or print Web IDE console URL.
- `stop [id]`: Stop a running sandbox.

**Built-in Telemetry APIs:**
- `GET /`: Dark-themed Web Dashboard UI with live stats and SSE event feed.
- `GET /api/info`: JSON metadata for project, framework version, services, and routes.
- `GET /api/metrics`: Live memory allocation, system memory, goroutine count, and GC cycles.
- `GET /api/health`: Standardized health check response.
- `GET /api/events`: Real-time Server-Sent Events (SSE) pulse stream (`text/event-stream`).
- `GET /mcp`: Unified Model Context Protocol (MCP) endpoint for AI coding agents — POST carries JSON-RPC, GET with `Accept: text/event-stream` opens the SSE stream.
- `GET /mcp/sse`, `POST /mcp/message`: Backward-compatible MCP aliases for SSE and JSON-RPC messaging.

### `krew gateway`
Runs the Krewire API Gateway reverse proxy for microservices, routing inbound HTTP requests to upstream services via local service discovery or static URLs with built-in tracing, rate limiting, and CORS.
```bash
krew gateway
krew gateway --port 8080 --host 0.0.0.0
krew gateway --routes "/api/auth=auth-service,/api/pay=https://payment.internal"
```

**Options:**
- `--port`: Listen port for the API gateway (default: `8080`, or `gateway.port` via directory conventions or CLI flags).
- `--host`: Listen host for the API gateway (default: `0.0.0.0`, or `gateway.host` via directory conventions or CLI flags).
- `--routes`: Comma-separated route mapping (e.g. `/api/auth=auth-service,/api/pay=https://payment.internal`).

**Gateway Features:**
- Reads route rules and timeouts directly from `gateway:` via directory conventions or CLI flags.
- Propagates W3C `traceparent` headers and correlation IDs across upstream services.
- Integrates with `cloud/service/registry` for dynamic service resolution.

### `krew mcp`
Starts a native Model Context Protocol (MCP) server for AI coding agents (Antigravity, Cursor, Claude Desktop, OpenCode). Exposes project metadata, routes, runtime metrics, health probes, and scaffolding tools directly to agents over stdio or HTTP/SSE.
```bash
krew mcp --stdio                      # Run over stdio (standard for AI IDEs)
krew mcp --port 4000 --host 127.0.0.1 # Run standalone over HTTP/SSE
```

**Options:**
- `--stdio`: Run MCP server over standard input/output (default: `true`).
- `--port`: Run MCP server over HTTP/SSE on the specified port.
- `--host`: Bind host address for HTTP/SSE (default: `127.0.0.1`).

**Supported Resources & Tools:**
- **Resources**: `krewire://project/info`, `krewire://project/routes`, `krewire://runtime/metrics`, `krewire://runtime/health`.
- **Tools**: `krew_inspect_project`, `krew_list_routes`, `krew_make_scaffold`, `krew_get_metrics`, `krew_run_tests`.
- **Dash Integration**: `kiw dash` (or `kiw dashboard`) also mounts the unified MCP endpoint at `http://127.0.0.1:4000/mcp` (POST JSON-RPC, GET SSE), with legacy aliases at `http://127.0.0.1:4000/mcp/sse` and `http://127.0.0.1:4000/mcp/message`.

### `krew verify [flags]`
Runs reproducible quality gates and produces an evidence-backed task verification record (see [Reproducible AI Verification](../../guides/reproducible-ai-verification.md)).
- `--json`: Machine-readable verification record.
- `--task <id>`: Task identifier for evidence tracking (default `active-task`).
- `--agent <id>`: Identifier of the agent performing the verification (default `krewire-agent`).
- `--docs`: Include the Docs-as-Code README/AGENTS and relative-link integrity gate.
- `--ledger <path>`: Append the evidence block to a tamper-evident ledger JSON file.
- `--verify-ledger`: Verify an existing ledger's integrity without running gates.
```bash
krew verify --json
```

---

## 5. Ship Commands

### `krew deploy [--dry-run]`
Stages production artifacts into `.krewire/dist/` and runs deployment targets (`--target binary|systemd|gh-pages|infra`).
```bash
krew deploy --dry-run
krew deploy
```

### `krew ws <subcommand>`
Manages multi-module workspaces, monorepos, and microservice topologies.
```bash
krew ws info
```

### `krew boost <install|status>`
Manages the Boost AI Agent constitution, multi-agent presets, and tooling inside `.agents/`.
```bash
krew boost install            # Install Boost templates into project
krew boost status             # Inspect installation completeness and managed assets
krew boost install --force    # Overwrite/repair existing assets without prompt
```

### `krew release <module> --bump <patch|minor|major> [--apply]`
Bumps semver versions and coordinates multi-module releases. Module names come from the release manifest (`krew/internal/release`); `--all` releases every module. Without `--apply` the command is a dry run.
```bash
krew release krewire --bump minor --apply
krew release --all --bump patch
```

### `krew publish [--dir <dir>] [--registry <url>] [--dry-run]`
Validates a package's native manifest (`go.mod`, `package.json`, `Cargo.toml`, `composer.json`, `pyproject.toml`) and prints the publish plan for the Krewire registry (`pkg.krewire.com/<lang>/`).
- `--dir <dir>`: package directory containing the manifest (default `.`).
- `--registry <url>`: target registry URL (default `https://pkg.krewire.com`).
- `--dry-run`: validate and print the plan without uploading (default `true`).
```bash
krew publish --dry-run
```

---

## 6. Agent Commands

These commands drive the AI agent engine (`krewire/agent`). They need model-provider credentials; the deterministic commands above do not.

### `krew chat [flags]`
Starts an interactive AI coding session in the terminal.
- `--workspace <dir>`: Workspace directory (default `.`).
- `--persona <name>`: Agent persona (default `coding`).
- `--model <name>`: Model override.
- `--max-steps <n>`: Maximum steps per prompt (default `25`).
- `--resume <id>`: Resume a saved session.
- `--sessions-dir <dir>`: Custom sessions directory.
```bash
krew chat
```

### `krew agent [flags] "<prompt>"`
Executes an autonomous task or prompt headless to completion.
- `--workspace`, `--persona`, `--model`, `--max-steps`: As for `krew chat`.
- `--brief <path|issue>`: Markdown Task Brief file or GitHub issue.
- `--sdlc`: Run the governed SDLC workflow (Understand → Plan → Implement → Verify → Review → Report).
```bash
krew agent "Add unit tests for auth"
```

### `krew daemon [flags]`
Launches an HTTP/REST and Server-Sent Events server for remote hosting.
- `--host <addr>` (default `0.0.0.0`), `--port <n>` (default `8080`): Listen address.
- `--token <secret>`: Shared Bearer token for authentication.
- `--no-auth`: Disable authentication (local loopback development only).
- `--persona <name>`, `--workspace <dir>`: Defaults for sessions.
```bash
krew daemon --port 8080
```

### `krew sessions [--dir <dir>]`
Lists past conversation sessions with message and token counts.
```bash
krew sessions
```

### `krew export <session-id> [--format markdown] [--dir <dir>]`
Exports a conversation transcript (default format `markdown`).
```bash
krew export <session-id>
```
