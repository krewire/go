# Krewire Auth — Module Reference

The `github.com/krewire/services/auth` repository is organized as a **pure multi-module Go monorepo** (12 independent Go modules coordinated by `go.work`, with no root `go.mod`). Each module sits at **Layer 4 (IAM)** of the Krewire 6-Layer Pyramid Architecture and enforces strict downward-only dependencies and lateral peer independence from `cloud`, `dash`, and `krew`.

## Module Dependency Hierarchy

```text
Layer 4 (IAM Transport & Daemon):
  server ──► webauth ──► web
               │
               ├──► middleware ──► rbac
               │         │
               │         └──► identity ──► state
               │                ▲
               ├──► audit ──────┘
               │      ▲
               └──► delegation ──► rbac
               └──► sso (standalone federation building blocks)
               └──► version
               └──► conformance (static & cross-compile verification)
```

## Modules

| Module | Import Path | Role |
| :--- | :--- | :--- |
| [audit](audit.md) | `github.com/krewire/services/auth/audit` | Tamper-evident hash-chained audit ledger, provenance tracking, and log redaction |
| [conformance](conformance.md) | `github.com/krewire/services/auth/conformance` | Layering guard and pure-Go / cross-compilation verification suite |
| [delegation](delegation.md) | `github.com/krewire/services/auth/delegation` | Bounded human-to-service-to-agent authority grants and per-call authorization |
| [identity](identity.md) | `github.com/krewire/services/auth/identity` | Users, PBKDF2 passwords, TOTP/backup codes, sessions, PATs, and reset tokens |
| [middleware](middleware.md) | `github.com/krewire/services/auth/middleware` | HTTP authentication (session/PAT), RBAC guards, double-submit CSRF, and trusted proxies |
| [rbac](rbac.md) | `github.com/krewire/services/auth/rbac` | Tenant-isolated `resource:action` permission matching and role inheritance |
| [server](server.md) | `github.com/krewire/services/auth/server` | Standalone `krewire-auth-server` HTTP daemon, readiness checks, and audit CLI |
| [sso](sso.md) | `github.com/krewire/services/auth/sso` | OAuth 2.0 / OIDC client, ID token JWKS verification, and hardened SAML 2.0 SP |
| [state](state.md) | `github.com/krewire/services/auth/state` | Atomic shared short-lived security state (`Memory`, `Redis`, `SQL`) |
| [version](version.md) | `github.com/krewire/services/auth/version` | Semantic version and ecosystem compatibility declarations |
| [web](web.md) | `github.com/krewire/services/auth/web` | Embedded `.kiw` UI layouts, authentication pages, and static assets |
| [webauth](webauth.md) | `github.com/krewire/services/auth/webauth` | Browser sign-in, registration, 2FA, password recovery, and OIDC discovery routes |

## Cross-Module Verification

From the `auth` repository root, verify formatting, static analysis, tests, and pure-Go compilation across all modules:

```bash
gofmt -l .
go vet ./...
go test ./...
CGO_ENABLED=0 go build ./...
```
