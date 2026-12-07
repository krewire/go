# Krewire Cloud — Developer & Contributor Documentation

Welcome to the **Krewire Cloud** repository documentation. This repository (`github.com/krewire/services/cloud`) implements a single-node Platform-as-a-Service (PaaS) engine and multi-tenant control plane for Krewire.

## Documentation Index

- [Getting Started](getting-started.md): Local development setup, configuration, running the cloud server, and local testing.
- [Platform Capability](platform-capability.md): Cloud's role as a horizontal platform capability. Covers responsibilities, consumer interfaces, versioning, Auth boundaries, current and planned integrations, operating modes, maturity, and operational prerequisites.
- [Tenant Workload Isolation Boundary](tenant-isolation-boundary.md): Threat models, trust modes and per-mode guarantees (`host_process` vs `namespace_sandbox`), the Linux namespace sandbox, launch provenance for toolchain and AI-agent deploys, residual risks, and the conformance suite.
- [AI Agent Isolated Runtime & Sandboxing](agent-runtime-sandbox.md): Policy-governed runtime sandboxes for autonomous AI agents, versioned execution profiles, human-in-the-loop Dash approval flow, and audit trails.
- [Operational Reliability & Disaster Recovery](reliability-and-recovery.md): SLIs, proposed SLO targets, backup schedules, verified automated restore drill test evidence, and operational runbooks.
- [Architecture & Design](architecture.md): Package layout, plus control plane, supervisor, gateway, and runner internals.
- [Module Reference](modules/index.md): Detailed per-module documentation for all 13 Go modules in `cloud`.
- [Contributing Guide](../CONTRIBUTING.md): Contribution guidelines, testing requirements, quality gates, and code standards.

## Module Reference

All 13 modules live under `cloud/<module>/go.mod` and are coordinated by `cloud/go.work`. See [modules/index.md](modules/index.md) for the dependency overview and verification commands.

- [agentruntime](modules/agentruntime.md): Policy-governed AI agent execution profiles, workspace confinement, approval gating, and audit logging.
- [api](modules/api.md): REST `/api/v1` control-plane API, Git webhooks, SSE log streaming, launch provenance, and web console.
- [billing](modules/billing.md): Subscription plan tiers (`free`, `pro`, `team`, `enterprise`), quota limits, and in-memory usage metering.
- [compliance](modules/compliance.md): Indonesian UU PDP data residency validation, AES-256-GCM PII encryption, and access auditing.
- [conformance](modules/conformance.md): Architectural boundary, downward-only layering, `CGO_ENABLED=0`, and cross-compilation test suite.
- [controlplane](modules/controlplane.md): Tenant, project, deployment, and log persistence (`Store`, `SQLiteStore`, `MemoryStore`, `LogBatcher`, `LogBroadcaster`).
- [gateway](modules/gateway.md): Host-based reverse proxy, credential stripping, token-bucket rate limiting, streaming deadlines, and ACME TLS.
- [mtls](modules/mtls.md): In-process ECDSA P-256 root CA and TLS 1.3 mutual-TLS server/client configuration helpers.
- [runner](modules/runner.md): Hermetic CGO-free `go build` runner with source confinement and build environment sanitization.
- [secrets](modules/secrets.md): Secret store interface, `${env:NAME}` / `${secret:NAME}` template resolution, and scheduled rotation.
- [server](modules/server.md): `krewire-cloud-server` daemon entrypoint, config loading, startup restore, and graceful draining.
- [supervisor](modules/supervisor.md): Workload process supervision, health probing, blue/green swaps, Linux namespace sandbox, and egress proxy.
- [version](modules/version.md): Canonical Cloud semantic version (`0.2.0`) and ecosystem minimum version declarations.

## Platform Scope & Responsibilities

What is implemented today (details and evidence in [platform-capability.md](platform-capability.md)):

- **Go workload runtime**: builds a Go `main` package with `CGO_ENABLED=0` and runs it as a supervised process. Other Krewire workload kinds are not supported yet.
- **Host-based routing**: proxies `<slug>.<CLOUD_DOMAIN>` to the active instance, with rate limiting and security headers. TLS is terminated by an external reverse proxy.
- **Process supervision and health**: health-probed blue/green swaps, plus automatic restart with backoff.
- **Tenancy and quotas**: tenant-scoped API access through Krewire Auth RBAC, and a project-count limit per tenant.

Libraries that exist but are not used by the server yet: mTLS certificate issuance (`mtls`), secret templating and rotation (`secrets`), usage metering (`billing`), and compliance helpers (`compliance`).
