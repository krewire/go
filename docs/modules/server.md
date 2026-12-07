# Module `server`

**Import path:** `github.com/krewire/services/auth/server` (`package main`)

## Purpose & Security Role

The `server` module is the standalone HTTP identity daemon (`krewire-auth-server`) and operational CLI. It wires together `identity`, `state`, `audit`, `middleware`, `webauth`, and SQL drivers (`hub/sqlite`, `hub/postgres`) into a single pure-Go binary (`CGO_ENABLED=0`) that serves browser authentication flows, OIDC discovery, userinfo, and health/readiness probes.

Security and operational invariants enforced by `server`:

- **Durable vs. Development Mode Classification**: `Config.PersistenceMode()` classifies the deployment as `ModeDurable` (`"durable"`) only when `AUTH_DATABASE_DSN` is set and `AUTH_STATE_STORE` is not `"memory"`; otherwise `ModeDevelopment` (`"development"`). Setting `AUTH_REQUIRE_DURABLE_STATE=true` refuses startup in development mode.
- **Startup MFA Secret Encryption**: When `AUTH_MFA_ENCRYPTION_KEY` (32 bytes, hex or base64) is configured with a SQL database, `OpenStores` calls `users.SetSecretKey` and `users.EncryptMFASecrets` at startup to seal any existing plaintext TOTP secrets with AES-256-GCM.
- **No-Secrets Email Redaction**: `NewEmailSender` wraps the logger in `audit.NewRedactingLogger`. When `AUTH_SMTP_HOST` is unset, it refuses delivery with `ErrNoMailTransport` and logs only sanitized metadata (message ID, `audit.HashRecipient`, `audit.MaskEmail`) without leaking reset tokens or message bodies.
- **Trusted Proxy & Readiness Checks**: Applies `middleware.TrustProxy` / `middleware.TrustProxyNetworks` from `AUTH_TRUST_PROXY` and `AUTH_TRUSTED_PROXIES`, and exposes `GET /readyz` (`ReadinessHandler`) probing the database, shared `state.Store`, and `audit.ChainedLedger`, returning `503` if any dependency is unreachable.
- **Audit Chain CLI**: Supports `audit head` (prints the current `Seq:Hash` checkpoint) and `audit verify [-checkpoint seq:hash]` (verifies the full `SQLAuditLedger` chain, keyed with `AUTH_AUDIT_HMAC_KEY` when configured).

## Architectural Position

- **Layer**: Layer 4 (IAM) executable daemon & CLI entrypoint.
- **Dependencies**:
  - Auth modules: `audit`, `identity`, `middleware`, `state`, `version`, `webauth`
  - Hub drivers: `github.com/krewire/hub/postgres`, `github.com/krewire/hub/sqlite`
  - Core foundation: `github.com/krewire/krewire/env`, `github.com/krewire/krewire/log`, `github.com/krewire/krewire/web`
- **Layering & Lateral Decoupling**: Consumes lower auth modules and `hub` drivers; never imported by any library module.

## Core Concepts & APIs

### Configuration & Persistence (`config.go`, `db.go`, `durability.go`)

- `Config` & `LoadConfig(logger Logger) (*Config, error)`: Reads `PORT` (`8088`), `AUTH_BRAND`, `DEFAULT_TENANT`, `AUTH_DATABASE_DRIVER`, `AUTH_DATABASE_DSN`, `AUTH_MFA_ENCRYPTION_KEY`, `AUTH_TLS_CERT`/`AUTH_TLS_KEY`, `AUTH_TRUST_PROXY`, `AUTH_TRUSTED_PROXIES`, `AUTH_PUBLIC_URL`, `AUTH_COOKIE_DOMAIN`, `AUTH_COOKIE_CLEAR_DOMAINS`, `AUTH_RETURN_TO_HOSTS`, `AUTH_ALLOW_SIGNUP`, `AUTH_SIGNUP_ROLES`, `AUTH_RATE_LIMIT*`, `AUTH_STATE_STORE`, `AUTH_REDIS_URL`, `AUTH_AUDIT_HMAC_KEY`, `AUTH_REQUIRE_DURABLE_STATE`, and `AUTH_SMTP_*`.
- `OpenDatabase(ctx, driver, dsn) (*sql.DB, error)`: Opens SQLite (with WAL, `busy_timeout=5000`, `foreign_keys=ON`) or PostgreSQL (`pgx`) with bounded connection pools.
- `OpenStores(logger, cfg)` & `OpenStateStore(logger, cfg, db)` & `OpenAuditLedger(ctx, cfg, db)`: Initializes user/session stores, shared state (`memory`, `sql`, `redis`), and hash-chained audit ledger.
- `ReadinessHandler(cfg, db, st, ledger) http.HandlerFunc`: Serves `GET /readyz`.
- `NewEmailSender(cfg, logger)`: SMTP sender or fail-closed `ErrNoMailTransport` stub.

### HTTP & CLI Entrypoint (`main.go`, `server.go`)

- `Run(ctx context.Context, args []string, logger Logger) error`: Dispatches CLI subcommands (`audit head`, `audit verify`) or starts the HTTP/HTTPS server mounting `webauth.Handler`, `/healthz`, and `/readyz` with graceful shutdown (`DefaultShutdownTimeout = 5s`).

## Realistic Usage Examples

### Running the Daemon in Durable Mode

```bash
PORT=8088 \
AUTH_PUBLIC_URL=https://auth.example.com \
AUTH_DATABASE_DRIVER=postgres \
AUTH_DATABASE_DSN="postgres://auth:secret@db.internal:5432/krewire_auth?sslmode=require" \
AUTH_STATE_STORE=redis \
AUTH_REDIS_URL="rediss://redis.internal:6379/0" \
AUTH_MFA_ENCRYPTION_KEY="$(openssl rand -base64 32)" \
AUTH_AUDIT_HMAC_KEY="$(openssl rand -hex 32)" \
AUTH_REQUIRE_DURABLE_STATE=true \
go run ./server
```

### Printing and Verifying an Audit Checkpoint

```bash
AUTH_DATABASE_DRIVER=sqlite AUTH_DATABASE_DSN=/data/auth.db \
  go run ./server audit head

AUTH_DATABASE_DRIVER=sqlite AUTH_DATABASE_DSN=/data/auth.db \
  AUTH_AUDIT_HMAC_KEY="$KEY" \
  go run ./server audit verify -checkpoint 42:v1:hmac-sha256:abcdef...
```

## Verification

```bash
cd /home/krewire/workspace/krewire/auth
gofmt -l ./server
go vet ./server/...
go test -v ./server/...
CGO_ENABLED=0 go build ./server/...
```
