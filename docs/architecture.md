# Krewire Cloud — Architecture & Internal Design

This document details the architectural layers and core subsystems within `github.com/krewire/cloud`.

## Subsystem Architecture

```text
                                  Krewire Cloud
                                        │
         ┌───────────────────┬──────────┴──────────┬───────────────────┐
         ▼                   ▼                     ▼                   ▼
  [pkg/controlplane]   [pkg/gateway]        [pkg/supervisor]     [pkg/secrets]
  - SQLite/Memory      - Host Routing       - Process Spawning   - AES-GCM-256
  - Deployments Store  - TLS Handshake      - Auto-Restart Loop  - Envelope KMS
  - Workload State     - Reverse Proxy      - Health Monitored   - Tenant Scoping
         │                   │                     │                   │
         └───────────────────┴──────────┬──────────┴───────────────────┘
                                        ▼
                                 [pkg/runner]
                                 - Build Pipeline
                                 - Workload Staging
                                 - Dist Verification
```

## Package Overview

- **`pkg/controlplane`**:
  - The single source of truth for workloads, tenants, deployments, and node topologies.
  - Exposes standard Go store interfaces (`controlplane.Store`) implemented by pure-Go `SQLiteStore` and thread-safe `MemoryStore`.

- **`pkg/gateway`**:
  - Ingress router that routes incoming HTTP/HTTPS traffic to live application instances based on domain and subdomain mapping.
  - Handles dynamic TLS certificate loading from `CLOUD_CERT_DIR` or Let's Encrypt certificates.

- **`pkg/supervisor`**:
  - Process supervisor managing workload operating system processes.
  - Enforces restart limits, exponential backoff, graceful SIGTERM $\rightarrow$ SIGKILL termination timeouts, and child process reaper logic.

- **`pkg/runner`**:
  - Builds and stages workloads into release artifacts. Validates artifact hashes before dispatching to the supervisor.

- **`pkg/secrets`**:
  - Zero-knowledge encrypted secret storage using AES-256-GCM. Secrets are injected strictly into process environment memory and never written to disk in plaintext.

- **`pkg/mtls`**:
  - Mutual TLS authentication and encryption securing inter-node communication between regional runner nodes and the central control plane.

- **`pkg/billing`**:
  - In-memory and persistent meter tracking CPU-time, memory allocations, and network bandwidth against tier thresholds (`free`, `pro`, `team`, `enterprise`).
