# `security`

Import: `pkg.krewire.com/go/security`

Module overview for the `security` Core module (a `go.work` member). Import its packages individually; the module root itself has no Go package.

Package and module counts are generated in the [module inventory](./inventory.md).

## Packages

| Package | Summary | Reference |
|---|---|---|
| `pkg.krewire.com/go/security/auth` | Package auth provides Krewire authentication primitives: Basic and JWT middleware, identity propagation through context, and structured HTTP errors. | [auth](./auth.md) |
| `pkg.krewire.com/go/security/auth/audit` | — | — |
| `pkg.krewire.com/go/security/auth/authz` | Package authz is Krewire's resource-scoped authorization contract: it decides whether a verified principal may perform an action on a specific resource inside a tenant scope. | [authz](./authz.md) |
| `pkg.krewire.com/go/security/auth/delegation` | Package delegation represents the non-human principals of the unified developer toolchain — toolchain services and AI agents — and the bounded authority a human delegates to them. | — |
| `pkg.krewire.com/go/security/auth/identity` | — | — |
| `pkg.krewire.com/go/security/auth/middleware` | — | — |
| `pkg.krewire.com/go/security/auth/rbac` | — | — |
| `pkg.krewire.com/go/security/auth/sso` | — | — |
| `pkg.krewire.com/go/security/auth/state` | Package state holds short-lived security state that every replica of an auth deployment must share: attempt counters for rate limiting, one-time claims (SAML assertion replay), and single-use values (pending 2FA challenges, password reset tokens). | — |
| `pkg.krewire.com/go/security/auth/state/statetest` | Package statetest provides the state.Store backends used by the shared behaviour tests: memory, SQLite, Redis and PostgreSQL. | — |
| `pkg.krewire.com/go/security/auth/web` | — | — |
| `pkg.krewire.com/go/security/auth/webauth` | — | — |
| `pkg.krewire.com/go/security/crypto` | Package crypt provides pure-Go stdlib symmetric AEAD encryption (AES-256-GCM) with key rotation and HMAC-SHA256 payload signing. | — |
| `pkg.krewire.com/go/security/http` | Package sec provides Krewire Security — browser hardening, CSRF, and policy. | [sec](./sec.md) |
| `pkg.krewire.com/go/security/validation` | Package validation validates structs using rules declared in `validate` struct tags. | [validation](./validation.md) |
| `pkg.krewire.com/go/security/validation/rules` | — | — |
