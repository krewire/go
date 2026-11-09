# Krewire Cloud (`github.com/krewire/cloud`)

Private, single-node Platform-as-a-Service engine and multi-tenant control plane for the
Krewire ecosystem. It builds Go workloads, runs them as supervised processes, and routes
`<project>.<CLOUD_DOMAIN>` traffic to them.

Cloud is a **horizontal platform capability**: any consumer can use it over HTTP, and it
does not depend on Krewire Panel or Krewire Dash. Its responsibilities, consumer
interfaces, versioning policy, Auth boundaries, current and planned integrations, and
maturity are defined in **[docs/platform-capability.md](docs/platform-capability.md)**.

Status: `v0.2.0`, pre-1.0. Only the self-hosted single-node mode is implemented. As of
2026-11-09 there is no live hosted deployment: `cloud.krewire.com` serves the Krewire
landing page, not this server. The intended direction is recorded in ADR-C9L2P in the
private `krewire/internal` repository
(`docs/adr/ADR-C9L2P-hybrid-paas-platform-architecture.md`).

## Architecture

```text
                          krewire-cloud-server (one process)
                                       │
       ┌───────────────────┬───────────┴─────────┬───────────────────┐
       ▼                   ▼                     ▼                   ▼
 [pkg/controlplane]   [pkg/runner]        [pkg/supervisor]     [pkg/gateway]
 - Tenants, projects  - go build,         - Child processes    - Host routing
 - Deployment records   CGO_ENABLED=0     - Port allocation      (<slug>.CLOUD_DOMAIN)
 - SQLite or memory   - linux/amd64       - Health-probed swap - Rate limit, headers
```

## Subsystems

- **`pkg/api`**: the REST API (`/api/v1/*`), the Git push webhook, deployment log
  streaming (SSE), a minimal server-rendered console, and login routes (delegated to
  Krewire Auth or served locally in dev mode).
- **`pkg/controlplane`**: tenants, projects, deployments, and deployment logs, stored
  in SQLite or in memory.
- **`pkg/runner`**: runs `go build` on a Go `main` package to produce a stripped static
  binary.
- **`pkg/supervisor`**: starts workloads on local ports, probes `/healthz` or `/`, swaps
  instances blue/green, and restarts crashed instances with backoff.
- **`pkg/gateway`**: host-based reverse proxy with per-IP rate limiting and security
  headers. It also contains an ACME TLS manager and a Redis rate-limit store, which the
  server does not use yet.
- **`pkg/billing`, `pkg/secrets`, `pkg/mtls`, `pkg/compliance`**: libraries the server
  does not use yet. There is no payment provider integration.
- **`cmd/krewire-cloud-server`**: the single-binary daemon.

## Getting Started

### Run the Control Plane & Gateway Daemon

This needs sibling checkouts of `auth`, `krew`, and `krewire` next to `cloud/` (see the
`replace` directives in `go.mod`).

```bash
cd cloud
CLOUD_DEV_AUTH=true CLOUD_DB_PATH=":memory:" go run ./cmd/krewire-cloud-server
```

Environment variables:
- `PORT`: plain-HTTP port for the API and gateway (default: `8443`).
- `CLOUD_DOMAIN`: base domain for workload hostnames (default: `krewire.dev`).
- `CLOUD_DB_PATH`: SQLite file (default: `./cloud.db`; `:memory:` for ephemeral).
- `AUTH_URL`: Krewire Auth server for delegated console login (default: `https://auth.krewire.com`).
- `CLOUD_DEV_AUTH`: `true` enables local login and an implicit developer session.
  Development only.

The full list is in [docs/platform-capability.md](docs/platform-capability.md#35-server-configuration).

### Run Tests

```bash
cd cloud
go test -v ./...
```
