# Krewire Auth (`github.com/krewire/auth`)

Shared identity and access primitives for Krewire products: user identity,
password and TOTP authentication, sessions, personal access tokens, a
tenant-aware role/permission evaluator, audit events, and a small sign-in
daemon.

Status: pre-1.0 (`v0.1.0`). Read [docs/architecture.md](docs/architecture.md)
before integrating. It defines responsibilities, the exact HTTP API,
trust boundaries, deployment modes (hosted Auth is optional), and known
security gaps.

## Architecture

```text
                                  Krewire Auth
                                       │
     ┌───────────────┬───────────────┬─┴─────────────┬───────────────┬──────────────┐
     ▼               ▼               ▼               ▼               ▼              ▼
[pkg/identity]   [pkg/webauth]   [pkg/rbac]      [pkg/middleware] [pkg/sso]      [pkg/audit]
- Users, PBKDF2  - Sign-in pages - Roles and     - Session/PAT    - OAuth2/OIDC  - Event model
- TOTP, reset      + /api/userinfo permissions     auth, RBAC       client (lib)  - In-memory
- Sessions, PATs - 2FA flows     - Tenant guard    guards, CSRF   - SAML SP        ledger
                                                                     helpers (lib)
```

Products use Auth either as a **Go library** (in-process, no Auth service
needed) or through the **`krewire-auth-server` daemon** via
`github.com/krewire/krewire/pkg/auth.Client`.

## Packages

- **`pkg/identity`**: User, session, password-reset, and personal access
  token (PAT) models and stores. Memory and SQL (PostgreSQL/SQLite) stores
  for users and sessions; Redis for sessions; memory-only for reset tokens
  and PATs. Passwords use PBKDF2-HMAC-SHA256 (600,000 iterations). Also
  provides RFC 6238 TOTP and `otpauth://` URIs.
- **`pkg/webauth`**: HTTP handlers and HTML views for `/login`,
  `/register`, `/forgot-password`, `/reset-password`, `/2fa/challenge`,
  `/2fa/setup`, `/logout`, plus `GET /api/userinfo` and a discovery
  document.
- **`pkg/rbac`**: `resource:action` permissions with wildcards, roles with
  inheritance, and the `Evaluator.Can` tenant-isolation check. The built-in
  roles are defaults; products own their authorization policy (see
  architecture §5).
- **`pkg/middleware`**: `Authenticate`, `AuthenticateBearer` (sessions and
  `kwp_` PATs), `RequirePermission`, `RequireRole`, double-submit `CSRF`,
  and trusted-proxy helpers.
- **`pkg/sso`** (library only, not served by the daemon): OAuth 2.0
  authorization-code client with PKCE helpers and Google/GitHub/Entra ID
  presets. ID tokens are not validated. SAML 2.0 SP metadata and assertion
  parsing are not production-grade (architecture §8).
- **`pkg/audit`**: Audit event model, `Ledger` interface, and an in-memory
  ledger. It is not tamper-evident.
- **`cmd/krewire-auth-server`**: Standalone daemon serving the `webauth`
  routes and `/healthz`.

Not provided: an OAuth 2.0/OIDC provider (no token endpoint, ID tokens, JWTs,
or JWKS), SAML IdP or SP endpoints, an admin/user-management API, or e-mail
delivery.

## Getting Started

### Run the Auth Server Daemon

```bash
cd auth
go run ./cmd/krewire-auth-server
```

Environment variables (full list in
[docs/getting-started.md](docs/getting-started.md)):
- `PORT`: HTTP port (default: `8088`)
- `AUTH_BRAND`: Branding title (default: `Krewire ID`)
- `DEFAULT_TENANT`: Tenant assigned to self-registered users (default: `default`)
- `AUTH_DATABASE_DRIVER`: `sqlite` (default), `sqlite3`, `pgx`, `postgres`, or `postgresql`
- `AUTH_DATABASE_DSN`: Data source name; empty keeps users and sessions in memory
- `AUTH_TLS_CERT` / `AUTH_TLS_KEY`: Serve HTTPS directly (must be set together)
- `AUTH_TRUST_PROXY`: Trust `X-Forwarded-Proto`, `X-Real-IP`, and `X-Forwarded-For` from a fronting proxy
- `AUTH_PUBLIC_URL`: External origin used as the discovery `issuer` and in reset links (default: derived from the request host)
- `AUTH_COOKIE_DOMAIN`: Session cookie domain (default: host-only, or `.krewire.com` when `AUTH_PUBLIC_URL` contains `krewire.com`)
- `AUTH_DEBUG`: Debug logging (also logs undelivered e-mail bodies, which contain reset tokens)
- `KREWARE_ENV`: `local` (default), `testing`, or `production` (JSON logs)

The daemon also answers `GET /api/userinfo` (claims for a valid session
cookie or bearer session token), `GET /.well-known/openid-configuration`, and
`GET /healthz`. Reset tokens, pending 2FA challenges, and the audit ledger are
in memory, so run a single replica.

## Quality & Tests

```bash
cd auth
go test -v ./...
```
