# Krewire Auth (`github.com/krewire/auth`)

Shared identity and access primitives for Krewire products: user identity,
password and TOTP authentication, sessions, personal access tokens, a
tenant-aware role/permission evaluator, audit events, and a small sign-in
daemon.

Status: pre-1.0 (`v0.1.0`). Read [docs/architecture.md](docs/architecture.md)
before integrating. It defines responsibilities, the exact HTTP API,
trust boundaries, deployment modes (hosted Auth is optional), and known
security gaps.

## Architecture & Layout

Krewire Auth strictly separates public domain contracts, private service composition, platform persistence, and presentation:

```text
auth/
├── cmd/
│   └── krewire-auth-server/     # Production identity server daemon (thin entrypoint)
├── internal/                    # Private service implementation (non-exported)
│   ├── app/                     # Configuration, server lifecycle, logging, and user CLI
│   └── platform/                # Database connection pooling and driver abstraction
├── pkg/                         # Reusable public contracts and domain models
│   ├── identity/                # User, Tenant, Session, PAT domain models & stores
│   ├── rbac/                    # Hierarchical RBAC and policy evaluation
│   ├── middleware/              # HTTP authentication & authorization middleware
│   ├── audit/                   # Tamper-evident hash-chained audit ledger
│   ├── sso/                     # SSO federation (OIDC / SAML 2.0)
│   └── webauth/                 # Session cookie & authentication HTTP handlers
├── web/                         # Embedded presentation layer (.kiw templates and UI assets)
├── apps/                        # Deployable applications
│   └── landing/                 # Standalone promotional site workload for Krewire Auth
└── docs/                        # Architectural specifications and integration guides
```

Products use Auth either as a **Go library** (in-process, no Auth service
needed) or through the **`krewire-auth-server` daemon** via
`github.com/krewire/krewire/pkg/auth.Client`.

## Packages

- **`pkg/identity`**: User, session, password-reset, and personal access
  token (PAT) models and stores. Memory and SQL (PostgreSQL/SQLite) stores
  for users and sessions; Redis for sessions; reset tokens in memory or in
  a shared `pkg/state` store; memory-only PATs. Persistent session stores
  keep only SHA-256 digests of session identifiers. Passwords use
  PBKDF2-HMAC-SHA256 (600,000 iterations). Also
  provides RFC 6238 TOTP, `otpauth://` URIs, hashed recovery codes, and
  optional AES-GCM encryption of TOTP secrets in the SQL store.
- **`pkg/webauth`**: HTTP handlers and HTML views for `/login`,
  `/register`, `/forgot-password`, `/reset-password`, `/2fa/challenge`,
  `/2fa/setup`, `/logout`, `/account`, plus `GET /api/userinfo` and a
  discovery document. Form posts are CSRF-protected (token plus
  Origin/Referer check), sign-out is POST-only, and the forms are rate
  limited per IP and per account.
- **`pkg/rbac`**: `resource:action` permissions with wildcards, roles with
  inheritance, and the `Evaluator.Can` tenant-isolation check. The built-in
  roles are defaults; products own their authorization policy (see
  architecture §5).
- **`pkg/middleware`**: `Authenticate`, `AuthenticateBearer` (sessions and
  `kwp_` PATs), `RequirePermission`, `RequireRole`, double-submit `CSRF`,
  and trusted-proxy helpers.
- **`pkg/sso`** (library only, not served by the daemon): OAuth 2.0
  authorization-code client with PKCE helpers and Google/GitHub/Entra ID
  presets, and `VerifyIDToken` for OIDC ID tokens (JWKS signature, `iss`,
  `aud`, `exp`, `nonce`). SAML 2.0 SP metadata and assertion parsing verify
  XML-DSig with Exclusive C14N (signed Response and/or Assertion, tested
  against xmlsec1-signed and published SimpleSAMLphp responses) and check
  issuer, destination, audience, validity, `InResponseTo` and replay
  (`ReplayStore` shares replay protection across replicas; caveats in
  architecture §8).
- **`pkg/state`**: Shared short-lived state (attempt counters, one-time
  claims, single-use values) with memory, Redis and SQL implementations,
  used for rate limits, 2FA challenges, reset tokens and SAML replay.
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
- `AUTH_COOKIE_DOMAIN`: Session cookie domain (default: host-only; a parent domain shares the session with every host under it)
- `AUTH_COOKIE_CLEAR_DOMAINS`: Old cookie domains to expire on sign-in/sign-out when narrowing the cookie scope
- `AUTH_ALLOW_SIGNUP` / `AUTH_SIGNUP_ROLES`: Self-registration on/off (default on) and the roles it grants (default `developer`)
- `AUTH_RETURN_TO_HOSTS`: Extra bare hostnames accepted as absolute `return_to` targets, for self-hosted products outside `krewire.com`/`krewire.dev`/localhost
- `AUTH_RATE_LIMIT`, `AUTH_RATE_LIMIT_WINDOW`, `AUTH_RATE_LIMIT_PER_IP`, `AUTH_RATE_LIMIT_PER_ACCOUNT`: Form rate limiting (default on: 15m, 50 per IP, 10 per account)
- `AUTH_STATE_STORE`: Where rate-limit counters, 2FA challenges and reset tokens live: `memory`, `sql` or `redis` (default: `sql` when `AUTH_DATABASE_DSN` is set, else `memory`)
- `AUTH_REDIS_URL`: Redis server for `AUTH_STATE_STORE=redis` (`redis://[[user]:password@]host[:port][/db]`, or `rediss://` for TLS)
- `AUTH_MFA_ENCRYPTION_KEY`: 32-byte key (hex/base64) to encrypt TOTP secrets in the database
- `AUTH_DEBUG`: Debug logging (also logs undelivered e-mail bodies, which contain reset tokens)
- `KREWARE_ENV`: `local` (default), `testing`, or `production` (JSON logs)

The daemon also answers `GET /api/userinfo` (claims for a valid session
cookie or bearer session token), `GET /.well-known/openid-configuration`, and
`GET /healthz`.

### Running several replicas

Replicas are stateless apart from two shared backends:

1. **Database** (`AUTH_DATABASE_DRIVER=pgx`, `AUTH_DATABASE_DSN=…`) for
   users, sessions and recovery codes. SQLite only works for replicas on
   one host sharing the file; use PostgreSQL otherwise.
2. **State store** for rate-limit counters, pending 2FA challenges and
   password-reset tokens: `AUTH_STATE_STORE=sql` (the default with a DSN;
   table `auth_state`, created at start-up) or `AUTH_STATE_STORE=redis`
   with `AUTH_REDIS_URL`. All replicas must point at the same one.

With both, limits count across replicas, a 2FA challenge or reset link
issued by one replica works once on any replica, and no sticky sessions are
needed. If the state store is unreachable the forms answer `503` instead of
running without limits; a Redis store is also checked at start-up. Without
a DSN, or with `AUTH_STATE_STORE=memory`, run a single replica. The audit
ledger is per process in every mode. Library users wire the same stores
through `webauth.Config.StateStore`, `identity.NewStateResetTokenStore`
and `sso.SAMLConfig.ReplayStore`.

### Upgrading from earlier versions

- The session cookie is now host-only unless `AUTH_COOKIE_DOMAIN` is set; the
  `.krewire.com` default derived from `AUTH_PUBLIC_URL` is gone. Deployments
  that relied on it must set `AUTH_COOKIE_DOMAIN` explicitly, or set
  `AUTH_COOKIE_CLEAR_DOMAINS` to the old domain to retire shared cookies.
- Form posts need the `csrf_token` rendered into each page; scripted clients
  that posted to `/login` directly must fetch the form first. `GET /logout`
  now asks for confirmation instead of signing out.
- Existing plaintext session identifiers are hashed by the start-up
  migration; sessions keep working.

## Documentation Index

Comprehensive documentation is available in the [`docs/`](docs/) directory:

- [**Overview & Index**](docs/index.md): Package directory, architecture summary, and key identity concepts.
- [**Architecture & Integration Contract**](docs/architecture.md): Responsibilities, endpoints, session model, RBAC evaluation, and security invariants.
- [**Getting Started**](docs/getting-started.md): Local installation, environment variables, SQLite/PostgreSQL configuration, and running the daemon.
- [**Contributing**](CONTRIBUTING.md): Development guidelines, testing standards, and pull request workflows.

## Quality & Tests

```bash
cd auth
go test -v ./...
```
