# Module `state`

**Import path:** `github.com/krewire/services/auth/state` (plus test contract subpackage `github.com/krewire/services/auth/state/statetest`)

## Purpose & Security Role

The `state` module provides atomic, short-lived, expiring security state shared across replicas of an auth deployment: fixed-window rate-limit attempt counters, one-time replay claims (SAML assertion IDs), and single-use values (pending 2FA challenges, password-reset tokens, email-verification tokens).

Security invariants enforced by `state`:

- **Atomic Decision Operations**: Every operation that governs a security outcome is atomic in the backing store:
  - `Counter.Incr`: Redis executes `INCR` + `PEXPIRE` in a single Lua script; SQL executes a single `INSERT ... ON CONFLICT DO UPDATE ... RETURNING` that restarts expired windows.
  - `Claimer.ClaimOnce`: Redis executes `SET NX PX`; SQL executes an `INSERT ... ON CONFLICT DO UPDATE ... WHERE auth_state.expires_at <= ?` so an active claim can never be overwritten.
  - `KV.Take`: Redis executes `GET` + `DEL` in a single Lua script; SQL executes `DELETE ... RETURNING` so at most one caller across all replicas can consume a single-use token.
- **Non-Reversible Key Hashing**: `HashKey(value)` produces a 16-byte truncated SHA-256 hex digest so email addresses and bearer tokens never appear verbatim in shared stores.
- **Minimum TTL Clamping**: `clampTTL` rounds sub-millisecond or non-positive durations up to `1ms` so no ephemeral security entry accidentally persists forever.
- **Zero External Redis Client**: `Redis` speaks RESP over raw `net.Conn` / `tls.Conn` with connection pooling (`MaxIdle`), `AUTH` (password or Redis 6+ ACL user), `SELECT`, and `rediss://` TLS 1.2+.

## Architectural Position

- **Layer**: Layer 4 (IAM) leaf infrastructure module.
- **Dependencies**: Pure Go standard library (`database/sql`, `net`, `crypto/tls`, `crypto/sha256`, `sync`, `time`). Zero internal or third-party dependencies in the main `state` package (`state/statetest` imports `hub/postgres` and `hub/sqlite` for integration tests).
- **Layering & Lateral Decoupling**: Enforced by `conformance/layering_test.go`, `state` must never import `middleware`, `webauth`, `cmd`, or `internal`.

## Core Concepts & APIs

### Interfaces & Helpers

- `Counter`: `Incr(ctx, key, window) (count int64, ttl time.Duration, err error)`, `Count(ctx, key) (count int64, ttl time.Duration, err error)`, `Delete(ctx, key) error`.
- `Claimer`: `ClaimOnce(ctx, key, ttl) (bool, error)`.
- `KV`: `Put(ctx, key, value, ttl) error`, `Get(ctx, key) (string, error)`, `Take(ctx, key) (string, error)`, `Delete(ctx, key) error`.
- `Store`: Combines `Counter`, `Claimer`, and `KV`.
- `ErrNotFound`: Returned by `Get` and `Take` when a key is missing or expired.
- `HashKey(value string) string`: Fixed-length key hashing helper.

### Backends

- `Memory` (`NewMemory()`, `SetClock(now)`, `Len()`): Process-local `Store` for single-replica and test use; sweeps expired entries periodically (`memSweepEvery = 1m`, `memSweepSize = 10_000`).
- `Redis` (`RedisOptions`, `ParseRedisURL(raw)`, `NewRedis(opts)`, `Ping(ctx)`, `Close()`): Multi-replica `Store` for Redis 2.6+ (Lua scripting).
- `SQL` (`NewSQL(db, driver)`, `Migrate(ctx)`, `SetClock(now)`, `SQLTable = "auth_state"`): Multi-replica `Store` on PostgreSQL or SQLite 3.35+ (`RETURNING` support).

## Realistic Usage Examples

### Wiring a Multi-Replica Redis State Store

```go
package main

import (
	"context"
	"time"

	"github.com/krewire/services/auth/state"
)

func claimAssertionOnce(ctx context.Context, redisURL, assertionID string) (bool, error) {
	opts, err := state.ParseRedisURL(redisURL)
	if err != nil {
		return false, err
	}
	st := state.NewRedis(opts)
	defer func() { _ = st.Close() }()

	if err := st.Ping(ctx); err != nil {
		return false, err
	}
	return st.ClaimOnce(ctx, "saml:"+state.HashKey(assertionID), 10*time.Minute)
}
```

## Verification

```bash
cd /home/krewire/workspace/krewire/auth
gofmt -l ./state
go vet ./state/...
go test -v ./state/...
CGO_ENABLED=0 go build ./state/...
```
