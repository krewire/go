// Package state holds short-lived security state that every replica of an
// auth deployment must share: attempt counters for rate limiting, one-time
// claims (SAML assertion replay), and single-use values (pending 2FA
// challenges, password reset tokens).
//
// Three implementations share one contract: Memory (process-local, the
// default), Redis (RESP over TCP, no client library) and SQL (PostgreSQL or
// SQLite through database/sql). Every operation that decides a security
// outcome is atomic in the backing store: Incr is INCR+PEXPIRE in one Lua
// script or one SQL upsert, ClaimOnce is SET NX or an insert that only
// replaces an expired row, and Take is GET+DEL in one script or a
// DELETE ... RETURNING.
package state

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"time"
)

// ErrNotFound reports a missing or expired key.
var ErrNotFound = errors.New("state: key not found or expired")

// Counter counts events per key in fixed windows.
type Counter interface {
	// Incr adds one to key and returns the new count and the time left in
	// the key's window. The window starts with the first Incr after the
	// key is absent or expired; later calls do not extend it.
	Incr(ctx context.Context, key string, window time.Duration) (count int64, ttl time.Duration, err error)
	// Count returns the current count and remaining window of key, or zero
	// values when it is absent or expired.
	Count(ctx context.Context, key string) (count int64, ttl time.Duration, err error)
	// Delete forgets key.
	Delete(ctx context.Context, key string) error
}

// Claimer records one-time identifiers.
type Claimer interface {
	// ClaimOnce stores key for ttl and reports true only for the first
	// caller while the key is live.
	ClaimOnce(ctx context.Context, key string, ttl time.Duration) (bool, error)
}

// KV stores text values with an expiry.
type KV interface {
	// Put stores value under key for ttl, replacing any previous value.
	Put(ctx context.Context, key, value string, ttl time.Duration) error
	// Get returns the live value of key, or ErrNotFound.
	Get(ctx context.Context, key string) (string, error)
	// Take returns the live value of key and deletes it atomically, so at
	// most one caller receives it; otherwise ErrNotFound.
	Take(ctx context.Context, key string) (string, error)
	// Delete forgets key.
	Delete(ctx context.Context, key string) error
}

// Store is the full shared-state contract. Keys from different features
// share one namespace, so callers prefix them (for example "rl:", "2fa:").
type Store interface {
	Counter
	Claimer
	KV
}

// HashKey returns a fixed-length, non-reversible key component for values
// that should not appear in the store verbatim (e-mail addresses, bearer
// tokens).
func HashKey(value string) string {
	sum := sha256.Sum256([]byte(value))
	return hex.EncodeToString(sum[:16])
}

// minTTL is the shortest expiry stored; shorter or negative durations are
// rounded up so a key never lives forever by accident.
const minTTL = time.Millisecond

func clampTTL(d time.Duration) time.Duration {
	if d < minTTL {
		return minTTL
	}
	return d
}
