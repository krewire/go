# Getting Started with Krewire Auth

This guide helps developers get up and running with **Krewire Auth** locally.

## Prerequisites

- **Go**: Version 1.27.1 or newer.
- **Git**: Configured for your GitHub account.
- **SQLite / PostgreSQL** (optional): without `AUTH_DATABASE_DSN` the server uses in-memory stores; set a DSN for SQLite or PostgreSQL persistence.
- **Docker** (optional): For containerized local development and staging verification.

## Local Setup

1. **Clone the repository** (or work within the Krewire workspace root):
   ```bash
   git clone https://github.com/krewire/services/auth.git
   cd auth
   ```

2. **Verify dependencies and Go workspace**:
   If developing from the monorepo workspace root:
   ```bash
   go work sync
   ```

3. **Build the server binary**:
   ```bash
   go build -o bin/krewire-auth-server ./cmd/krewire-auth-server
   ```

## Configuration & Environment Variables

`krewire-auth-server` reads these variables (`cmd/krewire-auth-server/main.go`):

- `PORT`: HTTP port to bind (default: `8088`).
- `AUTH_BRAND`: Brand label on the sign-in pages (default: `Krewire ID`).
- `DEFAULT_TENANT`: Tenant assigned to self-registered users (default: `default`).
- `AUTH_DATABASE_DRIVER`: `sqlite` (default), `sqlite3`, `pgx`, `postgres`, or `postgresql`.
- `AUTH_DATABASE_DSN`: Connection string or SQLite file path. When empty (the default), users and sessions are kept in memory and lost on restart.
- `AUTH_TLS_CERT` / `AUTH_TLS_KEY`: Serve HTTPS directly; both must be set.
- `AUTH_TRUST_PROXY`: Set to `true` to enable proxy forwarding header trust (defaults to loopback and private networks if `AUTH_TRUSTED_PROXIES` is unset).
- `AUTH_TRUSTED_PROXIES`: Comma-separated list of trusted proxy CIDRs or IP addresses (e.g. `127.0.0.1/32,10.0.0.0/8,172.16.0.0/12,192.168.0.0/16`). Forwarding headers (`X-Forwarded-Proto`, `X-Real-IP`, and `X-Forwarded-For`) are trusted only when the connecting peer matches this list.
- `AUTH_PUBLIC_URL`: Canonical public origin (e.g. `http://localhost:8088`), used as the discovery `issuer` and as the base of password-reset links.
- `AUTH_COOKIE_DOMAIN`: Domain attribute of the `krewire_session` cookie. Empty (the default) issues a host-only cookie. Setting a parent domain (e.g. `.example.com`) sends the session token to every host under it; only do so when every such host is trusted (see [architecture.md](architecture.md#6-integration-and-trust-boundaries)).
- `AUTH_COOKIE_CLEAR_DOMAINS`: Comma-separated Domain values under which old session cookies are expired on every sign-in and sign-out. Set it to the previous `AUTH_COOKIE_DOMAIN` when narrowing the cookie scope (for example `.krewire.com`).
- `AUTH_ALLOW_SIGNUP`: `true` (default) keeps self-registration at `/register` open; `false` disables it.
- `AUTH_SIGNUP_ROLES`: Comma-separated roles given to self-registered users (default: `developer`; empty grants none).
- `AUTH_RETURN_TO_HOSTS`: Comma-separated bare hostnames accepted as absolute `return_to` targets in addition to `krewire.com`, `krewire.dev`, and localhost. Use it for self-hosted products on another domain (for example `admin.example.com`).
- `AUTH_RATE_LIMIT`: Rate limiting of sign-in, 2FA, password reset and registration is on by default; `off` disables it.
- `AUTH_RATE_LIMIT_WINDOW` / `AUTH_RATE_LIMIT_PER_IP` / `AUTH_RATE_LIMIT_PER_ACCOUNT`: Counting window (Go duration, default `15m`) and limits per client IP (default `50`) and per account (default `10`).
- `AUTH_STATE_STORE`: Where rate-limit counters, pending 2FA challenges and password-reset tokens (when there is no database) are kept: `memory`, `sql` or `redis`. Default: `sql` when `AUTH_DATABASE_DSN` is set (table `auth_state` in the same database), otherwise `memory`. Every replica must use the same `sql` or `redis` store; `memory` is for a single replica.
- `AUTH_REDIS_URL`: Redis server for `AUTH_STATE_STORE=redis`, as `redis://[[user]:password@]host[:port][/db]` or `rediss://…` for TLS. Checked at start-up.
- `AUTH_AUDIT_HMAC_KEY`: 32-byte key (hex or base64) keying the audit hash chain with HMAC-SHA256. Store it outside the database; `krewire-auth-server audit verify` needs it to check keyed events.
- `AUTH_REQUIRE_DURABLE_STATE`: `true` refuses to start in development mode (no `AUTH_DATABASE_DSN`, or `AUTH_STATE_STORE=memory`). Recommended in production.

Readiness: `GET /readyz` returns `200` with `{"status":"ready","mode":"durable",...}` or `503` naming the unreachable store. Audit chain: `krewire-auth-server audit head` prints a checkpoint to record elsewhere; `krewire-auth-server audit verify [-checkpoint seq:hash]` checks the chain. Integration tests use PostgreSQL when `AUTH_TEST_POSTGRES_DSN` is set and a local `redis-server` when one is installed.
- `AUTH_MFA_ENCRYPTION_KEY`: 32 bytes as hex or base64 (`openssl rand -base64 32`). When set with a database, TOTP secrets are stored AES-256-GCM encrypted and existing plaintext secrets are encrypted at start-up. Keep the key: encrypted secrets cannot be read without it.
- `AUTH_DEBUG` (or `KREWARE_DEBUG`): Debug logging. The server has no mail transport; with debug enabled the bodies of undelivered e-mails, including password-reset links, are written to the log.
- `KREWARE_ENV`: `local` (default), `testing`, or `production` (JSON logs).

There are no session-signing secrets: sessions are random server-side
identifiers, stored in the database only as SHA-256 digests.

## Running Locally

Run the development server directly:

```bash
PORT=8088 AUTH_DEBUG=true AUTH_PUBLIC_URL=http://localhost:8088 go run ./cmd/krewire-auth-server
```

Verify that the server is healthy:

```bash
curl -s http://127.0.0.1:8088/healthz
# Response: {"status":"healthy","service":"krewire-auth-server"}
```

## Running with Docker

The `Dockerfile` builds from the Krewire workspace root (it copies `go.work`
and the sibling modules), so run it from the parent directory:

```bash
cd ..   # workspace root containing go.work, krewire/, auth/, ...
docker build -t krewire-auth -f auth/Dockerfile .
docker run -p 8088:8088 -v auth_data:/data \
  -e AUTH_PUBLIC_URL=http://localhost:8088 -e AUTH_COOKIE_DOMAIN= -e AUTH_TRUST_PROXY=false \
  krewire-auth
```

The image defaults to the hosted Krewire settings
(`AUTH_PUBLIC_URL=https://auth.krewire.com`, `AUTH_COOKIE_DOMAIN=.krewire.com`,
`AUTH_TRUST_PROXY=true`, SQLite at `/data/auth.db`). The shared cookie domain
is an explicit opt-in for the hosted deployment; clear it (`-e
AUTH_COOKIE_DOMAIN=`) when self-hosting. See
[architecture.md](architecture.md#7-deployment-modes).
