# Krewire Go (`github.com/krewire/go`)

> **Krewire is an end-to-end, Go-first polyglot digital SDLC ecosystem engineered to build, run, and scale secure, sustainable, and scalable software products from specification to production.**

Official open-source foundational Go monorepo for **Krewire Libraries** ([https://github.com/krewire/go](https://github.com/krewire/go)), served via the canonical package registry **[https://pkg.krewire.com](https://pkg.krewire.com)**.

The repository operates as a **Pure Multi-Module Monorepo** comprising **85 independent Go modules** coordinated via `go.work`, with no root `go.mod` and `CGO_ENABLED=0` pure-Go compilation.

## Domain Categories

| Category | Modules (`pkg.krewire.com/go/<category>/<module>`) |
|---|---|
| `core/` | `app`, `config`, `env`, `errors`, `functional`, `lifecycle`, `log`, `model`, `plugin`, `resolver`, `version` |
| `security/` | `auth`, `crypto`, `http`, `validation` |
| `data/` | `cache`, `db`, `file`, `fs`, `mysql`, `orm`, `postgres`, `redis`, `search`, `sqlite`, `storage` |
| `web/` | `assets`, `docs`, `http`, `i18n`, `inertia`, `markdown`, `router`, `server`, `svelte`, `tailwind`, `vanity`, `vue` |
| `messaging/` | `broadcast`, `collab`, `event`, `mail`, `notification`, `sms` |
| `async/` | `feature`, `process`, `queue`, `resilience`, `schedule`, `task`, `workflow` |
| `observability/` | `telemetry` |
| `runtime/` | `wasm`, `workgraph` |
| `api/` | `commerce`, `contract` |
| `cloud` | Enterprise PaaS & infrastructure primitives |
| `ai/` | `agent`, `boost`, `conformance`, `core`, `memory`, `persona`, `providers`, `sdlc`, `tools` |
| `mcp/` | `transport` |
| `tui/` | `core`, `term` |
| `ui/` | `components`, `core`, `dsl`, `editors`, `form`, `js`, `kiw`, `node`, `panel`, `styles`, `widget` |
| `devtools/` | `conformance`, `templates`, `testing`, `toolchain` |
| `cmd/krewire-go` | Package registry & vanity import server (`pkg.krewire.com/go`) |

## AI-Native Engineering & Quality Gates

- Agent Guide: [`AGENTS.md`](https://github.com/krewire/go/blob/main/AGENTS.md)
- Machine-readable Index: [`llms.txt`](https://github.com/krewire/go/blob/main/llms.txt)
- MCP Configuration: [`.mcp.json`](https://github.com/krewire/go/blob/main/.mcp.json)

```bash
gofmt -l .
for mod in $(awk '/^\t\.\//{print $1"/..."}' go.work); do
  go vet "$mod" && CGO_ENABLED=0 go build -o /dev/null "$mod" 2>/dev/null || CGO_ENABLED=0 go build "$mod" && go test "$mod" || exit 1
done
```
