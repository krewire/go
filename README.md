# Krewire Auth (`github.com/krewire/auth`)

Private enterprise authentication, Single Sign-On (SSO), Multi-Factor Authentication (MFA), and Role-Based Access Control (RBAC) platform for the Krewire ecosystem.

## Architecture

`krewire/auth` provides the core identity, federation, access governance, and end-user authentication web interfaces:

```text
                                Krewire Auth Platform
                                          │
       ┌──────────────────┬───────────────┼───────────────┬──────────────────┐
       ▼                  ▼               ▼               ▼                  ▼
[pkg/identity]        [pkg/sso]       [pkg/rbac]     [pkg/webauth]      [pkg/audit]
- Password Hashing    - OIDC          - Hierarchical - Login/Register   - Security Ledger
  (PBKDF2-SHA256)     - PKCE Flow       RBAC         - Password Reset   - Tamper-Evident
- TOTP 2FA (RFC 6238) - SAML 2.0      - Tenant Guard - 2FA Challenge
- Session Management                                 - Setup & Logout
```

## Packages

- **`pkg/identity`**: Cryptographic password hashing (OWASP 600,000 iterations PBKDF2), RFC 6238 Time-Based One-Time Passwords (TOTP), provisioning URIs (`otpauth://`), backup recovery codes, user store, and time-limited SHA-256 password reset tokens.
- **`pkg/webauth`**: Full-featured HTTP authentication handlers and responsive, accessible UI views (`/login`, `/register`, `/forgot-password`, `/reset-password`, `/2fa/challenge`, `/2fa/setup`, `/logout`).
- **`pkg/sso`**: Enterprise Single Sign-On. Generic OIDC/OAuth2 with PKCE, pre-configured identity providers (Google, GitHub, Microsoft Entra ID / Azure AD), and SAML 2.0 SP metadata and assertion decoding.
- **`pkg/rbac`**: Multi-tenant authorization engine. Hierarchical roles (`superadmin`, `org_admin`, `developer`, `viewer`), granular permissions (`resource:action`), wildcards, and strict tenant isolation guards.
- **`pkg/audit`**: Compliance audit event logger for tracking authentication attempts, policy evaluations, and administrative changes.
- **`pkg/middleware`**: Standard HTTP middlewares: `Authenticate`, `RequirePermission`, `RequireRole`, and tenant header scoping.
- **`cmd/krewire-auth-server`**: Standalone HTTP daemon serving authentication web views (`/login`, `/register`, `/2fa`), session management, and health checks.

## Getting Started

### Run the Auth Server Daemon

```bash
cd auth
go run ./cmd/krewire-auth-server
```

Environment variables:
- `PORT`: HTTP port (default: `8088`)
- `AUTH_BRAND`: Branding title (default: `Krewire ID`)
- `DEFAULT_TENANT`: Default tenant ID (default: `default`)
- `AUTH_DATABASE_DRIVER`: SQL driver for persistent stores (`sqlite`, `sqlite3`, `pgx`) (default: `sqlite`)
- `AUTH_DATABASE_DSN`: Data source name; empty uses volatile in-memory stores
- `AUTH_TLS_CERT` / `AUTH_TLS_KEY`: Serve HTTPS directly (pair must be set together)
- `AUTH_TRUST_PROXY`: Trust a fronting reverse proxy for `X-Forwarded-Proto`, `X-Real-IP`, and `X-Forwarded-For`
- `AUTH_PUBLIC_URL`: External origin published as the OIDC discovery issuer (default: derived from request host)
- `AUTH_DEBUG`: verbose structured logging

The server answers `/.well-known/openid-configuration`, `GET /api/userinfo`
(authenticated session claims), and `GET /healthz`.

## Quality & Tests

```bash
cd auth
go test -v ./...
```
