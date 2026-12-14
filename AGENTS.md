# AGENTS.md — Krewire Core Monorepo

Agent guide for AI agents working inside the foundational `krewire` repository ([https://krewire.com](https://krewire.com)).

This repository is structured as a **Pure Multi-Module Monorepo** comprising **36 independent domain modules** coordinated locally via `go.work`, with zero `go.mod` at the repository root.

## Language Standards

- **Write all stored artifacts strictly in English** — code, comments, docstrings, docs, commit messages, specifications, and reports.
- If the human writes in Indonesian or another language, reply in the human's language in chat dialogue, but maintain all repository files and code artifacts in English.

## Architecture Rules & Invariants

Strict downward-only dependencies (Pyramid Architecture ADR-001):
```text
templates/boost ──► krew ──► <module> (web, orm, sec, router) ──► model, errs ──► Go Stdlib
```
- `model` (Layer 1) may depend only on standard library packages and `errs`.
- No module or library under `krewire/` may **ever** import `krew` or CLI tooling.
- **Port & Adapter Rule**: Foundational monorepo is 100% Go Standard Library (pure-Go, CGO-free). Third-party database drivers (`sqlite`, `postgres`, `mysql`, `redis`) and frontend compiler plugins (`svelte`, `tailwind`, `vue`) reside exclusively in `krewire/hub/*`.
- Single Source of Truth (SSOT): no duplicate literals, tables, or constants.

## Multi-Module Monorepo Layout

Every package is an independent Go module with its own `go.mod`. Because `go.work` also references sibling modules (`../hub/*`, `../ui/*`), running `go vet ./...` or `go test ./...` at the `krewire/` root fails; target local modules explicitly instead:
```bash
# Testing a specific module:
cd orm && go test -v ./...
# Running across all 35 local modules from krewire/ root:
for mod in $(awk '/^\t\.\//{print $1"/..."}' go.work); do go test "$mod" || exit 1; done
```

### Downstream Blast Radius
Changes to `krewire/*` immediately propagate via `go.work` to `hub`, `tui`, `agent`, `krew`, `auth`, `cloud`, `dash`, and `krewire.com`. Run `../bin/krew ws verify --affected --docs --imports` from the workspace root after modifying shared core APIs.

## Task & Progress Tracking (GitHub Issues SSOT)

1. **GitHub Issues as Single Source of Truth:**
   - Active tasks, features, and fixes are tracked as GitHub Issues under `krewire/krewire`.
   - Every issue body contains a structured checklist with `- [ ]` and `- [x]` checkboxes.

2. **Automated Agent & Developer Progress Workflow:**
   - **Discovering tasks:**
     ```bash
     gh issue list -R krewire/krewire --state open --json number,title,url
     gh issue view <number> -R krewire/krewire --json title,body
     ```
   - **Verifying completion:** Run all 4 mandatory quality gates.
   - **Updating status:** When a task is implemented and verified by tests, check off the checklist item (`- [ ]` → `- [x]`) in the GitHub Issue body. Commits must reference the issue number (`feat(scope): implement feature (ref #<IssueNumber>)`). Close the issue once all tasks are completed.

## Idiomatic Go Directory Structure Standard

All Go repositories and modules in Krewire must follow idiomatic Go layout conventions:

- **No `src/` Directory**: Never place Go source code under a `src/` directory. Packages belong directly at the module/repository root or in domain-named directories so import paths remain clean and concise.

| Directory | Function & Convention |
|---|---|
| `<domain>/` (at repo/module root) | Public, importable library packages (e.g., `orm/`, `router/`, `sec/`). Keep packages cohesive and independently importable. |
| `cmd/<app>/` | Minimal `main` entrypoints for binaries and CLIs (`main.go`). Delegate domain logic to library or `internal/` packages. |
| `internal/` | Private packages whose visibility is enforced by the Go compiler—cannot be imported by external repositories or modules. |
| `testdata/` | Fixtures and sample data for `go test` (automatically ignored by `go build`). |
| `examples/` | Standalone, runnable example applications demonstrating library usage. |
| `docs/` | Technical documentation, architecture decision records, and guides. |
| `templates/` | Scaffolding blueprints and starter templates. |

In multi-module repositories (such as `krewire/`), each top-level domain directory owns its own `go.mod`, coordinated locally via `go.work` with no root `go.mod`.

## Git Commit & Push Convention

- **Commit per Scope**: Group changes logically and create separate commits per scope/module rather than lumping unrelated changes together.
- **Conventional Commits**: Use `<type>(<scope>): <description>` (e.g., `feat(orm): ...`, `fix(router): ...`, `docs(agents): ...`, `chore(docker): ...`).
- **Auto Commit & Push**: Once a task is complete and verified against quality gates, commit changes per scope and push directly to the remote branch (`git push`).

## Quality Gates

Before finishing any task, run all 4 gates across every modified module (or all 35 local modules):
```bash
gofmt -l .        # must return 0 lines
for mod in $(awk '/^\t\.\//{print $1"/..."}' go.work); do
  go vet "$mod" && go test "$mod" && CGO_ENABLED=0 go build "$mod" || exit 1
done
```


---

## Krewire MCP (AI-Native Engineering)

All AI coding agents and contributors should use **Krewire MCP** to ground architectural decisions, `.kiw` UI usage, migrations, and documentation lookups in the authoritative ecosystem state:

- **Architecture & Layering**: `get_ecosystem()`, `get_architecture_rules()`, `check_layering_rule(from, to)` (remote MCP) · `kiw_ecosystem_topology`, `kiw_check_import`, `kiw_ws_sync_check` (local `krew mcp`)
- **Documentation & Verification**: `search_docs(query, locale, limit)`, `get_doc(path, locale)`, `list_docs(locale)` (remote MCP) · `kiw_check_docs`, `kiw_verify`, `kiw_context` (local `krew mcp`)
- **UI Components & Packages**: `list_components(category)`, `get_component(name)`, `recommend_packages` (remote MCP)
- **CLI & Scaffolding**: `get_cli_commands()`, `generate_migration(table_name, migration_name)`, `scaffold_project_config(template, name)` (remote MCP) · `kiw_inspect_project`, `kiw_list_routes`, `kiw_make_scaffold`, `kiw_get_metrics`, `kiw_run_tests` (local `krew mcp`)

### Setup & Installation

#### Option A: Remote MCP Server (Recommended)
Connect any MCP-compatible client (Antigravity, Cursor `.cursor/mcp.json`, Claude Desktop `claude_desktop_config.json`) to the single unified endpoint `https://krewire.com/mcp` (JSON-RPC over POST, SSE over GET):

```json
{
  "mcpServers": {
    "krewire": {
      "url": "https://krewire.com/mcp"
    }
  }
}
```

#### Option B: Local Workspace MCP (`krew mcp --stdio`)
Install `krew` (`curl -fsSL https://krewire.com/scripts/install.sh | sh` or `go install github.com/krewire/krew/cli@latest`) and configure:

```json
{
  "mcpServers": {
    "krewire-local": {
      "command": "krew",
      "args": ["mcp", "--stdio"]
    }
  }
}
```

Full reference: `https://krewire.com/docs/getting-started/mcp-server`
