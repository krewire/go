# Krewire Auth — Developer & Contributor Documentation

Welcome to the **Krewire Auth** repository documentation. This repository (`github.com/krewire/auth`) provides the multi-tenant identity, Single Sign-On (SSO), Multi-Factor Authentication (MFA), and Role-Based Access Control (RBAC) foundation for the Krewire ecosystem.

## Documentation Index

- [Getting Started](getting-started.md): Local development setup, environment variables, running the standalone server, and database configuration.
- [Architecture & Design](architecture.md): Subsystems breakdown (`pkg/identity`, `pkg/rbac`, `pkg/sso`, `pkg/webauth`, `pkg/audit`), request flows, and security model.
- [Contributing Guide](contributing.md): Coding conventions, testing requirements, quality gates, and pull request workflow.

## Repository Responsibilities

- **Identity Management**: User account lifecycle, Argon2id/bcrypt password hashing, multi-tenant workspace isolation.
- **Access Governance**: Hierarchical Role-Based Access Control (RBAC) and permission matrices.
- **Enterprise Federation**: OpenID Connect (OIDC), OAuth 2.0, and SAML 2.0 integrations.
- **Web Interface**: Ready-to-serve login, registration, password recovery, and TOTP MFA verification screens.
- **Audit & Compliance**: Append-only security audit log recording every authentication attempt, privilege escalation, and token issuance.
