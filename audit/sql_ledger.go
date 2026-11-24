package audit

import (
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
	"strings"
	"time"

	"github.com/krewire/krewire/pkg/errs"
	"github.com/krewire/krewire/pkg/orm"
)

const sqlAuditTable = "auth_audit_events"

const sqlAuditDDL = `CREATE TABLE IF NOT EXISTS auth_audit_events (
  id         TEXT PRIMARY KEY,
  timestamp  BIGINT NOT NULL,
  actor_id   TEXT NOT NULL,
  tenant_id  TEXT NOT NULL,
  action     TEXT NOT NULL,
  resource   TEXT NOT NULL,
  target_id  TEXT NOT NULL DEFAULT '',
  status     TEXT NOT NULL,
  ip_address TEXT NOT NULL DEFAULT '',
  user_agent TEXT NOT NULL DEFAULT '',
  metadata   TEXT NOT NULL DEFAULT '{}'
)`

// sqlAuditAddedColumns are the columns added after the first release of the
// table; Migrate adds whichever an existing table lacks. Rows written before
// chaining keep seq NULL and are reported as legacy by Verify.
var sqlAuditAddedColumns = []struct{ name, ddl string }{
	{"source", "source TEXT NOT NULL DEFAULT ''"},
	{"provenance", "provenance TEXT NOT NULL DEFAULT ''"},
	{"seq", "seq BIGINT"},
	{"prev_hash", "prev_hash TEXT NOT NULL DEFAULT ''"},
	{"hash", "hash TEXT NOT NULL DEFAULT ''"},
}

var sqlAuditIndexes = []string{
	`CREATE INDEX IF NOT EXISTS auth_audit_tenant_id_idx ON auth_audit_events (tenant_id)`,
	`CREATE INDEX IF NOT EXISTS auth_audit_actor_id_idx ON auth_audit_events (actor_id)`,
	`CREATE INDEX IF NOT EXISTS auth_audit_action_idx ON auth_audit_events (action)`,
	`CREATE INDEX IF NOT EXISTS auth_audit_timestamp_idx ON auth_audit_events (timestamp)`,
	`CREATE UNIQUE INDEX IF NOT EXISTS auth_audit_seq_idx ON auth_audit_events (seq)`,
}

// Append-only enforcement: UPDATE and DELETE (and TRUNCATE on PostgreSQL)
// are rejected by the database itself, whichever client issues them.
var sqliteAuditTriggers = []string{
	`CREATE TRIGGER IF NOT EXISTS auth_audit_events_no_update BEFORE UPDATE ON auth_audit_events
BEGIN SELECT RAISE(ABORT, 'auth_audit_events is append-only'); END`,
	`CREATE TRIGGER IF NOT EXISTS auth_audit_events_no_delete BEFORE DELETE ON auth_audit_events
BEGIN SELECT RAISE(ABORT, 'auth_audit_events is append-only'); END`,
}

var postgresAuditTriggers = []string{
	`CREATE OR REPLACE FUNCTION auth_audit_events_append_only() RETURNS trigger
LANGUAGE plpgsql AS $$ BEGIN RAISE EXCEPTION 'auth_audit_events is append-only'; END $$`,
	`DO $$ BEGIN
  IF NOT EXISTS (SELECT 1 FROM pg_trigger WHERE tgname = 'auth_audit_events_no_modify'
                 AND tgrelid = 'auth_audit_events'::regclass) THEN
    CREATE TRIGGER auth_audit_events_no_modify BEFORE UPDATE OR DELETE ON auth_audit_events
      FOR EACH ROW EXECUTE FUNCTION auth_audit_events_append_only();
  END IF;
  IF NOT EXISTS (SELECT 1 FROM pg_trigger WHERE tgname = 'auth_audit_events_no_truncate'
                 AND tgrelid = 'auth_audit_events'::regclass) THEN
    CREATE TRIGGER auth_audit_events_no_truncate BEFORE TRUNCATE ON auth_audit_events
      FOR EACH STATEMENT EXECUTE FUNCTION auth_audit_events_append_only();
  END IF;
END $$`,
}

// auditLockKey is the PostgreSQL advisory lock serialising migrations and
// appends to the chain across replicas.
const auditLockKey = 0x6b77617564 // "kwaud"

// SQLAuditLedger implements ChainedLedger on PostgreSQL or SQLite. Events
// survive restarts, every replica appends to one hash chain, and the table
// rejects UPDATE and DELETE.
type SQLAuditLedger struct {
	db       *sql.DB
	dialect  orm.Dialect
	postgres bool
	chain    chainer
}

// NewSQLAuditLedger wraps db as a persistent audit ledger.
func NewSQLAuditLedger(db *sql.DB, driver string) (*SQLAuditLedger, error) {
	if db == nil {
		return nil, errs.UsageError("audit: SQL audit ledger requires a database handle")
	}
	l := &SQLAuditLedger{db: db}
	switch strings.ToLower(strings.TrimSpace(driver)) {
	case "sqlite", "sqlite3":
		l.dialect = &orm.SQLiteDialect{}
	case "postgres", "postgresql", "pgx":
		l.dialect = &orm.PostgresDialect{}
		l.postgres = true
	default:
		return nil, errs.UsageError(fmt.Sprintf("audit: unsupported SQL driver %q", driver))
	}
	return l, nil
}

// SetHMACKey keys the hash chain for events recorded from now on, and is
// needed to verify keyed events. The key must be at least 16 bytes.
func (l *SQLAuditLedger) SetHMACKey(key []byte) error {
	if len(key) < 16 {
		return errs.UsageError("audit: HMAC key must be at least 16 bytes")
	}
	l.chain = chainer{key: append([]byte(nil), key...)}
	return nil
}

// Migrate creates the audit events table, adds the integrity and
// provenance columns to a table from an earlier release, and installs the
// append-only triggers. It is safe to run concurrently from several
// replicas.
func (l *SQLAuditLedger) Migrate(ctx context.Context) error {
	tx, err := l.db.BeginTx(ctx, nil)
	if err != nil {
		return errs.FailureError(fmt.Sprintf("audit: migrate: %v", err))
	}
	defer func() { _ = tx.Rollback() }()
	if l.postgres {
		if _, err := tx.ExecContext(ctx, fmt.Sprintf("SELECT pg_advisory_xact_lock(%d)", auditLockKey)); err != nil {
			return errs.FailureError(fmt.Sprintf("audit: migrate lock: %v", err))
		}
	}
	if _, err := tx.ExecContext(ctx, sqlAuditDDL); err != nil {
		return errs.FailureError(fmt.Sprintf("audit: migrate table: %v", err))
	}
	have, err := l.columns(ctx, tx)
	if err != nil {
		return err
	}
	for _, c := range sqlAuditAddedColumns {
		if have[c.name] {
			continue
		}
		if _, err := tx.ExecContext(ctx, "ALTER TABLE "+sqlAuditTable+" ADD COLUMN "+c.ddl); err != nil {
			return errs.FailureError(fmt.Sprintf("audit: add column %s: %v", c.name, err))
		}
	}
	for _, idx := range sqlAuditIndexes {
		if _, err := tx.ExecContext(ctx, idx); err != nil {
			return errs.FailureError(fmt.Sprintf("audit: create index: %v", err))
		}
	}
	triggers := sqliteAuditTriggers
	if l.postgres {
		triggers = postgresAuditTriggers
	}
	for _, trg := range triggers {
		if _, err := tx.ExecContext(ctx, trg); err != nil {
			return errs.FailureError(fmt.Sprintf("audit: install append-only trigger: %v", err))
		}
	}
	if err := tx.Commit(); err != nil {
		return errs.FailureError(fmt.Sprintf("audit: migrate: %v", err))
	}
	return nil
}

func (l *SQLAuditLedger) columns(ctx context.Context, tx *sql.Tx) (map[string]bool, error) {
	q := `SELECT name FROM pragma_table_info('auth_audit_events')`
	if l.postgres {
		q = `SELECT column_name FROM information_schema.columns
WHERE table_name = 'auth_audit_events' AND table_schema = current_schema()`
	}
	rows, err := tx.QueryContext(ctx, q)
	if err != nil {
		return nil, errs.FailureError(fmt.Sprintf("audit: inspect table: %v", err))
	}
	defer func() { _ = rows.Close() }()
	have := map[string]bool{}
	for rows.Next() {
		var name string
		if err := rows.Scan(&name); err != nil {
			return nil, errs.FailureError(fmt.Sprintf("audit: inspect table: %v", err))
		}
		have[strings.ToLower(name)] = true
	}
	return have, rows.Err()
}

const sqlAuditColumns = "id, timestamp, actor_id, tenant_id, action, resource, target_id, status, ip_address, user_agent, metadata, source, provenance, seq, prev_hash, hash"

// Query searches audit entries matching the given filter, newest first.
func (l *SQLAuditLedger) Query(ctx context.Context, filter Filter) ([]*Event, error) {
	var conditions []string
	var args []any
	add := func(cond string, v any) {
		args = append(args, v)
		conditions = append(conditions, fmt.Sprintf(cond, l.dialect.Placeholder(len(args))))
	}
	if filter.TenantID != "" {
		add("tenant_id = %s", filter.TenantID)
	}
	if filter.ActorID != "" {
		add("actor_id = %s", filter.ActorID)
	}
	if filter.Action != "" {
		add("action = %s", filter.Action)
	}
	if !filter.Since.IsZero() {
		add("timestamp >= %s", filter.Since.UnixNano())
	}

	query := "SELECT " + sqlAuditColumns + " FROM " + sqlAuditTable
	if len(conditions) > 0 {
		query += " WHERE " + strings.Join(conditions, " AND ")
	}
	query += " ORDER BY timestamp DESC, seq DESC"
	if filter.Limit > 0 {
		query += fmt.Sprintf(" LIMIT %d", filter.Limit)
	}

	rows, err := l.db.QueryContext(ctx, query, args...)
	if err != nil {
		return nil, errs.FailureError(fmt.Sprintf("audit: query events: %v", err))
	}
	defer func() { _ = rows.Close() }()

	var results []*Event
	for rows.Next() {
		ev, _, _, err := scanEvent(rows)
		if err != nil {
			return nil, err
		}
		results = append(results, ev)
	}
	if err := rows.Err(); err != nil {
		return nil, errs.FailureError(fmt.Sprintf("audit: query events: %v", err))
	}
	return results, nil
}

// scanEvent reads one row in sqlAuditColumns order and also returns the
// stored metadata and provenance JSON the hash covers.
func scanEvent(rows *sql.Rows) (*Event, string, string, error) {
	var (
		ev                Event
		ts                int64
		metaRaw, provRaw  string
		seq               sql.NullInt64
		prevHash, hashStr string
	)
	if err := rows.Scan(&ev.ID, &ts, &ev.ActorID, &ev.TenantID, &ev.Action, &ev.Resource,
		&ev.TargetID, &ev.Status, &ev.IPAddress, &ev.UserAgent, &metaRaw, &ev.Source,
		&provRaw, &seq, &prevHash, &hashStr); err != nil {
		return nil, "", "", errs.FailureError(fmt.Sprintf("audit: scan event: %v", err))
	}
	ev.Timestamp = time.Unix(0, ts).UTC()
	if metaRaw != "" && metaRaw != "{}" {
		_ = json.Unmarshal([]byte(metaRaw), &ev.Metadata)
	}
	if provRaw != "" {
		var p Provenance
		if json.Unmarshal([]byte(provRaw), &p) == nil {
			ev.Provenance = &p
		}
	}
	ev.Seq = seq.Int64
	ev.PrevHash = prevHash
	ev.Hash = hashStr
	return &ev, metaRaw, provRaw, nil
}

var _ ChainedLedger = (*SQLAuditLedger)(nil)
