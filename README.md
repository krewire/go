# Krewire Go Libraries (`pkg.krewire.com/go/*`)

> Layer 5 **Krewire Libraries** — universal, domain-agnostic Go modules structured as `go/<capability>/<submodule>/`, `CGO_ENABLED=0`, MIT licensed.

## Architecture Position

In the **6-Layer Krewire Architecture**:
1. User Applications
2. Krewire Products / Platforms (`auth`, `cloud`, `dash`, `note`, `course`, `krewire.com`, `krewire.github.io`)
3. Krew (CLI) (`krew/`)
4. Krewire Docs & Registry (`krewire/`) & App Runtime (`go/app`, `ts/app`)
5. **Krewire Libraries (`go/`, `ts/`, `rs/`, `php/`, `py/`)** ← this repository
6. Standard Libraries & Runtimes

Modules under `go/` must **never** import `krew/`, `krewire/`, or product repositories.

## Universal Modules (`go.work`)

| Module | Import Root | Key Submodules |
|---|---|---|
| `core/` | `pkg.krewire.com/go/core` | Ecosystem contracts only: `errors`, `model`, `env`, `log`, `service`, `runner`, `lifecycle`, `plugin`, `version` |
| `util/` | `pkg.krewire.com/go/util` | Zero-dep utilities & value types: `id`, `money`, `pagination`, `functional` |
| `config/` | `pkg.krewire.com/go/config` | Typed config loader (`defaults < YAML < env`) |
| `data/` | `pkg.krewire.com/go/data` | ORM root, `db/{sqlite,postgres,mysql,mongodb,elasticsearch,redis,search}`, `migrate`, `schema`, `repository`, `seeder`, `faker`, `fs`, `file`, `storage`, `media` |
| `cache/` | `pkg.krewire.com/go/cache` | Memory, file (`data/cache`), and distributed caching |
| `web/` | `pkg.krewire.com/go/web` | `assets`, `commerce`, `contract`, `docs`, `http`, `i18n`, `markdown`, `router`, `server` (incl. `session`, `health`, `idempotency`), `vanity` |
| `ui/` | `pkg.krewire.com/go/ui` | `components` (`.kiw`), `core`, `dsl`, `editors`, `form`, `kiw`, `node`, `pages`, `panel`, `styles`, `ts`, `widget` |
| `tui/` | `pkg.krewire.com/go/tui` | `core`, `term` |
| `security/` | `pkg.krewire.com/go/security` | `auth`, `crypto`, `http`, `license`, `validation` |
| `async/` | `pkg.krewire.com/go/async` | `bus` (CQRS), `feature`, `lock`, `process`, `queue`, `resilience`, `schedule`, `task`, `worker`, `workflow` |
| `messaging/` | `pkg.krewire.com/go/messaging` | `broadcast`, `collab`, `event` (event bus), `mail`, `notification`, `sms`, `webhook` |
| `observability/` | `pkg.krewire.com/go/observability` | `telemetry` (incl. `health`, metrics, tracing, redacted logs) |
| `runtime/` | `pkg.krewire.com/go/runtime` | `wasm`, `workgraph` |
| `infra/` | `pkg.krewire.com/go/infra` | `conformance`, `contract`, `deploy`, `engine`, `provider`, `providers`, `schema`, `state`, `store` |
| `ai/` | `pkg.krewire.com/go/ai` | `agent`, `boost`, `conformance`, `core`, `memory`, `persona`, `providers`, `sdlc`, `tools` |
| `mcp/` | `pkg.krewire.com/go/mcp` | `auth`, `server`, `transport` |
| `testing/` | `pkg.krewire.com/go/testing` | Assertions, `browser`, `gotest`, `http`, `mutate`, `perturb`, `quarantine`, `synctime`, `ui` |
| `app/` | `pkg.krewire.com/go/app` | Composite application runtime (`config`, `data`, `http`, `infra`, `mail`, `scaffold`, `security`, `testkit`, `tui`, `ui`, `worker`) |

Internal repository conformance/toolchain helpers live under `internal/devtools/` and are not part of the public library surface.

## Installation

```bash
go get pkg.krewire.com/go/core@v0.1.0
go get pkg.krewire.com/go/data@v0.1.0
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
