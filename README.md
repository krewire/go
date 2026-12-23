# Krewire Go Libraries (`pkg.krewire.com/go/*`)

> Layer 5 **Krewire Libraries** — 17 consolidated Go domain modules structured as `<lang>/<module>/<submodule>/`, `CGO_ENABLED=0`, MIT licensed.

## Architecture Position

In the **6-Layer Krewire Architecture**:
1. User Applications
2. Krewire Products / Platforms (`auth`, `cloud`, `dash`, `course`, `agent`, `krewire.com`, `krewire.github.io`)
3. Krew (DevTools) (`krew/`)
4. Krewire Docs & Registry (`krewire/`) & App Runtime (`go/app`, `ts/app`)
5. **Krewire Libraries (`go/`, `ts/`, `rs/`, `php/`, `py/`)** ← this repository
6. Standard Libraries & Runtimes

Modules under `go/` must **never** import `krew/`, `krewire/`, or product repositories.

## Domain Modules (17 `go.mod` files via `go.work`)

| Module | Import Root | Key Submodules |
|---|---|---|
| `core/` | `pkg.krewire.com/go/core` | `errors`, `model`, `lifecycle`, `env`, `config`, `log`, `app`, `functional`, `plugin`, `resolver`, `version` |
| `security/` | `pkg.krewire.com/go/security` | `auth`, `crypto`, `http`, `validation` |
| `data/` | `pkg.krewire.com/go/data` | `cache`, `db`, `file`, `fs`, `mysql`, `orm`, `postgres`, `redis`, `search`, `sqlite`, `storage` |
| `web/` | `pkg.krewire.com/go/web` | `assets`, `docs`, `http`, `i18n`, `inertia`, `markdown`, `media`, `registry`, `router`, `server`, `svelte`, `tailwind`, `vanity`, `vue` |
| `ui/` | `pkg.krewire.com/go/ui` | `components` (`.kiw`), `core`, `dsl`, `editors`, `form`, `kiw`, `node`, `pages`, `panel`, `styles` (JIT CSS engine + `PurgeCSS`), `ts`, `widget` |
| `tui/` | `pkg.krewire.com/go/tui` | `core` (incl. `prompt`), `term` |
| `testing/` | `pkg.krewire.com/go/testing` | BDD/assertions, `browser`, `gotest`, `http`, `mutate`, `perturb`, `quarantine`, `synctime`, `ui` |
| `app/` | `pkg.krewire.com/go/app` | `config`, `container`, `data`, `http`, `infra`, `mail`, `scaffold`, `security`, `testkit`, `tui`, `ui`, `worker` |
| `devtools/` | `pkg.krewire.com/go/devtools` | `conformance`, `templates`, `toolchain` |
| `ai/` | `pkg.krewire.com/go/ai` | `agent`, `boost`, `conformance`, `core`, `memory`, `persona`, `providers`, `sdlc`, `tools` |
| `mcp/` | `pkg.krewire.com/go/mcp` | `transport` |
| `api/` | `pkg.krewire.com/go/api` | `commerce`, `contract` |
| `async/` | `pkg.krewire.com/go/async` | `feature`, `process`, `queue`, `resilience`, `schedule`, `task`, `workflow` |
| `messaging/` | `pkg.krewire.com/go/messaging` | `broadcast`, `collab`, `event`, `mail`, `notification`, `sms` |
| `observability/` | `pkg.krewire.com/go/observability` | `telemetry` |
| `runtime/` | `pkg.krewire.com/go/runtime` | `wasm` (incl. `wasi` / `tinygo` / gzip), `workgraph` |
| `cloud/` | `pkg.krewire.com/go/cloud` | `agentruntime`, `api`, `apphost`, `billing`, `builder`, `compliance`, `controlplane`, `deploy`, `gateway`, `infra`, `mtls`, `runner`, `secrets`, `service`, `storage`, `supervisor`, `worker` |

## Installation

Packages are distributed through the unified polyglot registry at `https://pkg.krewire.com/`:

```bash
go get pkg.krewire.com/go/core@v0.1.0
go get pkg.krewire.com/go/ui@v0.1.0
```

## Quality Gates

```bash
gofmt -l .
go vet ./...
CGO_ENABLED=0 go build ./...
go test ./...
```

## Documentation

- [docs/index.md](docs/index.md) — Documentation hub
- [docs/getting-started.md](docs/getting-started.md) — Quick start
- [docs/modules/index.md](docs/modules/index.md) — Module reference
- [AGENTS.md](AGENTS.md) — AI agent guide
- [llms.txt](llms.txt) — Compact LLM context index
