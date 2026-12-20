# AGENTS.md — Krewire Go Monorepo

Agent guide for AI coding agents working inside `github.com/krewire/go` ([https://github.com/krewire/go](https://github.com/krewire/go), package registry [https://go.krewire.com](https://go.krewire.com)).

This repository is a **Pure Multi-Module Monorepo** comprising **85 independent Go modules** under `go.krewire.com/*` coordinated via `go.work`, with no root `go.mod`.

## Language & Documentation Standards

- **Write all stored artifacts strictly in English** — code, comments, docstrings, documentation, commit messages, specifications, and reports.
- Never use local filesystem paths in documentation; use GitHub URLs (`https://github.com/krewire/go/...`) or `go.krewire.com/...`.
- If the human writes in Indonesian or another language, reply in the human's language in chat dialogue while keeping all repository files in English.

## Architecture Rules & Invariants

- **Modular Libraries, Not a Framework**: Every module is independently importable (`go get go.krewire.com/<category>/<module>`).
- **Three Pillars**: **Secure** (`SafePath`, `SafeHTTPClient`, PBKDF2, `${env:NAME}`), **Sustainable** (lean RAM, `CGO_ENABLED=0`, MIT), and **Scalable** (reversible provider swapping, strict decoupling).
- **Downward-Only Dependencies**:
  - `core/errors` depends only on the Go standard library.
  - `core/model` depends only on the Go standard library and `core/errors`.
  - No library module under `go/` may import `krew` CLI tooling.
- **No Hardcoding (Strict SSOT Rule)**: Never hardcode secrets, URLs, ports, magic literals, duplicated palette/token tables, copied `krewire.css` stylesheets, or inline `<style>`/`<script>` blocks inside `web/docs`, `web/server`, or templates. Always consume the canonical single design system (`go.krewire.com/ui/styles`, `go.krewire.com/ui/components`, `go.krewire.com/ui/ts`) and `core/env` / `core/config`.
- **No `src/` Directory**: Place Go packages directly under domain/category directories (`core/`, `security/`, `data/`, `web/`, `messaging/`, `async/`, `observability/`, `runtime/`, `api/`, `cloud/`, `ai/`, `mcp/`, `tui/`, `ui/`, `devtools/`, `cmd/`).

## Quality Gates

Before completing any task, run all 4 gates across every modified module (or all local modules):
```bash
gofmt -l .
for mod in $(awk '/^\t\.\//{print $1"/..."}' go.work); do
  go vet "$mod" && CGO_ENABLED=0 go build -o /dev/null "$mod" 2>/dev/null || CGO_ENABLED=0 go build "$mod" && go test "$mod" || exit 1
done
```

## AI-Native Engineering & Krewire MCP

This repository ships with [`.mcp.json`](https://github.com/krewire/go/blob/main/.mcp.json) and [`llms.txt`](https://github.com/krewire/go/blob/main/llms.txt) for AI-Native Engineering workflows:
- **Remote MCP**: `https://krewire.com/mcp` (`get_ecosystem`, `get_architecture_rules`, `check_layering_rule`, `search_docs`, `list_components`)
- **Local Workspace MCP**: `krew mcp --stdio` (`kiw_ecosystem_topology`, `kiw_check_import`, `kiw_verify`, `kiw_run_tests`)

## Git Commit & Push Convention

- **Conventional Commits per Scope**: `<type>(<scope>): <description>` (e.g., `feat(tui): ...`, `fix(data/orm): ...`, `docs(agents): ...`).
- **Auto Commit & Push**: Commit per scope and push to `main` once quality gates pass.
