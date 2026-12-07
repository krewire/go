# AGENTS.md — Krewire Auth Monorepo

Agent guide for AI agents working inside the `auth` repository ([krewire.com](https://krewire.com)).

`auth` provides shared identity and access primitives for Krewire products:
users, password + TOTP authentication, sessions, personal access tokens, RBAC
primitives, audit events, and the `server` daemon.

## Monorepo Layout (Pure Multi-Module Monorepo)

Coordinated via `go.work` across 12 independent Go modules:
- `audit`: Audit event model and tamper-evident event logging.
- `conformance`: Multi-platform cross-compilation and layering verification.
- `delegation`: Scoped token delegation and service account grants.
- `identity`: Users, passwords (PBKDF2), TOTP, sessions, reset tokens, personal access tokens.
- `middleware`: Session/PAT authentication, RBAC guards, CSRF, trusted-proxy helpers.
- `rbac`: Permission/role primitives and tenant-aware evaluation.
- `server`: Production identity daemon entrypoint (`main.go`), database pooling, and server lifecycle.
- `sso`: OAuth2/OIDC client and SAML 2.0 SP helpers.
- `state`: Durable session state persistence.
- `version`: Version metadata.
- `web`: Web-based authentication UI, login, registration, 2FA prompt.
- `webauth`: WebAuthn / FIDO2 primitives.

## Invariants

- **Pure Go & CGO-Free**: All modules must compile with `CGO_ENABLED=0`.
- **Database Isolation**: Third-party database drivers are consumed via `krewire/hub/*`.
- **Downward Dependencies & Zero Peer Coupling**: Follow 6-layer pyramid architecture rules (Layer 4); never import `github.com/krewire/services/cloud` or `github.com/krewire/dash`.
- **Language Standards**: All code, docstrings, commit messages, and documentation strictly in English. If the human writes in Indonesian or another language, reply in their language in chat while keeping stored artifacts in English.

## Quality Gates

Before concluding any work:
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
