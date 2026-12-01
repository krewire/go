# AGENTS.md — Krewire Auth Monorepo

Agent guide for AI agents working inside the `auth` repository.

`auth` provides shared identity and access primitives for Krewire products:
users, password + TOTP authentication, sessions, personal access tokens, RBAC
primitives, audit events, and the `server` daemon.

## Monorepo Layout (Pure Multi-Module Monorepo)

Coordinated via `go.work` across 12 independent Go modules:
- `audit`: Audit event model and tamper-evident event logging.
- `conformance`: Multi-platform cross-compilation and layering verification.
- `delegation`: Scoped token delegation and service account grants.
- `identity`: Users, passwords (PBKDF2), TOTP, sessions, reset tokens, personal access tokens.
- `middleware`: Session/PAT authentication, RBAC guards, CSRF, trusted-proxy helpers.
- `rbac`: Permission/role primitives and tenant-aware evaluation.
- `server`: Production identity daemon entrypoint (`main.go`), database pooling, and server lifecycle.
- `sso`: OAuth2/OIDC client and SAML 2.0 SP helpers.
- `state`: Durable session state persistence.
- `version`: Version metadata.
- `web`: Web-based authentication UI, login, registration, 2FA prompt.
- `webauth`: WebAuthn / FIDO2 primitives.

## Invariants

- **Pure Go & CGO-Free**: All modules must compile with `CGO_ENABLED=0`.
- **Database Isolation**: Third-party database drivers are consumed via `krewire/hub/*`.
- **Downward Dependencies & Zero Peer Coupling**: Follow 6-layer pyramid architecture rules (Layer 4); never import `github.com/krewire/cloud` or `github.com/krewire/dash`.
- **Language Standards**: All code, docstrings, commit messages, and documentation strictly in English. If the human writes in Indonesian or another language, reply in their language in chat while keeping stored artifacts in English.

## Quality Gates

Before concluding any work:
```bash
gofmt -l .
go vet ./...
go test ./...
CGO_ENABLED=0 go build ./...
```
