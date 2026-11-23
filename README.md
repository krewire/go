# Krewire Cloud (`github.com/krewire/cloud`)

Private, single-node Platform-as-a-Service engine and multi-tenant control plane for the
Krewire ecosystem. It builds Go workloads, runs them as supervised processes, and routes
`<project>.<CLOUD_DOMAIN>` traffic to them.

Cloud is a **horizontal platform capability**: any consumer can use it over HTTP, and it
does not depend on Krewire Dash. Its responsibilities, consumer
interfaces, versioning policy, Auth boundaries, current and planned integrations, and
maturity are defined in **[docs/platform-capability.md](docs/platform-capability.md)**.

Status: `v0.2.0`, pre-1.0. Only the self-hosted single-node mode is implemented. As of
2026-11-09 there is no live hosted deployment: `cloud.krewire.com` serves the Krewire
landing page, not this server. The intended direction is recorded in ADR-C9L2P in the
private `krewire/internal` repository
(`docs/adr/ADR-C9L2P-hybrid-paas-platform-architecture.md`).

## Architecture & Subsystems

Krewire Cloud enforces strict separation between application orchestration, control-plane domain state, execution runtime, and edge gateways:

```text
cloud/
├── cmd/
│   └── krewire-cloud-server/    # Thin executable daemon entrypoint
├── internal/
│   └── app/                     # Configuration loading, daemon composition, and lifecycle
├── pkg/
│   ├── controlplane/            # Multi-tenant state (tenants, projects, deployments) in SQLite/memory
│   ├── runner/                  # Hermetic pure-Go static binary builder (CGO_ENABLED=0)
│   ├── supervisor/              # Process supervision, port allocation, health-probes, blue/green swap
│   ├── gateway/                 # Edge reverse proxy, host routing, rate limiting, and security headers
│   ├── api/                     # REST API (/api/v1/*), SSE logs, webhooks, and console UI
│   ├── agentruntime/            # Sandboxed autonomous agent runtime engine
│   ├── billing/                 # Resource metering and quota enforcement
│   ├── secrets/                 # Secret rotation and secure injection
│   ├── mtls/                    # Mutual TLS authentication helpers
│   └── compliance/              # Policy validation and audit logging
├── docker/                      # Production container deployment assets
└── docs/                        # Architectural and operational reliability guides
```

## Subsystems

- **`internal/app`**: Configuration parsing (`LoadConfig`), subsystem dependency wiring, HTTP multiplexing, and graceful process draining.
- **`pkg/api`**: the REST API (`/api/v1/*`), the Git push webhook, deployment log
  streaming (SSE), a minimal server-rendered console, and login routes (delegated to
  Krewire Auth or served locally in dev mode).
- **`pkg/controlplane`**: tenants, projects, deployments, and deployment logs, stored
  in SQLite or in memory. With SQLite, the server restores running workloads and their
  routes after a restart.
- **`pkg/runner`**: runs `go build` on a Go `main` package to produce a stripped static
  binary for the host platform, with an explicit minimal environment.
- **`pkg/supervisor`**: starts workloads on local ports with a minimal environment and
  their own process group (or, in `strict_enforced` mode, in a Linux namespace sandbox), optionally as an unprivileged user with rlimits (Linux), probes
  `/healthz` or `/`, swaps instances blue/green, and restarts crashed instances with
  backoff.
- **`pkg/gateway`**: host-based reverse proxy with per-IP rate limiting, security
  headers, per-project route ownership, and removal of Krewire credentials before
  proxying.
- **`pkg/agentruntime`**: sandboxed agent execution environment with strict workspace boundaries.
- **`pkg/billing`, `pkg/secrets`, `pkg/mtls`, `pkg/compliance`**: domain capabilities for enterprise hybrid PaaS.
- **`cmd/krewire-cloud-server`**: the single-binary daemon.

## Getting Started

### Run the Control Plane & Gateway Daemon

This needs sibling checkouts of `auth` and `krewire` next to `cloud/` (see the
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
- `CLOUD_SOURCE_ROOT`: directory API deploys may build from; each tenant uses
  `<CLOUD_SOURCE_ROOT>/<tenant_id>`. Unset disables `source_dir` deploys.
- `CLOUD_WORKLOAD_UID` / `CLOUD_WORKLOAD_GID`: run workloads as this unprivileged user
  (server must run as root). Without it, workloads run as the server's user.
- `CLOUD_RESTORE_ON_START`: `true` (default) relaunches, on startup, every project's last
  running deployment from its recorded build artifact and re-registers its routes after
  the health probe passes. Needs the SQLite store; `:memory:` has nothing to restore.

Restart behaviour: a graceful stop (SIGINT/SIGTERM) drains workloads but keeps their
desired state `running`. On the next start each one is checked (artifact present and
matching its recorded SHA-256, host not owned by another project), started on a new port
with the same environment and isolation, and routed once healthy. A deployment that cannot
be restored is marked `failed` with a `failure_reason` and gets no route; redeploy it. See
[restore after restart](docs/platform-capability.md#restore-after-restart).

Gateway responses (workload SSE streams, long downloads) are not cut by the server's 60 s
`WriteTimeout`: each write gets its own 30 s deadline.

Security notes: tenant creation needs the `superadmin` role, workloads and builds do not
inherit the server environment, and the gateway strips the Krewire session cookie and
PATs before proxying.

Workload isolation depends on `CLOUD_ISOLATION_MODE`:

- `trusted_only` (default): workloads are host processes (a separate user, a process
  group, optional Linux rlimits), not a container. Untrusted tenants are rejected.
- `strict_enforced` (Linux): every workload runs in a namespace sandbox with its own
  user, mount, PID and network namespaces, a read-only minimal filesystem, no
  capabilities, a seccomp filter, cgroup v2 memory/CPU/pids limits and egress only
  through an allow-list proxy. The server refuses to start if the host cannot enforce it.
- `permissive_dev`: local development only; requires `CLOUD_DEV_AUTH=true`.

Krewire Cloud is **not** safe for untrusted tenants on a shared host unless it runs in
`strict_enforced` mode on a host where the isolation conformance suite passes, and even
then the boundary is a shared kernel, not a VM. API, toolchain and AI-agent launches share
one admission and audit path; agent launches need an approval reference.
See [docs/tenant-isolation-boundary.md](docs/tenant-isolation-boundary.md) (threat model,
guarantees per mode, residual risks, conformance suite) and
[section 10](docs/platform-capability.md#10-reliability-security-and-operational-prerequisites).

The full list is in [docs/platform-capability.md](docs/platform-capability.md#35-server-configuration).

### Docker Compose & Database Container (`krewire-db`)

The repository includes a production-ready `docker-compose.yml` orchestrating the PaaS services and a dedicated PostgreSQL database container:

- **`krewire-db`**: Official PostgreSQL 17 relational database container (`image: krewire-db:latest`, `container_name: krewire-db`) bound to `127.0.0.1:5432`, configured via `.env` credentials, and backed by the persistent volume `krewire-db-data`.
- **`cloud-server`**: Containerized Cloud PaaS daemon exposed on port 8443.
- **`landing`**: Static promotional portal exposed on port 8092.

To launch the database container:

```bash
cd cloud
docker compose up -d krewire-db
```

To launch the entire platform stack:

```bash
docker compose up -d
```

### Run Tests

```bash
cd cloud
go test -v ./...
```

## Documentation Index

- [Documentation Hub](docs/index.md) — PaaS overview, control plane boundaries, and runtime models.
- [Architecture & Contract](docs/architecture.md) — Edge gateway routing, process supervisor, and multi-tenant isolation.
- [Getting Started Guide](docs/getting-started.md) — Local daemon setup, Docker Compose stack, and database configuration.
- [Contributing Guidelines](CONTRIBUTING.md) — Concurrency guidelines, quality gates, and commit standards.
