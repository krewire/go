# AGENTS.md — Krewire Auth Monorepo

Agent guide for AI agents working inside the `auth` repository
(module = `github.com/krewire/auth`).

`auth` is the private enterprise monorepo providing multi-tenant identity, Single
Sign-On (OIDC/SAML2), MFA (TOTP), session management, and RBAC authorization platform.

## Monorepo Layout

- `apps/`: First-party auth applications and managed identity extensions.
- `cmd/`: Production daemon entry point (`cmd/krewire-auth-server`).
- `pkg/`: Modular domain subsystems:
  - `pkg/identity`: Users, passwords, sessions, access tokens, API credentials.
  - `pkg/rbac`: Role-based access control, policy evaluation, permissions.
  - `pkg/sso`: Single Sign-On connectors (OIDC, SAML 2.0).
  - `pkg/webauth`: Web-based authentication UI, login, registration, 2FA prompt.
  - `pkg/middleware`: HTTP guards, JWT validation, token extraction.
  - `pkg/audit`: Tamper-evident audit trail and compliance logging.
- `docs/`: Technical specifications, architecture docs, and developer guides.
- `tools/`: Internal devtools and database migration scripts.
- `bin/`: Local compilation binaries (gitignored).

## Language & Response Formatting

- **Write all stored artifacts in English** — code, docs, commit messages, specs, reports.
- If the human writes in Indonesian or another language, reply in the human's language in chat, but keep all repository files in English.
- **Never use Markdown tables in chat responses**: always format responses using clean bulleted or numbered lists.

## Architecture Rules & Code Discipline

- **The Krewire Pyramid (Tier 4 Platform)**: `auth` is the centralized Tier 4 identity and token federation platform. It depends strictly downward on Tier 2 libraries and Tier 1 kernel.
- **Zero Peer Coupling**: `auth` is an independent peer to `cloud`, `panel`, `dash`, and `krew`. It must **never** import source code or private packages of peer repositories directly.
- **Bridge & Gateway Mediation**: Client platforms integrate with `auth` exclusively via standardized protocols (OpenID Connect Discovery, SAML2, OAuth2 Bearer Tokens, and public JWKS keysets) over the HTTP Gateway.
- **Strict Separation of Concerns**: Core identity rules must not depend on higher-level transport middlewares.
- **Single Source of Truth (SSOT)**: Do not duplicate permission definitions or token schemas.
- **Security-First**: Constant-time password comparison, secure token generation, and audit logging.

## Task & Progress Tracking (GitHub Issues SSOT)

Progress tracking is automated and deterministic:
1. **GitHub Issues as Single Source of Truth:**
   - Active tasks, features, and fixes are tracked under `krewire/auth`.
   - Every issue body contains a structured checklist with `- [ ]` and `- [x]` checkboxes.
2. **Automated Agent Workflow:**
   - **Discovering tasks:** `gh issue list -R krewire/auth --state open`
   - **Verifying completion:** `go test ./...`
   - **Updating status:** Check off checklist items in the issue body. Commits must reference the issue (`feat(scope): desc (ref #<IssueNumber>)`).

## Quality Gates

Before finishing any task, run:
```bash
gofmt -l .        # must print nothing
go vet ./...
go test ./...
go build -o bin/krewire-auth-server ./cmd/krewire-auth-server
```

## Commit Discipline

- **Commit and push automatically.** Once quality gates pass, stage, commit, and push changes without waiting to be asked.
- **Conventional Commits**: `feat|fix|docs|test|refactor|perf|security|chore(scope): desc`.
- Atomic commits (≤~300 LOC).
- Run `git` inside `auth/`; never rewrite published history.
