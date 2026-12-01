# AGENTS.md — Krewire Cloud PaaS Monorepo

Agent guide for AI agents working inside the `cloud` repository.

`cloud` is the private Platform-as-a-Service (PaaS) engine and multi-tenant control plane for the Krewire ecosystem: a horizontal platform capability that builds, runs, and routes Go workloads.

## Monorepo Layout (Pure Multi-Module Monorepo)

Coordinated via `go.work` across 13 independent Go modules:
- `agentruntime`: Autonomous agent process execution engine.
- `api`: REST API, Git push webhook, SSE log streaming.
- `billing`: Usage metering and plan quotas.
- `compliance`: Automated security compliance audits.
- `conformance`: Conformance testing and boundary guards.
- `controlplane`: Multi-tenant workspace store and project state.
- `gateway`: Host-based edge reverse proxy and TLS routing.
- `mtls`: Mutual TLS identity and certificates.
- `runner`: Hermetic, pure-Go workload compiler (`CGO_ENABLED=0`).
- `secrets`: Encrypted secrets storage.
- `server`: Production cloud server daemon entrypoint (`main.go`).
- `supervisor`: Dynamic process pool supervisor with port allocation and rolling deploys.
- `version`: Version metadata.

## Invariants

- **Pure Multi-Module Monorepo**: No `go.mod` at repository root; coordinated via `go.work`.
- **Pure Go & CGO-Free**: All code must compile cleanly with `CGO_ENABLED=0`.
- **Zero Lateral Peer Coupling**: Never import `github.com/krewire/dash` directly.
- **Language Standards**: All code, docstrings, and commit messages strictly in English. If the human writes in Indonesian or another language, reply in their language in chat while keeping stored artifacts in English.

## Quality Gates

```bash
gofmt -l .
go vet ./...
go test ./...
CGO_ENABLED=0 go build ./...
```
