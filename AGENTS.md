# AGENTS.md — Krewire Auth Monorepo

Agent guide for AI agents working inside the `auth` repository
(module = `github.com/krewire/auth`).

`auth` provides shared identity and access primitives for Krewire products:
users, password + TOTP authentication, sessions, personal access tokens, RBAC
primitives, audit events, and the `krewire-auth-server` sign-in daemon.
`docs/architecture.md` is the authoritative description of responsibilities,
the HTTP API, trust boundaries, and implementation status. Keep it accurate
when behaviour changes, and do not document capabilities the code lacks.

## Monorepo Layout

- `apps/`: First-party auth applications and managed identity extensions.
- `cmd/`: Production daemon entry point (`cmd/krewire-auth-server`).
- `pkg/`: Modular domain subsystems:
  - `pkg/identity`: Users, passwords (PBKDF2), TOTP, sessions, reset tokens, personal access tokens.
  - `pkg/rbac`: Permission/role primitives and tenant-aware evaluation (product policy belongs to products).
  - `pkg/sso`: OAuth2/OIDC client and SAML SP helpers (library only; not served by the daemon).
  - `pkg/webauth`: Web-based authentication UI, login, registration, 2FA prompt.
  - `pkg/middleware`: Session/PAT authentication, RBAC guards, CSRF, trusted-proxy helpers (no JWT).
  - `pkg/audit`: Audit event model and in-memory ledger (not tamper-evident).
- `docs/`: Technical specifications, architecture docs, and developer guides.
- `tools/`: Internal devtools and database migration scripts.
- `bin/`: Local compilation binaries (gitignored).

## Language & Response Formatting

- **Write all stored artifacts in English** — code, docs, commit messages, specs, reports.
- If the human writes in Indonesian or another language, reply in the human's language in chat, but keep all repository files in English.
- **Never use Markdown tables in chat responses**: always format responses using clean bulleted or numbered lists.

## Architecture Rules & Code Discipline

- **The Krewire Pyramid (Layer 4 Platform)**: `auth` is the Layer 4 identity platform. It depends strictly downward on Layer 2 libraries and Layer 1 kernel primitives.
- **Zero Peer Coupling**: `auth` is an independent peer to `cloud`, `forge`, `dash`, and `krew`. It must **never** import source code or private packages of peer repositories directly.
- **Integration surfaces**: Products integrate either by importing `pkg/*` in-process or through the daemon's HTTP API (`/login` redirects plus `GET /api/userinfo` session introspection via `krewire/pkg/auth.Client`). Auth issues no JWTs, publishes no JWKS, and serves no SAML or OAuth2 token endpoints; see `docs/architecture.md` §4.
- **Hosted Auth is optional**: Never make a product depend on `auth.krewire.com`; every consumer must be able to point at a self-hosted daemon or embed the packages.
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
