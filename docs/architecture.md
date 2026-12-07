# Krewire Cloud — Architecture & Internal Design

This document details the architectural layers and core subsystems within `github.com/krewire/services/cloud`.

## Subsystem Architecture

```text
                         cmd/krewire-cloud-server
                                    │
                               [api]  REST /api/v1, webhook, SSE logs, console
                                    │
         ┌──────────────────┬───────┴──────────┬───────────────────┐
         ▼                  ▼                  ▼                   ▼
  [controlplane]   [runner]     [supervisor]     [gateway]
  - SQLite/Memory      - go build       - Child processes    - Host routing
  - Tenants/Projects   - CGO_ENABLED=0  - Health probe/swap  - Reverse proxy
  - Deployments/Logs   - linux/amd64    - Restart w/ backoff - Rate limit/headers

  Libraries not used by the server yet: billing, secrets, mtls, compliance
```

## Package Overview

For responsibilities, consumer interfaces, Auth boundaries, operating modes, and how
mature each package is, see [platform-capability.md](platform-capability.md).

- **`controlplane`**:
  - The record of tenants, projects, deployments, and deployment logs.
  - Exposes the `controlplane.Store` interface, implemented by the pure-Go `SQLiteStore`
    and the thread-safe `MemoryStore`.

- **`gateway`**:
  - Ingress router that proxies HTTP traffic to running workload instances by `Host`
    (`<slug>.<CLOUD_DOMAIN>`), with per-IP rate limiting and security headers.
  - Contains an autocert (Let's Encrypt) TLS manager that caches to `CLOUD_CERT_DIR`. The
    server does not attach it to its listener yet; it serves plain HTTP behind a
    TLS-terminating proxy.

- **`supervisor`**:
  - Runs workloads as child processes on allocated local ports.
  - Probes health, swaps instances blue/green, restarts crashed instances with exponential
    backoff (up to 5 restarts in 5 minutes), and stops instances with SIGTERM followed by
    SIGKILL after a timeout.

- **`runner`**:
  - Runs `go build -trimpath -ldflags="-s -w"` with `CGO_ENABLED=0` (default target
    `linux/amd64`) and returns the binary path. It does not bundle artifacts or verify
    their hashes.

- **`secrets`** (library, not used by the server):
  - In-memory secret store with `${secret:NAME}`-style template resolution and rotation
    callbacks.

- **`mtls`** (library, not used by the server):
  - Certificate authority helpers for issuing mutual-TLS server and client certificates.
    No inter-node protocol uses them yet.

- **`billing`** (library, not used by the server):
  - Plan tiers (`free`, `pro`, `team`, `enterprise`) with project, memory, bandwidth, and
    build-minute limits, plus an in-memory usage meter. The control plane enforces the
    project-count limit on its own, using each tenant's `max_projects`.

- **`compliance`** (library, not used by the server):
  - Data-residency check, AES-GCM PII encryption helpers, and data-subject access audit
    records.
