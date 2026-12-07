# Krewire Auth (`github.com/krewire/services/auth`)

Shared identity, authentication, and access primitives for the [Krewire](https://krewire.com) digital SDLC ecosystem: user identity, password and TOTP authentication, sessions, personal access tokens, a tenant-aware role/permission evaluator, durable audit events, and a lightweight sign-in daemon.

The repository operates as a **Pure Multi-Module Monorepo** comprising **12 independent Go modules** linked via `go.work`, with zero `go.mod` at the repository root.

## Architecture & Modules

```text
auth/
├── go.work       # Go workspace linking internal modules and ecosystem checkouts
├── audit/        # Audit event models, tamper-evident recording, and streaming interfaces
├── conformance/  # Conformance test suites, layering guards, and cross-platform verification
├── delegation/   # Delegation tokens, scoped impersonation, and machine-to-machine exchange
├── identity/     # Users, PBKDF2 password hashing, TOTP (RFC 6238), sessions, and PAT stores
├── middleware/   # Session/PAT authentication, RBAC guards, CSRF, and trusted-proxy middleware
├── rbac/         # Role, permission, and hierarchical tenant-aware access evaluation
├── server/       # Production identity daemon entrypoint, HTTP handlers, and CLI user management
├── sso/          # OpenID Connect Discovery, OAuth2/OIDC client, and SAML 2.0 SP primitives
├── state/        # Security-critical session state persistence and invalidation ledgers
├── version/      # Semantic versioning and build watermark signature
├── web/          # Web-based authentication UI, login, registration, and 2FA prompt
└── webauth/      # WebAuthn / FIDO2 authentication primitives
```

> **Database Driver Invariant**: All third-party database drivers (`modernc.org/sqlite`, `github.com/jackc/pgx/v5`, `github.com/go-sql-driver/mysql`) are decoupled via [`krewire/hub`](https://github.com/krewire/hub). `auth` uses Go standard library `database/sql` driver registrations.
> **Layering Invariant**: Layer 4 enterprise IAM platform with zero lateral peer coupling (`cloud`, `dash` are never imported).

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
