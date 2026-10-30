# Krewire Cloud — Developer & Contributor Documentation

Welcome to the **Krewire Cloud** repository documentation. This repository (`github.com/krewire/cloud`) implements the hybrid Platform-as-a-Service (PaaS) engine and multi-tenant cloud control plane for Krewire.

## Documentation Index

- [Getting Started](getting-started.md): Local development setup, configuration, running the cloud server, and local testing.
- [Architecture & Design](architecture.md): Control plane design, supervisor lifecycle, gateway routing, secrets management, and billing metering.
- [Contributing Guide](contributing.md): Contribution guidelines, testing requirements, quality gates, and code standards.

## Platform Scope & Responsibilities

- **Unified Multi-Workload Runtime**: Orchestrates and executes all eight Krewire workload kinds (`app`, `cli`, `site`, `book`, `worker`, `service`, `gateway`, `infra`).
- **Dynamic Gateway & Routing**: Handles domain routing, TLS termination, and reverse-proxying traffic to live workload instances.
- **Process Supervisor & Health**: Monitors workload process trees, implements automated recovery and backoff restart policies, and healthcheck probing.
- **Zero-Trust Security & Secrets**: Native mTLS encryption between workers and control plane, plus encrypted envelope secret management.
- **Metering & Quota Enforcement**: Tracks resource consumption (CPU seconds, memory-hours, egress bandwidth) and enforces open-core tier limits.
