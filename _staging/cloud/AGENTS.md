# AGENTS.md — Krewire Cloud PaaS Monorepo

Agent guide for AI agents working inside the `cloud` repository ([krewire.com](https://krewire.com)).

`cloud` is the private Platform-as-a-Service (PaaS) engine and multi-tenant control plane for the Krewire ecosystem: a horizontal platform capability that builds, runs, and routes Go workloads.

## Monorepo Layout (Pure Multi-Module Monorepo)

Coordinated via `go.work` across 13 independent Go modules:
- `agentruntime`: Autonomous agent process execution engine.
- `api`: REST API, Git push webhook, SSE log streaming.
- `billing`: Usage metering and plan quotas.
- `compliance`: Automated security compliance audits.
- `conformance`: Conformance testing and boundary guards.
- `controlplane`: Multi-tenant workspace store and project state.
- `gateway`: Host-based edge reverse proxy and TLS routing.
- `mtls`: Mutual TLS identity and certificates.
- `runner`: Hermetic, pure-Go workload compiler (`CGO_ENABLED=0`).
- `secrets`: Encrypted secrets storage.
- `server`: Production cloud server daemon entrypoint (`main.go`).
- `supervisor`: Dynamic process pool supervisor with port allocation and rolling deploys.
- `version`: Version metadata.

## Invariants

- **Pure Multi-Module Monorepo**: No `go.mod` at repository root; coordinated via `go.work`.
- **Pure Go & CGO-Free**: All code must compile cleanly with `CGO_ENABLED=0`.
- **Zero Lateral Peer Coupling**: Never import `github.com/krewire/dash` directly.
- **Language Standards**: All code, docstrings, and commit messages strictly in English. If the human writes in Indonesian or another language, reply in their language in chat while keeping stored artifacts in English.

## Quality Gates

```bash
gofmt -l .
for mod in $(awk '/^\t\.\//{print $1"/..."}' go.work); do
  go vet "$mod"
  go test "$mod"
  CGO_ENABLED=0 go build "$mod"
done
```


---

## Krewire MCP (AI-Native Engineering)

All AI coding agents and contributors should use **Krewire MCP** to ground architectural decisions, `.kiw` UI usage, migrations, and documentation lookups in the authoritative ecosystem state:

- **Architecture & Layering**: `get_ecosystem()`, `get_architecture_rules()`, `check_layering_rule(from, to)`
- **Documentation**: `search_docs(query, locale, limit)`, `get_doc(path, locale)`, `list_docs(locale)`
- **UI Components**: `list_components(category)`, `get_component(name)`
- **CLI & Scaffolding**: `get_cli_commands()`, `generate_migration(table_name, migration_name)`, `scaffold_project_config(template, name)`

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
