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
   git clone https://github.com/krewire/auth.git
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
- `AUTH_TRUST_PROXY`: Set to `true` only when the server is reachable exclusively through a reverse proxy; enables `X-Forwarded-Proto`, `X-Real-IP`, and `X-Forwarded-For`.
- `AUTH_PUBLIC_URL`: Canonical public origin (e.g. `http://localhost:8088`), used as the discovery `issuer` and as the base of password-reset links.
- `AUTH_COOKIE_DOMAIN`: Domain attribute of the `krewire_session` cookie. Defaults to host-only, or `.krewire.com` when `AUTH_PUBLIC_URL` contains `krewire.com`.
- `AUTH_DEBUG` (or `KREWARE_DEBUG`): Debug logging. The server has no mail transport; with debug enabled the bodies of undelivered e-mails, including password-reset links, are written to the log.
- `KREWARE_ENV`: `local` (default), `testing`, or `production` (JSON logs).

There are no session-signing secrets: sessions are random server-side identifiers.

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
`AUTH_TRUST_PROXY=true`, SQLite at `/data/auth.db`). Override them when
self-hosting; see [architecture.md](architecture.md#7-deployment-modes).
