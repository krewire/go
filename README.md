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

Modules under `go/` must **never** import `krew/`, `krewire/`, or product repositories. Inside this repository the
[Dependency Policy](docs/foundation/dependency-policy.md) applies: imports go to the standard library, to first-party
modules on the same or a lower layer (same-layer only while the production-and-test graph stays acyclic), and to the
approved official drivers in `data/db/*`; upward imports and cycles are forbidden. Product/platform peer isolation is a
separate rule between the product repositories. The numbering above is the ecosystem view; the policy's contract layer
ids count from the bottom (`core` 1, other libraries 2, `app` and `internal/devtools` 3).

## Workspace Modules (`go.work`)

`go.work` has 18 entries: 16 libraries, the `app` runtime module, and the `internal/devtools` tooling module
(see the generated [module inventory](docs/modules/inventory.md)).

| Module | Import Root | Key Submodules |
|---|---|---|
| `core/` | `pkg.krewire.com/go/core` | Ecosystem contracts only: `errors`, `model`, `env`, `log`, `service`, `runner`, `lifecycle`, `plugin`, `version` |
| `util/` | `pkg.krewire.com/go/util` | Zero-dep utilities & value types: `id`, `money`, `pagination`, `functional` |
| `config/` | `pkg.krewire.com/go/config` | Typed config loader (`defaults < YAML < env`) |
| `data/` | `pkg.krewire.com/go/data` | ORM root, `db/{sqlite,postgres,mysql,mongodb,elasticsearch,redis,search}`, `migrate`, `schema`, `repository`, `seeder`, `faker`, `fs`, `file`, `storage`, `media` |
| `cache/` | `pkg.krewire.com/go/cache` | Memory, file (`data/cache`), and distributed caching |
| `web/` | `pkg.krewire.com/go/web` | `assets`, `contract`, `docs`, `http`, `i18n`, `markdown`, `router`, `server` (incl. `session`, `health`, `idempotency`), `vanity` |
| `security/` | `pkg.krewire.com/go/security` | `auth`, `crypto`, `http`, `license`, `validation` |
| `async/` | `pkg.krewire.com/go/async` | `bus` (CQRS), `feature`, `lock`, `process`, `queue`, `resilience`, `schedule`, `task`, `worker`, `workflow` |
| `messaging/` | `pkg.krewire.com/go/messaging` | `broadcast`, `collab`, `event` (event bus), `mail`, `notification`, `sms`, `webhook` |
| `observability/` | `pkg.krewire.com/go/observability` | `telemetry` (incl. `health`, metrics, tracing, redacted logs) |
| `runtime/` | `pkg.krewire.com/go/runtime` | `wasm`, `workgraph` |
| `infra/` | `pkg.krewire.com/go/infra` | `conformance`, `contract`, `deploy`, `engine`, `provider`, `providers`, `schema`, `state`, `store` |
| `ai/` | `pkg.krewire.com/go/ai` | `conformance`, `core`, `memory`, `persona`, `providers`, `sdlc`, `tools` |
| `mcp/` | `pkg.krewire.com/go/mcp` | `auth`, `server` |
| `kiw/` | `pkg.krewire.com/go/kiw` | `.kiw` template DSL: parser, desugarer, formatter, linter (standard library only; consumed by `krewire/ui` and `krew`) |
| `testing/` | `pkg.krewire.com/go/testing` | Assertions, `browser`, `gotest`, `http`, `mutate`, `perturb`, `quarantine`, `synctime`, `ui` |
| `app/` | `pkg.krewire.com/go/app` | Composite application runtime (`config`, `data`, `http`, `infra`, `mail`, `security`, `term`, `testkit`, `view`, `worker`) |
| `internal/devtools/` | `pkg.krewire.com/go/internal/devtools` | Internal tooling, not public API: `conformance` (`archcheck`, `docscheck`, `depinventory`), `templates`, `toolchain` |

The first 16 rows are the library modules (`core` on contract layer 1, the others on layer 2); `app` and
`internal/devtools` are on layer 3. `internal/devtools` holds repository conformance and toolchain helpers and is not
part of the public library surface (Go's `internal/` rule).

UI and TUI packages live in the standalone public repository [`github.com/krewire/ui`](https://github.com/krewire/ui)
(`css/`, `ts/`, `web/`, `tui/`); the `.kiw` DSL they build on is the `kiw` module above. Several modules resolve
`github.com/krewire/ui/*` through `replace` directives, so keep a `krewire/ui` checkout at `../ui`.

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
go run ./internal/devtools/conformance/cmd/archcheck
```

Run the `go` commands in each module directory; see [CONTRIBUTING.md](CONTRIBUTING.md) for the full gates.

## Documentation

- [docs/index.md](docs/index.md) — Documentation hub
- [docs/getting-started.md](docs/getting-started.md) — Quick start
- [docs/modules/index.md](docs/modules/index.md) — Module reference
- [CONTRIBUTING.md](CONTRIBUTING.md) — Workspace layout, dependency rules, and quality gates
- [docs/foundation/dependency-policy.md](docs/foundation/dependency-policy.md) — Normative dependency policy
- [AGENTS.md](AGENTS.md) — AI agent guide
- [llms.txt](llms.txt) — Compact LLM context index
