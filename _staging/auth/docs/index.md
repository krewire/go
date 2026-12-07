# Krewire Auth — Developer & Contributor Documentation

Welcome to the **Krewire Auth** repository documentation. This repository (`github.com/krewire/services/auth`) provides shared identity, authentication, session, and role-based access primitives for Krewire products.

## Documentation Index

- [Getting Started](getting-started.md): Local development setup, environment variables, running the standalone server, and database configuration.
- [Architecture & Design](architecture.md): Platform responsibilities, consumer HTTP API, authorization ownership, trust boundaries, deployment modes (hosted, self-hosted, embedded), and security posture.
- [Module Reference](modules/index.md): Overview of the 12-module architecture, dependency hierarchy, and cross-module verification commands.
- [Contributing Guide](../CONTRIBUTING.md): Coding conventions, testing requirements, quality gates, and pull request workflow.

## Module Reference

Detailed documentation for each of the 12 independent Go modules in `github.com/krewire/services/auth` (see [Module Reference Index](modules/index.md)):

- [audit](modules/audit.md): Tamper-evident hash-chained audit ledger, provenance tracking, and log redaction.
- [conformance](modules/conformance.md): Layering guard and pure-Go / cross-compilation verification suite.
- [delegation](modules/delegation.md): Bounded human-to-service-to-agent authority grants and per-call authorization.
- [identity](modules/identity.md): Users, PBKDF2 passwords, TOTP/backup codes, sessions, PATs, and reset tokens.
- [middleware](modules/middleware.md): HTTP authentication (session/PAT), RBAC guards, double-submit CSRF, and trusted proxies.
- [rbac](modules/rbac.md): Tenant-isolated `resource:action` permission matching and role inheritance.
- [server](modules/server.md): Standalone `krewire-auth-server` HTTP daemon, readiness checks, and audit CLI.
- [sso](modules/sso.md): OAuth 2.0 / OIDC client, ID token JWKS verification, and hardened SAML 2.0 SP.
- [state](modules/state.md): Atomic shared short-lived security state (`Memory`, `Redis`, `SQL`).
- [version](modules/version.md): Semantic version and ecosystem compatibility declarations.
- [web](modules/web.md): Embedded `.kiw` UI layouts, authentication pages, and static assets.
- [webauth](modules/webauth.md): Browser sign-in, registration, 2FA, password recovery, and OIDC discovery routes.

## Repository Responsibilities

Summary only; [architecture.md](architecture.md) is authoritative and lists the
implementation status of each item.

- **Identity**: user records with tenant label, roles, and status; PBKDF2-SHA256 password hashing; SQL (PostgreSQL/SQLite) or in-memory stores.
- **Authentication**: password sign-in, TOTP second factor, password reset, opaque server-side sessions, and personal access tokens (library).
- **Authorization primitives**: `resource:action` permissions, roles with inheritance, and a tenant-isolation check. Products own their own policy.
- **Federation building blocks**: OAuth 2.0/OIDC client helpers and SAML SP helpers with Exclusive-C14N XML-DSig verification (library only; not served by the daemon).
- **Web interface**: login, registration, password recovery, and TOTP screens.
- **Audit**: security event model with an in-memory, non-tamper-evident ledger.
