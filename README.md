# Krewire Auth (`github.com/krewire/auth`)

Private enterprise authentication, Single Sign-On (SSO), Multi-Factor Authentication (MFA), and Role-Based Access Control (RBAC) platform for the Krewire ecosystem.

## Architecture

`krewire/auth` provides the core identity, federation, and access governance layer:

```text
                                Krewire Auth Platform
                                          │
       ┌───────────────────┬──────────────┴───────┬───────────────────┐
       ▼                   ▼                      ▼                   ▼
[pkg/identity]         [pkg/sso]              [pkg/rbac]          [pkg/audit]
- Password Hashing     - OIDC (Google/GitHub/ - Hierarchical RBAC - Security Ledger
  (PBKDF2-SHA256)        Azure AD/Okta)       - Wildcards (*:*)   - Tamper-Evident
- TOTP 2FA (RFC 6238)  - PKCE Flow (RFC 7636) - Tenant Guard      - Filter & Query
- Session Management   - SAML 2.0 Metadata    - Can(evaluator)
```

## Packages

- **`pkg/identity`**: Cryptographic password hashing (OWASP 600,000 iterations PBKDF2), RFC 6238 Time-Based One-Time Passwords (TOTP), provisioning URIs (`otpauth://`), backup recovery codes, and session storage.
- **`pkg/sso`**: Enterprise Single Sign-On. Generic OIDC/OAuth2 with PKCE, pre-configured identity providers (Google, GitHub, Microsoft Entra ID / Azure AD), and SAML 2.0 SP metadata and assertion decoding.
- **`pkg/rbac`**: Multi-tenant authorization engine. Hierarchical roles (`superadmin`, `org_admin`, `developer`, `viewer`), granular permissions (`resource:action`), wildcards, and strict tenant isolation guards.
- **`pkg/audit`**: Compliance audit event logger for tracking authentication attempts, policy evaluations, and administrative changes.
- **`pkg/middleware`**: Standard HTTP middlewares: `Authenticate`, `RequirePermission`, `RequireRole`, and tenant header scoping.

## Quality & Tests

```bash
cd auth
go test -v ./...
```
