# Krewire Cloud — Module Reference

`github.com/krewire/services/cloud` is structured as a pure multi-module Go monorepo with **no root `go.mod`**. Each of its 13 constituent modules lives in its own subdirectory with an independent `go.mod` and is coordinated locally via `cloud/go.work`.

## Architectural Overview

All modules belong to **Layer 4 (Application Engines & PaaS)** of the Krewire 6-Layer Pyramid Architecture:

- **Downward-only dependencies**: Higher-level orchestrators (`server`, `api`) import lower-level domain subsystems (`controlplane`, `runner`, `supervisor`, `gateway`, `billing`, `version`), which in turn may only import Layer 1–2 Krewire libraries (`github.com/krewire/krewire/*`), `github.com/krewire/hub/*` adapters, or `github.com/krewire/services/auth/*` IAM primitives. Leaf subsystems must never import `api` or `server`.
- **Lateral peer independence**: Cloud must never import sibling Layer 4/5 platforms such as `github.com/krewire/dash` (enforced by `conformance/boundary_test.go`).
- **Pure-Go invariant**: Every module compiles with `CGO_ENABLED=0`.

## Modules

### Core Runtime & Orchestration

| Module | Import Path | Role | Wired in `server` |
| :--- | :--- | :--- | :--- |
| [server](server.md) | `github.com/krewire/services/cloud/server` | `krewire-cloud-server` binary entrypoint, config loading, root HTTP mux, startup restore, and graceful drain | Entrypoint |
| [api](api.md) | `github.com/krewire/services/cloud/api` | REST `/api/v1` control-plane endpoints, Git webhooks, SSE log streaming, launch provenance, and web console | Yes |
| [controlplane](controlplane.md) | `github.com/krewire/services/cloud/controlplane` | Tenant, project, deployment, and log persistence (`Store`, `SQLiteStore`, `MemoryStore`, `LogBatcher`, `LogBroadcaster`) | Yes |
| [runner](runner.md) | `github.com/krewire/services/cloud/runner` | Hermetic, CGO-free `go build` runner with source confinement and build environment sanitization | Yes |
| [supervisor](supervisor.md) | `github.com/krewire/services/cloud/supervisor` | Process lifecycle, health probing, blue/green swaps, Linux namespace sandbox, cgroup v2 limits, and egress proxy | Yes |
| [gateway](gateway.md) | `github.com/krewire/services/cloud/gateway` | Host-based reverse proxy (`<slug>.<CLOUD_DOMAIN>`), credential stripping, rate limiting, streaming deadlines, and ACME TLS | Yes |

### Security, Governance & Ecosystem Libraries

| Module | Import Path | Role | Wired in `server` |
| :--- | :--- | :--- | :--- |
| [agentruntime](agentruntime.md) | `github.com/krewire/services/cloud/agentruntime` | Policy-governed execution profiles, workspace confinement, approval gating, and secret-scrubbed audit logging for AI agents | Library (used by `api` / standalone) |
| [billing](billing.md) | `github.com/krewire/services/cloud/billing` | Plan tiers (`free`, `pro`, `team`, `enterprise`), quota limits, and in-memory usage metering | Wired into `api.Config` (project limits enforced by `controlplane`) |
| [compliance](compliance.md) | `github.com/krewire/services/cloud/compliance` | Indonesian UU PDP data residency enforcement, AES-256-GCM PII encryption, and data-subject access auditing | Library (available for `api`) |
| [mtls](mtls.md) | `github.com/krewire/services/cloud/mtls` | In-process ECDSA P-256 root CA and TLS 1.3 mutual-TLS server/client config helpers | Library (no inter-node protocol yet) |
| [secrets](secrets.md) | `github.com/krewire/services/cloud/secrets` | Secret store interface, `${env:NAME}` / `${secret:NAME}` template resolution, and scheduled rotation | Library (available for `api`) |
| [version](version.md) | `github.com/krewire/services/cloud/version` | Canonical Cloud semantic version (`0.2.0`) and minimum ecosystem version declarations | Yes |
| [conformance](conformance.md) | `github.com/krewire/services/cloud/conformance` | Automated architectural boundary, downward-only layering, `CGO_ENABLED=0`, and cross-compilation test suite | Test suite |

## Cross-Module Verification

Run the quality gates across all 13 modules from `/home/krewire/workspace/krewire/cloud`:

```bash
gofmt -l .
go vet ./...
go test -v ./conformance/...
CGO_ENABLED=0 go build ./server/...
```
