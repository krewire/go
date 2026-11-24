package delegation

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/krewire/krewire/pkg/orm"
)

// Store persists grants. Revoke must be visible to every replica sharing
// the store as soon as it returns.
type Store interface {
	Create(ctx context.Context, g *Grant) error
	Get(ctx context.Context, id string) (*Grant, error)
	GetByTokenHash(ctx context.Context, tokenHash string) (*Grant, error)
	// Revoke marks the grant revoked at at; revoking twice keeps the first
	// revocation. Unknown IDs return ErrNotFound.
	Revoke(ctx context.Context, id, by string, at time.Time) error
	// List returns a tenant's grants, newest first; humanID narrows it to
	// one delegator when set.
	List(ctx context.Context, tenantID, humanID string) ([]*Grant, error)
}

// MemoryStore keeps grants in process memory: development and
// single-process mode only, since revocations are not seen by other
// replicas and grants are lost on restart.
type MemoryStore struct {
	mu     sync.RWMutex
	byID   map[string]*Grant
	byHash map[string]string
}

// NewMemoryStore returns an empty in-memory grant store.
func NewMemoryStore() *MemoryStore {
	return &MemoryStore{byID: map[string]*Grant{}, byHash: map[string]string{}}
}

// Create implements Store.
func (s *MemoryStore) Create(_ context.Context, g *Grant) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if _, ok := s.byID[g.ID]; ok {
		return fmt.Errorf("delegation: grant %s already exists", g.ID)
	}
	s.byID[g.ID] = g.clone()
	s.byHash[g.TokenHash] = g.ID
	return nil
}

// Get implements Store.
func (s *MemoryStore) Get(_ context.Context, id string) (*Grant, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	g, ok := s.byID[id]
	if !ok {
		return nil, ErrNotFound
	}
	return g.clone(), nil
}

// GetByTokenHash implements Store.
func (s *MemoryStore) GetByTokenHash(ctx context.Context, tokenHash string) (*Grant, error) {
	s.mu.RLock()
	id, ok := s.byHash[tokenHash]
	s.mu.RUnlock()
	if !ok {
		return nil, ErrNotFound
	}
	return s.Get(ctx, id)
}

// Revoke implements Store.
func (s *MemoryStore) Revoke(_ context.Context, id, by string, at time.Time) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	g, ok := s.byID[id]
	if !ok {
		return ErrNotFound
	}
	if g.RevokedAt.IsZero() {
		g.RevokedAt, g.RevokedBy = at.UTC(), by
	}
	return nil
}

// List implements Store.
func (s *MemoryStore) List(_ context.Context, tenantID, humanID string) ([]*Grant, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	var out []*Grant
	for _, g := range s.byID {
		if g.TenantID == tenantID && (humanID == "" || g.HumanID == humanID) {
			out = append(out, g.clone())
		}
	}
	sort.Slice(out, func(i, j int) bool { return out[i].CreatedAt.After(out[j].CreatedAt) })
	return out, nil
}

const sqlGrantsDDL = `CREATE TABLE IF NOT EXISTS auth_delegations (
  id          TEXT PRIMARY KEY,
  tenant_id   TEXT NOT NULL,
  human_id    TEXT NOT NULL,
  service_id  TEXT NOT NULL,
  agent_id    TEXT NOT NULL,
  approver_id TEXT NOT NULL DEFAULT '',
  task_id     TEXT NOT NULL DEFAULT '',
  run_id      TEXT NOT NULL DEFAULT '',
  scopes      TEXT NOT NULL,
  token_hash  TEXT NOT NULL UNIQUE,
  created_at  BIGINT NOT NULL,
  expires_at  BIGINT NOT NULL,
  revoked_at  BIGINT NOT NULL DEFAULT 0,
  revoked_by  TEXT NOT NULL DEFAULT ''
)`

const sqlGrantsIndex = `CREATE INDEX IF NOT EXISTS auth_delegations_tenant_human_idx ON auth_delegations (tenant_id, human_id)`

const sqlGrantColumns = "id, tenant_id, human_id, service_id, agent_id, approver_id, task_id, run_id, scopes, token_hash, created_at, expires_at, revoked_at, revoked_by"

// SQLStore persists grants on PostgreSQL or SQLite (table auth_delegations),
// so grants survive restarts and a revocation on one replica takes effect
// on all of them.
type SQLStore struct {
	db      *sql.DB
	dialect orm.Dialect
}

// NewSQLStore wraps db as a grant store.
func NewSQLStore(db *sql.DB, driver string) (*SQLStore, error) {
	if db == nil {
		return nil, fmt.Errorf("delegation: SQL store requires a database handle")
	}
	s := &SQLStore{db: db}
	switch strings.ToLower(strings.TrimSpace(driver)) {
	case "sqlite", "sqlite3":
		s.dialect = &orm.SQLiteDialect{}
	case "postgres", "postgresql", "pgx":
		s.dialect = &orm.PostgresDialect{}
	default:
		return nil, fmt.Errorf("delegation: unsupported SQL driver %q", driver)
	}
	return s, nil
}

// Migrate creates the grants table.
func (s *SQLStore) Migrate(ctx context.Context) error {
	for _, q := range []string{sqlGrantsDDL, sqlGrantsIndex} {
		if _, err := s.db.ExecContext(ctx, q); err != nil {
			return fmt.Errorf("delegation: migrate: %w", err)
		}
	}
	return nil
}

func (s *SQLStore) ph(i int) string { return s.dialect.Placeholder(i) }

// Create implements Store.
func (s *SQLStore) Create(ctx context.Context, g *Grant) error {
	scopes, err := json.Marshal(g.Scopes)
	if err != nil {
		return err
	}
	ph := make([]string, 14)
	for i := range ph {
		ph[i] = s.ph(i + 1)
	}
	_, err = s.db.ExecContext(ctx, "INSERT INTO auth_delegations ("+sqlGrantColumns+") VALUES ("+strings.Join(ph, ", ")+")",
		g.ID, g.TenantID, g.HumanID, g.ServiceID, g.AgentID, g.ApproverID, g.TaskID, g.RunID,
		string(scopes), g.TokenHash, g.CreatedAt.UnixNano(), g.ExpiresAt.UnixNano(), nanos(g.RevokedAt), g.RevokedBy)
	if err != nil {
		return fmt.Errorf("delegation: create grant: %w", err)
	}
	return nil
}

func nanos(t time.Time) int64 {
	if t.IsZero() {
		return 0
	}
	return t.UnixNano()
}

func (s *SQLStore) one(ctx context.Context, where string, arg string) (*Grant, error) {
	rows, err := s.db.QueryContext(ctx, "SELECT "+sqlGrantColumns+" FROM auth_delegations WHERE "+where+" = "+s.ph(1), arg)
	if err != nil {
		return nil, fmt.Errorf("delegation: read grant: %w", err)
	}
	defer func() { _ = rows.Close() }()
	if !rows.Next() {
		if err := rows.Err(); err != nil {
			return nil, fmt.Errorf("delegation: read grant: %w", err)
		}
		return nil, ErrNotFound
	}
	return scanGrant(rows)
}

// Get implements Store.
func (s *SQLStore) Get(ctx context.Context, id string) (*Grant, error) { return s.one(ctx, "id", id) }

// GetByTokenHash implements Store.
func (s *SQLStore) GetByTokenHash(ctx context.Context, tokenHash string) (*Grant, error) {
	return s.one(ctx, "token_hash", tokenHash)
}

// Revoke implements Store.
func (s *SQLStore) Revoke(ctx context.Context, id, by string, at time.Time) error {
	res, err := s.db.ExecContext(ctx, fmt.Sprintf(
		"UPDATE auth_delegations SET revoked_at = %s, revoked_by = %s WHERE id = %s AND revoked_at = 0",
		s.ph(1), s.ph(2), s.ph(3)), at.UTC().UnixNano(), by, id)
	if err != nil {
		return fmt.Errorf("delegation: revoke grant: %w", err)
	}
	if n, _ := res.RowsAffected(); n == 0 {
		if _, err := s.Get(ctx, id); err != nil {
			return err
		}
	}
	return nil
}

// List implements Store.
func (s *SQLStore) List(ctx context.Context, tenantID, humanID string) ([]*Grant, error) {
	q := "SELECT " + sqlGrantColumns + " FROM auth_delegations WHERE tenant_id = " + s.ph(1)
	args := []any{tenantID}
	if humanID != "" {
		q += " AND human_id = " + s.ph(2)
		args = append(args, humanID)
	}
	rows, err := s.db.QueryContext(ctx, q+" ORDER BY created_at DESC", args...)
	if err != nil {
		return nil, fmt.Errorf("delegation: list grants: %w", err)
	}
	defer func() { _ = rows.Close() }()
	var out []*Grant
	for rows.Next() {
		g, err := scanGrant(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, g)
	}
	return out, rows.Err()
}

func scanGrant(rows *sql.Rows) (*Grant, error) {
	var (
		g                         Grant
		scopes                    string
		created, expires, revoked int64
	)
	if err := rows.Scan(&g.ID, &g.TenantID, &g.HumanID, &g.ServiceID, &g.AgentID, &g.ApproverID,
		&g.TaskID, &g.RunID, &scopes, &g.TokenHash, &created, &expires, &revoked, &g.RevokedBy); err != nil {
		return nil, fmt.Errorf("delegation: scan grant: %w", err)
	}
	if err := json.Unmarshal([]byte(scopes), &g.Scopes); err != nil {
		return nil, errors.Join(ErrUnavailable, fmt.Errorf("delegation: corrupt scopes on grant %s: %w", g.ID, err))
	}
	g.CreatedAt = time.Unix(0, created).UTC()
	g.ExpiresAt = time.Unix(0, expires).UTC()
	if revoked != 0 {
		g.RevokedAt = time.Unix(0, revoked).UTC()
	}
	return &g, nil
}

var (
	_ Store = (*MemoryStore)(nil)
	_ Store = (*SQLStore)(nil)
)
