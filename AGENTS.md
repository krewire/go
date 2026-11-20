# AGENTS.md — Krewire Cloud PaaS Monorepo

Agent guide for AI agents working inside the `cloud` repository
(module = `github.com/krewire/cloud`).

`cloud` is the private, single-node Platform-as-a-Service (PaaS) engine and multi-tenant
control plane for the Krewire ecosystem: a horizontal platform capability that builds,
runs, and routes Go workloads. Read `docs/platform-capability.md` before changing
responsibilities, consumer interfaces, or Auth integration. Keep it accurate, and do not
document planned features as implemented.

## Monorepo Layout

- `apps/`: First-party cloud applications and managed microservices.
- `cmd/`: Unified server and CLI entry points (`cmd/krewire-cloud-server`).
- `pkg/`: Modular domain subsystems:
  - `pkg/controlplane`: Multi-tenant workspace store, project lifecycle, and deployment state.
  - `pkg/runner`: Hermetic, pure-Go workload compiler producing compact binaries (`CGO_ENABLED=0`).
  - `pkg/supervisor`: Dynamic process pool supervisor with port allocation and zero-downtime rolling deploys.
  - `pkg/gateway`: Host-based edge reverse proxy with rate limiting. Its ACME TLS manager is not attached to the listener yet.
  - `pkg/billing`: Plan limits and an in-memory usage meter. The server does not use it yet, and there is no payment integration.
  - `pkg/api`: REST API (`/api/v1`), Git push webhook, SSE log streaming, and console/login routes.
- `docs/`: Technical reference, architecture diagrams, and contributor guides.
- `tools/`: Internal devtools and deployment maintenance utilities.
- `bin/`: Local compilation binaries (gitignored).

## Language & Response Formatting

- **Write all stored artifacts in English** — code, docs, commit messages, specs, reports.
- If the human writes in Indonesian or another language, reply in the human's language in chat, but keep all repository files in English.
- **Never use Markdown tables in chat responses**: always format responses using clean bulleted or numbered lists.

## Architecture Rules & Code Discipline

- **The Krewire Pyramid (Layer 4 Platform)**: `cloud` is a Layer 4 platform engine. It depends strictly downward on Layer 2 libraries (`pkg/*`) and Layer 1 kernel (`pkg/model`, `pkg/lifecycle`, `pkg/errs`, `pkg/version`). It must never depend upward on Layer 5 apps.
- **No Product Coupling**: `cloud` must **never** depend on `forge` or `dash`, directly or transitively. `boundary_test.go` enforces this. The one existing peer dependency is `auth`: Cloud compiles in Auth's `identity`, `middleware`, `rbac`, `audit`, `sso`, and `webauth` packages, and the release manifest declares this edge. Do not add new peer imports.
- **Bridge & Gateway Mediation**: Any communication with peers (e.g. user authentication with `auth`, or workspace sync with `dash`) must be mediated via standard network bridges: API Gateway (`pkg/gateway`), OIDC/OAuth2 Bearer tokens, or pub/sub message brokers.
- **Strict Separation of Concerns**: Subsystems communicate via well-defined Go interfaces.
- **Single Source of Truth (SSOT)**: Never duplicate configuration schemas, constants, or version definitions.
- **Hermetic & Pure Go**: All runtime compilation must operate with `CGO_ENABLED=0`.
- **Zero-Downtime Operations**: Upgrades and configuration updates must drain active connections gracefully.

## Task & Progress Tracking (GitHub Issues SSOT)

Progress tracking is automated and deterministic:
1. **GitHub Issues as Single Source of Truth:**
   - Active tasks, features, and fixes are tracked under `krewire/cloud`.
   - Every issue body contains a structured checklist with `- [ ]` and `- [x]` checkboxes.
2. **Automated Agent Workflow:**
   - **Discovering tasks:** `gh issue list -R krewire/cloud --state open`
   - **Verifying completion:** `go test ./...`
   - **Updating status:** Check off checklist items in the issue body. Commits must reference the issue (`feat(scope): desc (ref #<IssueNumber>)`).

## Quality Gates

Before finishing any task, run:
```bash
gofmt -l .        # must print nothing
go vet ./...
go test ./...
go build -o bin/krewire-cloud-server ./cmd/krewire-cloud-server
```

## Commit Discipline

- **Commit and push automatically.** Once quality gates pass, stage, commit, and push changes without waiting to be asked.
- **Conventional Commits**: `feat|fix|docs|test|refactor|perf|security|chore(scope): desc`.
- Atomic commits (≤~300 LOC).
- Run `git` inside `cloud/`; never rewrite published history.
