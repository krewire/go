package audit

import (
	"context"
	"crypto/rand"
	"database/sql"
	"encoding/hex"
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

var sqlAuditIndexes = []string{
	`CREATE INDEX IF NOT EXISTS auth_audit_tenant_id_idx ON auth_audit_events (tenant_id)`,
	`CREATE INDEX IF NOT EXISTS auth_audit_actor_id_idx ON auth_audit_events (actor_id)`,
	`CREATE INDEX IF NOT EXISTS auth_audit_action_idx ON auth_audit_events (action)`,
	`CREATE INDEX IF NOT EXISTS auth_audit_timestamp_idx ON auth_audit_events (timestamp)`,
}

// SQLAuditLedger implements Ledger on PostgreSQL or SQLite.
type SQLAuditLedger struct {
	db      *sql.DB
	dialect orm.Dialect
}

// NewSQLAuditLedger wraps db as a persistent audit ledger.
func NewSQLAuditLedger(db *sql.DB, driver string) (*SQLAuditLedger, error) {
	if db == nil {
		return nil, errs.UsageError("audit: SQL audit ledger requires a database handle")
	}
	var dialect orm.Dialect
	switch strings.ToLower(strings.TrimSpace(driver)) {
	case "sqlite", "sqlite3":
		dialect = &orm.SQLiteDialect{}
	case "postgres", "postgresql", "pgx":
		dialect = &orm.PostgresDialect{}
	default:
		return nil, errs.UsageError(fmt.Sprintf("audit: unsupported SQL driver %q", driver))
	}
	return &SQLAuditLedger{db: db, dialect: dialect}, nil
}

// Migrate creates the audit events table and indexes.
func (l *SQLAuditLedger) Migrate(ctx context.Context) error {
	if _, err := l.db.ExecContext(ctx, sqlAuditDDL); err != nil {
		return errs.FailureError(fmt.Sprintf("audit: migrate table: %v", err))
	}
	for _, idx := range sqlAuditIndexes {
		if _, err := l.db.ExecContext(ctx, idx); err != nil {
			return errs.FailureError(fmt.Sprintf("audit: create index: %v", err))
		}
	}
	return nil
}

// Record inserts an immutable audit log entry.
func (l *SQLAuditLedger) Record(ctx context.Context, event *Event) error {
	if event == nil {
		return errs.UsageError("audit: event is required")
	}
	if event.ID == "" {
		b := make([]byte, 16)
		_, _ = rand.Read(b)
		event.ID = hex.EncodeToString(b)
	}
	if event.Timestamp.IsZero() {
		event.Timestamp = time.Now().UTC()
	}

	metaJSON := "{}"
	if len(event.Metadata) > 0 {
		b, err := json.Marshal(event.Metadata)
		if err == nil {
			metaJSON = string(b)
		}
	}

	query := fmt.Sprintf(`INSERT INTO %s
  (id, timestamp, actor_id, tenant_id, action, resource, target_id, status, ip_address, user_agent, metadata)
  VALUES (%s, %s, %s, %s, %s, %s, %s, %s, %s, %s, %s)`,
		sqlAuditTable,
		l.dialect.Placeholder(1), l.dialect.Placeholder(2), l.dialect.Placeholder(3),
		l.dialect.Placeholder(4), l.dialect.Placeholder(5), l.dialect.Placeholder(6),
		l.dialect.Placeholder(7), l.dialect.Placeholder(8), l.dialect.Placeholder(9),
		l.dialect.Placeholder(10), l.dialect.Placeholder(11),
	)

	_, err := l.db.ExecContext(ctx, query,
		event.ID, event.Timestamp.UnixNano(), event.ActorID, event.TenantID,
		event.Action, event.Resource, event.TargetID, event.Status,
		event.IPAddress, event.UserAgent, metaJSON,
	)
	if err != nil {
		return errs.FailureError(fmt.Sprintf("audit: record event: %v", err))
	}
	return nil
}

// Query searches audit entries matching the given filter.
func (l *SQLAuditLedger) Query(ctx context.Context, filter Filter) ([]*Event, error) {
	var conditions []string
	var args []any
	argIndex := 1

	if filter.TenantID != "" {
		conditions = append(conditions, fmt.Sprintf("tenant_id = %s", l.dialect.Placeholder(argIndex)))
		args = append(args, filter.TenantID)
		argIndex++
	}
	if filter.ActorID != "" {
		conditions = append(conditions, fmt.Sprintf("actor_id = %s", l.dialect.Placeholder(argIndex)))
		args = append(args, filter.ActorID)
		argIndex++
	}
	if filter.Action != "" {
		conditions = append(conditions, fmt.Sprintf("action = %s", l.dialect.Placeholder(argIndex)))
		args = append(args, filter.Action)
		argIndex++
	}
	if !filter.Since.IsZero() {
		conditions = append(conditions, fmt.Sprintf("timestamp >= %s", l.dialect.Placeholder(argIndex)))
		args = append(args, filter.Since.UnixNano())
		argIndex++
	}

	query := fmt.Sprintf("SELECT id, timestamp, actor_id, tenant_id, action, resource, target_id, status, ip_address, user_agent, metadata FROM %s", sqlAuditTable)
	if len(conditions) > 0 {
		query += " WHERE " + strings.Join(conditions, " AND ")
	}
	query += " ORDER BY timestamp DESC"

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
		var (
			id, actorID, tenantID, action, resource, targetID, status, ip, ua, metaRaw string
			timestampNanos                                                             int64
		)
		if err := rows.Scan(&id, &timestampNanos, &actorID, &tenantID, &action, &resource, &targetID, &status, &ip, &ua, &metaRaw); err != nil {
			return nil, errs.FailureError(fmt.Sprintf("audit: scan event: %v", err))
		}

		var meta map[string]interface{}
		if metaRaw != "" && metaRaw != "{}" {
			_ = json.Unmarshal([]byte(metaRaw), &meta)
		}

		results = append(results, &Event{
			ID:        id,
			Timestamp: time.Unix(0, timestampNanos).UTC(),
			ActorID:   actorID,
			TenantID:  tenantID,
			Action:    action,
			Resource:  resource,
			TargetID:  targetID,
			Status:    status,
			IPAddress: ip,
			UserAgent: ua,
			Metadata:  meta,
		})
	}
	if err := rows.Err(); err != nil {
		return nil, errs.FailureError(fmt.Sprintf("audit: query events: %v", err))
	}

	return results, nil
}

var _ Ledger = (*SQLAuditLedger)(nil)
