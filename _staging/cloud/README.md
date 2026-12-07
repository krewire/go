# Krewire Cloud (`github.com/krewire/services/cloud`)

Private, Platform-as-a-Service (PaaS) engine and multi-tenant control plane for the [Krewire](https://krewire.com) digital SDLC ecosystem. It compiles Go workloads hermetically, executes them as supervised processes, and routes `<project>.<CLOUD_DOMAIN>` traffic to them.

The repository operates as a **Pure Multi-Module Monorepo** comprising **13 independent Go modules** linked via `go.work`, with zero `go.mod` at the repository root.

## Architecture & Modules

```text
cloud/
├── go.work       # Go workspace linking internal modules and ecosystem checkouts
├── agentruntime/ # Autonomous agent process runtime and isolation sandboxes
├── api/          # REST API (/api/v1), Git push webhook, SSE log streaming, and console routes
├── billing/      # Usage metering, tenant plan limits, and quotas
├── compliance/   # Automated tenant compliance verification and security audits
├── conformance/  # Conformance test suites, layering guards, and isolation benchmarks
├── controlplane/ # Multi-tenant workspace store, project lifecycle, and deployment state
├── gateway/      # Host-based edge reverse proxy with rate limiting and TLS routing
├── mtls/         # Mutual TLS identity verification and inter-service certificates
├── runner/       # Hermetic, pure-Go workload compiler producing compact binaries (CGO_ENABLED=0)
├── secrets/      # Encrypted secrets store with envelope encryption
├── server/       # Unified production server daemon entrypoint (main.go) and CLI
├── supervisor/   # Dynamic process pool supervisor with port allocation and rolling deploys
└── version/      # Version metadata and build provenance
```

## Architecture & Invariants

- **Layer 4 PaaS Engine**: Operates with zero lateral peer coupling (never imports `github.com/krewire/dash`).
- **Pure Go & CGO-Free**: All workloads and control plane modules compile with `CGO_ENABLED=0`.

## Prerequisites

- [Go](https://go.dev/) 1.27.3 or higher

## Quality Gates

Before submitting changes:
```bash
gofmt -l .
for mod in $(awk '/^\t\.\//{print $1"/..."}' go.work); do
  go vet "$mod"
  go test "$mod"
  CGO_ENABLED=0 go build "$mod"
done
```

## License

Private enterprise property of Krewire ID.
