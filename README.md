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
│   ├── delegation/              # Agent/toolchain principals and bounded delegated grants
│   ├── state/                   # Shared short-lived state (memory, SQL, Redis)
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
  for users, sessions, PATs, password-reset and e-mail verification tokens
  (single-use, atomic consumption) and recovery codes; Redis for sessions;
  reset and verification tokens can also live in a shared `pkg/state`
  store. Persistent session stores
  keep only SHA-256 digests of session identifiers. Passwords use
  PBKDF2-HMAC-SHA256 (`$pbkdf2-sha256$i=600000$<salt>$<hash>`) with 600,000
  iterations default (bounded to [10,000, 2,000,000]), 16-byte salt (16–64 bytes),
  and 32-byte key (32–64 bytes); parameter bounds are enforced before PBKDF2 execution
  to prevent CPU/memory exhaustion, and valid legacy hashes are upgraded transparently on login. Also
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
  (`ReplayStore` shares replay protection across replicas with atomic claim-if-absent semantics, while in-memory `SAMLReplayCache` is bounded to prevent memory exhaustion and fails closed upon capacity exhaustion; multi-replica deployments configure `ReplayStore` via `pkg/state`).
- **`pkg/state`**: Shared short-lived state (attempt counters, one-time
  claims, single-use values) with memory, Redis and SQL implementations,
  used for rate limits, 2FA challenges, reset tokens and SAML replay.
- **`pkg/audit`**: Audit event model (actor, action, tenant, timestamp,
  source, outcome, and human -> toolchain -> agent provenance) and the
  `ChainedLedger` interface. `SQLAuditLedger` (PostgreSQL/SQLite) is durable,
  append-only (database triggers reject UPDATE/DELETE) and hash-chained,
  optionally with an HMAC key; `Verify` detects modified, deleted or
  reordered events and, with external checkpoints, truncation. The memory
  ledger is for development only.
- **`pkg/delegation`**: Human, toolchain-service and agent principals.
  A human delegates explicit, tenant-bound, expiring, revocable scopes to
  one service and agent; `Service.Authorize` re-checks the grant on every
  tool execution and audits each decision with its provenance chain.
- **`cmd/krewire-auth-server`**: Standalone daemon serving the `webauth`
  routes, `/healthz` and `/readyz`, plus `user` and `audit` CLI commands.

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
- `AUTH_TRUST_PROXY`: Boolean flag to enable proxy forwarding header trust. When enabled without `AUTH_TRUSTED_PROXIES`, defaults to loopback and private networks.
- `AUTH_TRUSTED_PROXIES`: Explicit comma-separated CIDR networks and/or IP addresses of trusted reverse proxies (e.g. `127.0.0.1/32,10.0.0.0/8,172.16.0.0/12,192.168.0.0/16`). Forwarding headers (`X-Forwarded-For`, `X-Real-IP`, `X-Forwarded-Proto`) are trusted only when the connecting peer belongs to one of these networks.
- `AUTH_PUBLIC_URL`: External origin used as the discovery `issuer` and in reset links (default: derived from the request host)
- `AUTH_COOKIE_DOMAIN`: Session cookie domain (default: host-only; a parent domain shares the session with every host under it)
- `AUTH_COOKIE_CLEAR_DOMAINS`: Old cookie domains to expire on sign-in/sign-out when narrowing the cookie scope
- `AUTH_ALLOW_SIGNUP` / `AUTH_SIGNUP_ROLES`: Self-registration on/off (default on) and the roles it grants (default `developer`)
- `AUTH_RETURN_TO_HOSTS`: Extra bare hostnames accepted as absolute `return_to` targets, for self-hosted products outside `krewire.com`/`krewire.dev`/localhost
- `AUTH_RATE_LIMIT`, `AUTH_RATE_LIMIT_WINDOW`, `AUTH_RATE_LIMIT_PER_IP`, `AUTH_RATE_LIMIT_PER_ACCOUNT`: Form rate limiting (default on: 15m, 50 per IP, 10 per account)
- `AUTH_STATE_STORE`: Where rate-limit counters, 2FA challenges and reset tokens live: `memory`, `sql` or `redis` (default: `sql` when `AUTH_DATABASE_DSN` is set, else `memory`)
- `AUTH_REDIS_URL`: Redis server for `AUTH_STATE_STORE=redis` (`redis://[[user]:password@]host[:port][/db]`, or `rediss://` for TLS)
- `AUTH_SMTP_HOST`: SMTP server hostname for outbound email delivery (e.g. `smtp.example.com`). When set, reset emails are dispatched via stdlib `net/smtp`.
- `AUTH_SMTP_PORT`: SMTP server port (default: `587`).
- `AUTH_SMTP_USER` / `AUTH_SMTP_PASSWORD`: SMTP credentials for PLAIN authentication.
- `AUTH_SMTP_FROM`: Sender email address (default: `AUTH_ADMIN_EMAIL` or `no-reply@krewire.local`).
- `AUTH_MFA_ENCRYPTION_KEY`: 32-byte key (hex/base64) to encrypt TOTP secrets in the database
- `AUTH_AUDIT_HMAC_KEY`: 32-byte key (hex/base64) that keys the audit hash chain (HMAC-SHA256); keep it outside the database
- `AUTH_REQUIRE_DURABLE_STATE`: `true` refuses to start in development mode (no `AUTH_DATABASE_DSN`, or `AUTH_STATE_STORE=memory`)
- `AUTH_DEBUG`: Debug logging. Structured loggers and audit ledgers automatically redact sensitive tokens, verification links, recovery codes, and message bodies.
- `KREWARE_ENV`: `local` (default), `testing`, or `production` (JSON logs)

The daemon also answers `GET /api/userinfo` (claims for a valid session
cookie or bearer session token), `GET /.well-known/openid-configuration`,
`GET /healthz` (liveness) and `GET /readyz` (503 naming any unreachable
database, state store or audit ledger).

### Persistence modes

| Mode | When | Security-critical state |
|------|------|-------------------------|
| **durable** | `AUTH_DATABASE_DSN` set and `AUTH_STATE_STORE` is `sql` (default) or `redis` | Users, sessions, PATs, reset tokens, recovery codes, used TOTP steps and the audit ledger in the database; rate limits and pending 2FA challenges in the shared state store. Survives restarts and is shared by replicas. |
| **development** | no DSN, or `AUTH_STATE_STORE=memory` | Some or all of it in process memory: lost on restart, not shared between replicas. Single process only. |

The mode is logged at start-up (with a warning listing what is in memory in
development mode) and reported by `/readyz`. Set
`AUTH_REQUIRE_DURABLE_STATE=true` in production so a missing DSN or state
store stops the daemon instead of silently degrading.

### Audit trail

With a DSN, audit events are stored in `auth_audit_events`: append-only
(UPDATE, DELETE and, on PostgreSQL, TRUNCATE are rejected by triggers) and
hash-chained across replicas. Verify the chain and record checkpoints
outside the database (log pipeline, ticket, object storage):

```bash
krewire-auth-server audit head                      # {"seq": 1042, "hash": "v1:hmac-sha256:..."}
krewire-auth-server audit verify -checkpoint 1042:v1:hmac-sha256:...
```

`verify` exits non-zero on the first modified, missing or reordered event,
or when a recorded checkpoint is gone (truncation). The model and its limits
are in [architecture §7](docs/architecture.md).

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
needed. If a state or token store is unreachable the forms answer `503`
instead of running without limits or one-time checks, the error is logged
with the failing store and what to check, and `/readyz` reports it; a Redis
store is also checked at start-up. The audit ledger is shared through the
database. Without a DSN, or with `AUTH_STATE_STORE=memory`, run a single
replica. Library users wire the same stores through
`webauth.Config.StateStore`, `identity.NewSQLResetTokenStore`,
`identity.NewStateResetTokenStore`, `audit.NewSQLAuditLedger`,
`delegation.NewSQLStore` and `sso.SAMLConfig.ReplayStore`.

### Production Mail Provider & Protected Outbox

By default, the Auth server runs with no mail transport configured. When password reset or account verification emails are triggered in this mode:
- Outbound message dispatch fails closed and returns `ErrNoMailTransport`.
- Only minimized metadata (`message_id`, SHA-256 `recipient_hash`, masked recipient `u***@example.com`, and `status: delivery_unavailable`) is emitted to the server logger.
- Full message bodies, one-time reset URLs, and raw tokens are **never** written to application logs, audit events, or debug output at any log level.

To configure production email delivery:
```bash
export AUTH_SMTP_HOST="smtp.example.com"
export AUTH_SMTP_PORT="587"
export AUTH_SMTP_USER="smtp-username"
export AUTH_SMTP_PASSWORD="smtp-password"
export AUTH_SMTP_FROM="noreply@example.com"
```
When `AUTH_SMTP_HOST` is configured, messages are securely dispatched via standard library `net/smtp`.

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
- The start-up migration adds `source`, `provenance`, `seq`, `prev_hash` and
  `hash` columns and append-only triggers to `auth_audit_events`. Rows written
  before the upgrade stay readable and are reported as `legacy` by
  `audit verify`; the chain starts with the first new event. Retention or
  pruning now needs a deliberate administrative step (dropping the
  triggers), which the chain then makes visible.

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
