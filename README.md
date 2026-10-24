# Krewire Cloud (`github.com/krewire/cloud`)

Private enterprise hybrid Platform-as-a-Service (PaaS) and multi-tenant cloud control plane for the Krewire ecosystem.

Adheres to [ADR-C9L2P](file:///home/reasvyn/workspace/krewire/internal/docs/adr/ADR-C9L2P-hybrid-paas-platform-architecture.md) (**Model C: Hybrid Open-Core PaaS & Managed Cloud SaaS**).

## Architecture

`krewire/cloud` provides the unified execution, orchestration, and hosting engine for all eight Krewire workload kinds:

```text
                                  Krewire Cloud Engine
                                           │
         ┌───────────────────┬─────────────┴───────┬───────────────────┐
         ▼                   ▼                     ▼                   ▼
 [pkg/controlplane]     [pkg/runner]        [pkg/supervisor]     [pkg/gateway]
 - Tenant Isolation     - Hermetic Builder  - Process Pool       - Host-based Routing
 - Project & Env State  - CGO-Free Builds   - Port Allocator       (*.krewire.dev)
 - Deployment Records   - Artifact Bundler  - Zero-Downtime Rest - Custom Domains
```

## Subsystems

- **`pkg/controlplane`**: Multi-tenant workspace store, project lifecycle management, deployment records, environment variable secrets, and resource constraints.
- **`pkg/runner`**: Hermetic, pure-Go workload compiler producing compact, zero-overhead standalone binaries (`CGO_ENABLED=0`, `-s -w`).
- **`pkg/supervisor`**: Dynamic process pool supervisor. Allocates internal localhost ports, injects environment variables, probes health status, and ensures zero-downtime rolling deploys.
- **`pkg/gateway`**: Dynamic host-based edge reverse proxy with zero-downtime routing table reloading, forwarding traffic from `*.krewire.dev` and custom domains to active workload ports.
- **`pkg/billing`**: Quota evaluation and resource metering (memory caps, project counts, bandwidth limits) designed for SaaS monetization and Midtrans payment webhooks.
- **`pkg/api`**: REST API endpoints consumed by developer tooling (`kiw deploy --cloud`), CI/CD webhooks, and the Krewire Cloud Web Console.
- **`cmd/krewire-cloud-server`**: Unified, single-binary daemon deployable on any Linux VPS or central Kubernetes/Docker infrastructure.

## Getting Started

### Run the Control Plane & Gateway Daemon

```bash
cd cloud
go run ./cmd/krewire-cloud-server
```

Environment variables:
- `PORT`: HTTP port for API & Gateway (default: `8443`)
- `CLOUD_DOMAIN`: Base wildcard domain (default: `krewire.dev`)

### Run Tests

```bash
cd cloud
go test -v ./...
```
