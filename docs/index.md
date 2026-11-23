# Krewire Cloud — Developer & Contributor Documentation

Welcome to the **Krewire Cloud** repository documentation. This repository (`github.com/krewire/cloud`) implements a single-node Platform-as-a-Service (PaaS) engine and multi-tenant control plane for Krewire.

## Documentation Index

- [Getting Started](getting-started.md): Local development setup, configuration, running the cloud server, and local testing.
- [Platform Capability](platform-capability.md): Cloud's role as a horizontal platform capability. Covers responsibilities, consumer interfaces, versioning, Auth boundaries, current and planned integrations, operating modes, maturity, and operational prerequisites.
- [Tenant Workload Isolation Boundary](tenant-isolation-boundary.md): Threat models, trust modes and per-mode guarantees (`host_process` vs `namespace_sandbox`), the Linux namespace sandbox, launch provenance for toolchain and AI-agent deploys, residual risks, and the conformance suite.
- [AI Agent Isolated Runtime & Sandboxing](agent-runtime-sandbox.md): Policy-governed runtime sandboxes for autonomous AI agents, versioned execution profiles, human-in-the-loop Dash approval flow, and audit trails.
- [Operational Reliability & Disaster Recovery](reliability-and-recovery.md): SLIs, proposed SLO targets, backup schedules, verified automated restore drill test evidence, and operational runbooks.
- [Architecture & Design](architecture.md): Package layout, plus control plane, supervisor, gateway, and runner internals.
- [Contributing Guide](../CONTRIBUTING.md): Contribution guidelines, testing requirements, quality gates, and code standards.

## Platform Scope & Responsibilities

What is implemented today (details and evidence in [platform-capability.md](platform-capability.md)):

- **Go workload runtime**: builds a Go `main` package with `CGO_ENABLED=0` and runs it as a supervised process. Other Krewire workload kinds are not supported yet.
- **Host-based routing**: proxies `<slug>.<CLOUD_DOMAIN>` to the active instance, with rate limiting and security headers. TLS is terminated by an external reverse proxy.
- **Process supervision and health**: health-probed blue/green swaps, plus automatic restart with backoff.
- **Tenancy and quotas**: tenant-scoped API access through Krewire Auth RBAC, and a project-count limit per tenant.

Libraries that exist but are not used by the server yet: mTLS certificate issuance (`pkg/mtls`), secret templating and rotation (`pkg/secrets`), usage metering (`pkg/billing`), and compliance helpers (`pkg/compliance`).
