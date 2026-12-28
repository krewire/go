# `toolchain/mcpclient`

Import: `pkg.krewire.com/go/internal/devtools/toolchain/mcpclient`

Status: Experimental (krewire/krewire#155).

## Purpose

Policy-governed, opt-in client for external [Model Context Protocol](https://modelcontextprotocol.io) servers. A Krewire agent can discover and call tools on servers that are **explicitly configured and enabled**, through the same approval boundary as its built-in tools. Nothing connects by default, deterministic `krew` commands never need it, and the configuration is frozen when the `Manager` is created: an agent cannot add servers, change credentials, or widen permissions during a run.

Krewire's own MCP *server* (`krew mcp`) is unrelated and unchanged.

## Configuration (`krewire.mcp-clients/v1`)

```json
{
  "schema": "krewire.mcp-clients/v1",
  "servers": [
    {
      "name": "files", "enabled": true, "transport": "stdio",
      "command": "/usr/local/bin/files-mcp", "args": ["--root", "."],
      "env": {"FILES_API_TOKEN": "${env:FILES_API_TOKEN}"},
      "tools": {"allow": ["read_file", "write_file"], "sensitive": ["write_file"]},
      "timeouts": {"connect": "10s", "call": "30s"},
      "limits": {"max_response_bytes": 1048576, "max_concurrency": 4, "max_output_bytes": 65536}
    },
    {
      "name": "tracker", "enabled": false, "transport": "http",
      "url": "https://mcp.example.com/mcp",
      "headers": {"Authorization": "Bearer ${env:TRACKER_TOKEN}"},
      "tools": {"allow": ["*"], "sensitive": ["*"]}
    }
  ]
}
```

- `name` is the identity and namespace (`[a-z0-9-]`, ≤ 32). Tools are exposed as `mcp__<server>__<tool>`; a clash with a reserved (built-in) name fails discovery.
- Credentials must be `${env:NAME}` references; literal values for secret-looking headers or variables are rejected. Resolved values are redacted from results, errors, and events.
- stdio servers see only `PATH` plus their configured `env`. They start in their own process group (`sandbox.StartGroup`); when the server stops or exits, its remaining descendants are killed (Unix). HTTP servers must use `https` unless the host is loopback; redirects are not followed.
- `tools.allow` is required. Tools not on it are never exposed. `tools.sensitive` lists tools (or `*`) that need approval on every call.
- Unknown fields are rejected so a typo cannot silently drop policy.

## Policy and approval

Before any traffic for a call, the `Manager` checks, in order: the name is an exposed, discovered, non-stale tool; it is allowlisted; the arguments satisfy the input schema's `required` (and `additionalProperties: false`); and, for sensitive tools, the `Approver` consents. A tool is sensitive when configured so **or** when its annotations say it may modify state (`destructiveHint: true` or `readOnlyHint: false`). Annotations can only add restrictions; they never authorize a call.

`SignedApprover(secret, approvers, records)` approves a call only with an HMAC-signed `contract.ApprovalRecord` (create it with `policy.Sign`) whose scope is `ApprovalScope(server, tool, args)` — bound to the exact arguments, so it cannot be replayed for different input.

## Example

`mcpclient` is an internal package: only code under `pkg.krewire.com/go/` (for example `krew` integrations built in this workspace) can import it.

```go
package main

import (
	"context"
	"fmt"
	"log"

	"pkg.krewire.com/go/internal/devtools/toolchain/mcpclient"
)

func main() {
	cfg, err := mcpclient.LoadConfig(".krewire/mcp-clients.json")
	if err != nil {
		log.Fatal(err)
	}
	m, err := mcpclient.New(cfg, mcpclient.Options{
		Reserved: []string{"read_file", "run_command"}, // built-in agent tools
		Approver: func(ctx context.Context, req mcpclient.ApprovalRequest) error {
			return fmt.Errorf("%s needs a human approval for scope %s", req.Name, req.Scope)
		},
		Observer: func(e mcpclient.Event) { fmt.Printf("evidence: %+v\n", e) }, // redacted
	})
	if err != nil {
		log.Fatal(err)
	}
	defer m.Close()

	tools, rejected, err := m.Discover(context.Background())
	if err != nil {
		log.Fatal(err)
	}
	for _, r := range rejected {
		fmt.Println("skipped invalid tool:", r)
	}
	for _, t := range tools { // register in the agent tool registry
		fmt.Println(t.Name, t.Sensitive)
	}
	res, err := m.Call(context.Background(), "mcp__files__read_file", map[string]any{"path": "README.md"})
	if mcpclient.CodeOf(err) == mcpclient.CodeApprovalRequired {
		fmt.Println("denied until approved")
	} else if err == nil {
		fmt.Println(res.Content[0].Text)
	}
}
```

An agent adapter registers each `Descriptor` (name, description, input schema) in its tool registry and forwards calls to `Manager.Call`; the adapter for `krewire/agent`'s registry lives in that repository.

## Compatibility matrix

| Area | Supported | Not supported (rejected, never silently degraded) |
|---|---|---|
| Protocol versions | `2025-06-18` (offered), `2025-03-26` | any other version → `unsupported_version` |
| Transports | stdio (newline-delimited JSON-RPC); Streamable HTTP with JSON or SSE responses, `Mcp-Session-Id`, `MCP-Protocol-Version` | deprecated HTTP+SSE transport (`2024-11-05`); server-initiated GET streams |
| Server features | `tools/list` (pagination), `tools/call` (text, structured content, `isError`), `notifications/tools/list_changed` | resources, prompts, completion, logging |
| Client features | `notifications/cancelled` for abandoned calls | sampling, roots, elicitation (answered with JSON-RPC `-32601`) |
| Schema checks | input/output schema must be `type: object`; `required`, `additionalProperties: false` enforced on arguments | full JSON Schema validation |

Conformance evidence: `go test ./toolchain/mcpclient/...` runs the client against a fake stdio server (re-executed test binary) and an in-process Streamable HTTP server (JSON and SSE) covering valid/invalid handshakes, unsupported versions, missing capabilities, schema failures, pagination, list changes, collisions, denied and approved calls, malformed responses, server errors, disconnects, timeouts, cancellation, concurrency and response-size limits, redaction, and clean shutdown. No conformance beyond these tested behaviours is claimed.

## Follow-ups

- Confine the CPU, memory, and filesystem access of stdio servers. `toolchain/sandbox` provides an explicit environment and process-group teardown, not resource limits.
- Register `Descriptor`s in the `krewire/agent` tool registry and surface approvals through the shared approval/evidence contracts (#140).
