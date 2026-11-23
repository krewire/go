# Krewire Auth — Developer & Contributor Documentation

Welcome to the **Krewire Auth** repository documentation. This repository (`github.com/krewire/auth`) provides shared identity, authentication, session, and role-based access primitives for Krewire products.

## Documentation Index

- [Getting Started](getting-started.md): Local development setup, environment variables, running the standalone server, and database configuration.
- [Architecture & Design](architecture.md): Platform responsibilities, consumer HTTP API, authorization ownership, trust boundaries, deployment modes (hosted, self-hosted, embedded), and security posture.
- [Contributing Guide](../CONTRIBUTING.md): Coding conventions, testing requirements, quality gates, and pull request workflow.

## Repository Responsibilities

Summary only; [architecture.md](architecture.md) is authoritative and lists the
implementation status of each item.

- **Identity**: user records with tenant label, roles, and status; PBKDF2-SHA256 password hashing; SQL (PostgreSQL/SQLite) or in-memory stores.
- **Authentication**: password sign-in, TOTP second factor, password reset, opaque server-side sessions, and personal access tokens (library).
- **Authorization primitives**: `resource:action` permissions, roles with inheritance, and a tenant-isolation check. Products own their own policy.
- **Federation building blocks**: OAuth 2.0/OIDC client helpers and SAML SP helpers with Exclusive-C14N XML-DSig verification (library only; not served by the daemon).
- **Web interface**: login, registration, password recovery, and TOTP screens.
- **Audit**: security event model with an in-memory, non-tamper-evident ledger.
