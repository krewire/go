# AGENTS.md — Krewire Cloud PaaS Monorepo

Agent guide for AI agents working inside the `cloud` repository
(module = `github.com/krewire/cloud`).

`cloud` is the private enterprise hybrid Platform-as-a-Service (PaaS) and multi-tenant
cloud control plane for the Krewire ecosystem. It provides the unified execution,
orchestration, and hosting engine for all eight Krewire workload kinds (`app`, `cli`,
`site`, `book`, `worker`, `service`, `gateway`, `infra`).

## Monorepo Layout

- `apps/`: First-party cloud applications and managed microservices.
- `cmd/`: Unified server and CLI entry points (`cmd/krewire-cloud-server`).
- `pkg/`: Modular domain subsystems:
  - `pkg/controlplane`: Multi-tenant workspace store, project lifecycle, and deployment state.
  - `pkg/runner`: Hermetic, pure-Go workload compiler producing compact binaries (`CGO_ENABLED=0`).
  - `pkg/supervisor`: Dynamic process pool supervisor with port allocation and zero-downtime rolling deploys.
  - `pkg/gateway`: Host-based edge reverse proxy with dynamic ACME TLS and routing table reload.
  - `pkg/billing`: Resource quota evaluation, bandwidth limits, and Midtrans payment webhooks.
  - `pkg/api`: REST and WebSocket API endpoints consumed by developer tooling and console UI.
- `docs/`: Technical reference, architecture diagrams, and contributor guides.
- `tools/`: Internal devtools and deployment maintenance utilities.
- `bin/`: Local compilation binaries (gitignored).

## Language & Response Formatting

- **Write all stored artifacts in English** — code, docs, commit messages, specs, reports.
- If the human writes in Indonesian or another language, reply in the human's language in chat, but keep all repository files in English.
- **Never use Markdown tables in chat responses**: always format responses using clean bulleted or numbered lists.

## Architecture Rules & Code Discipline

- **The Krewire Pyramid (Tier 4 Platform)**: `cloud` is a Tier 4 platform engine. It depends strictly downward on Tier 2 libraries (`pkg/*`) and Tier 1 kernel (`pkg/model`, `pkg/lifecycle`, `pkg/errs`, `pkg/version`). It must never depend upward on Tier 5 apps.
- **Zero Peer Coupling**: `cloud` is a peer of `panel`, `auth`, `dash`, and `krew`. It must **never** import source code or private packages of peer repositories directly.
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
