package state

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"strings"
	"sync"
	"time"
)

// SQLTable is the table used by the SQL store.
const SQLTable = "auth_state"

const sqlStateDDL = `CREATE TABLE IF NOT EXISTS auth_state (
  k          TEXT PRIMARY KEY,
  v          TEXT NOT NULL DEFAULT '',
  n          BIGINT NOT NULL DEFAULT 0,
  expires_at BIGINT NOT NULL
)`

const sqlStateIndex = `CREATE INDEX IF NOT EXISTS auth_state_expires_at_idx ON auth_state (expires_at)`

// sqlSweepEvery bounds how often expired rows are deleted.
const sqlSweepEvery = time.Minute

// SQL is a Store on PostgreSQL or SQLite (3.35+ for RETURNING), sharing the
// database the user and session stores use. Expiry times are Unix
// nanoseconds; expired rows are ignored by reads and deleted at most once a
// minute by a writer.
type SQL struct {
	db       *sql.DB
	postgres bool
	now      func() time.Time

	sweepMu   sync.Mutex
	lastSweep time.Time
}

// NewSQL wraps db. driver names the database/sql driver backing it
// ("sqlite", "sqlite3", "pgx", "postgres" or "postgresql").
func NewSQL(db *sql.DB, driver string) (*SQL, error) {
	if db == nil {
		return nil, errors.New("state: SQL store requires a database handle")
	}
	s := &SQL{db: db, now: time.Now}
	switch strings.ToLower(strings.TrimSpace(driver)) {
	case "sqlite", "sqlite3":
	case "pgx", "postgres", "postgresql":
		s.postgres = true
	default:
		return nil, fmt.Errorf("state: unsupported SQL driver %q (supported: sqlite, sqlite3, postgres, postgresql, pgx)", driver)
	}
	return s, nil
}

// Migrate creates the state table. It is idempotent.
func (s *SQL) Migrate(ctx context.Context) error {
	for _, stmt := range []string{sqlStateDDL, sqlStateIndex} {
		if _, err := s.db.ExecContext(ctx, stmt); err != nil {
			return fmt.Errorf("state: migrate %s: %w", SQLTable, err)
		}
	}
	return nil
}

// SetClock replaces the store's clock; it exists for tests.
func (s *SQL) SetClock(now func() time.Time) { s.now = now }

// q numbers "?" placeholders for PostgreSQL. Arguments are always passed in
// order of appearance, so SQLite's positional "?" works unchanged.
func (s *SQL) q(query string) string {
	if !s.postgres {
		return query
	}
	var sb strings.Builder
	n := 0
	for _, r := range query {
		if r == '?' {
			n++
			fmt.Fprintf(&sb, "$%d", n)
			continue
		}
		sb.WriteRune(r)
	}
	return sb.String()
}

// sweep deletes expired rows, at most once per sqlSweepEvery.
func (s *SQL) sweep(ctx context.Context, now time.Time) {
	s.sweepMu.Lock()
	if now.Sub(s.lastSweep) < sqlSweepEvery {
		s.sweepMu.Unlock()
		return
	}
	s.lastSweep = now
	s.sweepMu.Unlock()
	_, _ = s.db.ExecContext(ctx, s.q(`DELETE FROM auth_state WHERE expires_at <= ?`), now.UnixNano())
}

// Incr implements Counter with a single upsert that restarts the window
// when the stored one has expired.
func (s *SQL) Incr(ctx context.Context, key string, window time.Duration) (int64, time.Duration, error) {
	now := s.now()
	s.sweep(ctx, now)
	nowNS := now.UnixNano()
	var (
		count   int64
		expires int64
	)
	err := s.db.QueryRowContext(ctx, s.q(`INSERT INTO auth_state (k, v, n, expires_at) VALUES (?, '', 1, ?)
ON CONFLICT (k) DO UPDATE SET
  n = CASE WHEN auth_state.expires_at <= ? THEN 1 ELSE auth_state.n + 1 END,
  v = CASE WHEN auth_state.expires_at <= ? THEN '' ELSE auth_state.v END,
  expires_at = CASE WHEN auth_state.expires_at <= ? THEN excluded.expires_at ELSE auth_state.expires_at END
RETURNING n, expires_at`),
		key, now.Add(clampTTL(window)).UnixNano(), nowNS, nowNS, nowNS).Scan(&count, &expires)
	if err != nil {
		return 0, 0, fmt.Errorf("state: incr: %w", err)
	}
	return count, time.Duration(expires - nowNS), nil
}

// Count implements Counter.
func (s *SQL) Count(ctx context.Context, key string) (int64, time.Duration, error) {
	now := s.now().UnixNano()
	var count, expires int64
	err := s.db.QueryRowContext(ctx, s.q(`SELECT n, expires_at FROM auth_state WHERE k = ? AND expires_at > ?`), key, now).Scan(&count, &expires)
	if errors.Is(err, sql.ErrNoRows) {
		return 0, 0, nil
	}
	if err != nil {
		return 0, 0, fmt.Errorf("state: count: %w", err)
	}
	return count, time.Duration(expires - now), nil
}

// ClaimOnce implements Claimer: the insert succeeds for a new key, replaces
// an expired row, and changes nothing while a live row exists.
func (s *SQL) ClaimOnce(ctx context.Context, key string, ttl time.Duration) (bool, error) {
	now := s.now()
	s.sweep(ctx, now)
	res, err := s.db.ExecContext(ctx, s.q(`INSERT INTO auth_state (k, v, n, expires_at) VALUES (?, '', 0, ?)
ON CONFLICT (k) DO UPDATE SET v = excluded.v, n = excluded.n, expires_at = excluded.expires_at
WHERE auth_state.expires_at <= ?`),
		key, now.Add(clampTTL(ttl)).UnixNano(), now.UnixNano())
	if err != nil {
		return false, fmt.Errorf("state: claim: %w", err)
	}
	n, err := res.RowsAffected()
	if err != nil {
		return false, fmt.Errorf("state: claim: %w", err)
	}
	return n == 1, nil
}

// Put implements KV.
func (s *SQL) Put(ctx context.Context, key, value string, ttl time.Duration) error {
	now := s.now()
	s.sweep(ctx, now)
	_, err := s.db.ExecContext(ctx, s.q(`INSERT INTO auth_state (k, v, n, expires_at) VALUES (?, ?, 0, ?)
ON CONFLICT (k) DO UPDATE SET v = excluded.v, n = excluded.n, expires_at = excluded.expires_at`),
		key, value, now.Add(clampTTL(ttl)).UnixNano())
	if err != nil {
		return fmt.Errorf("state: put: %w", err)
	}
	return nil
}

// Get implements KV.
func (s *SQL) Get(ctx context.Context, key string) (string, error) {
	var v string
	err := s.db.QueryRowContext(ctx, s.q(`SELECT v FROM auth_state WHERE k = ? AND expires_at > ?`), key, s.now().UnixNano()).Scan(&v)
	if errors.Is(err, sql.ErrNoRows) {
		return "", ErrNotFound
	}
	if err != nil {
		return "", fmt.Errorf("state: get: %w", err)
	}
	return v, nil
}

// Take implements KV with DELETE ... RETURNING, so concurrent callers
// cannot both receive the value.
func (s *SQL) Take(ctx context.Context, key string) (string, error) {
	var v string
	err := s.db.QueryRowContext(ctx, s.q(`DELETE FROM auth_state WHERE k = ? AND expires_at > ? RETURNING v`), key, s.now().UnixNano()).Scan(&v)
	if errors.Is(err, sql.ErrNoRows) {
		return "", ErrNotFound
	}
	if err != nil {
		return "", fmt.Errorf("state: take: %w", err)
	}
	return v, nil
}

// Delete implements Counter and KV.
func (s *SQL) Delete(ctx context.Context, key string) error {
	if _, err := s.db.ExecContext(ctx, s.q(`DELETE FROM auth_state WHERE k = ?`), key); err != nil {
		return fmt.Errorf("state: delete: %w", err)
	}
	return nil
}

var _ Store = (*SQL)(nil)
