package identity

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"

	"pkg.krewire.com/go/core/errors"
	"pkg.krewire.com/go/data"
)

type SQLSessionStore struct {
	db      *sql.DB
	dialect data.Dialect
}

// NewSQLSessionStore wraps db as a persistent session store. driver must name
// the registered database/sql driver backing db.
func NewSQLSessionStore(db *sql.DB, driver string) (*SQLSessionStore, error) {
	if db == nil {
		return nil, errs.UsageError("identity: SQL session store requires a database handle")
	}
	dialect, err := newSQLDialect(driver)
	if err != nil {
		return nil, err
	}
	return &SQLSessionStore{db: db, dialect: dialect}, nil
}

// Migrate creates the sessions table and its indexes, and rewrites any
// session identifiers stored in plaintext by earlier versions to their
// HashSessionID form. It is idempotent.
func (s *SQLSessionStore) Migrate(ctx context.Context) error {
	if _, err := s.db.ExecContext(ctx, sqlSessionsDDL); err != nil {
		return errs.FailureError(fmt.Sprintf("identity: failed to migrate sessions table: %v", err))
	}
	for _, stmt := range sqlSessionIndexes {
		if _, err := s.db.ExecContext(ctx, stmt); err != nil {
			return errs.FailureError(fmt.Sprintf("identity: failed to migrate sessions index: %v", err))
		}
	}
	return s.hashLegacySessionIDs(ctx)
}

// hashLegacySessionIDs replaces plaintext session identifiers with digests.
// Sessions keep working: lookups hash the presented token.
func (s *SQLSessionStore) hashLegacySessionIDs(ctx context.Context) error {
	query := fmt.Sprintf("SELECT id FROM %s WHERE id NOT LIKE %s", sqlSessionsTable, s.dialect.Placeholder(1))
	rows, err := s.db.QueryContext(ctx, query, hashedSessionPrefix+"%")
	if err != nil {
		return translateSQLError("scan legacy sessions", err)
	}
	var legacy []string
	for rows.Next() {
		var id string
		if err := rows.Scan(&id); err != nil {
			_ = rows.Close()
			return translateSQLError("scan legacy sessions", err)
		}
		legacy = append(legacy, id)
	}
	if err := rows.Close(); err != nil {
		return translateSQLError("scan legacy sessions", err)
	}
	update := fmt.Sprintf("UPDATE %s SET id = %s WHERE id = %s", sqlSessionsTable, s.dialect.Placeholder(1), s.dialect.Placeholder(2))
	for _, id := range legacy {
		if isHashedSessionID(id) {
			continue
		}
		if _, err := s.db.ExecContext(ctx, update, HashSessionID(id), id); err != nil {
			return translateSQLError("hash legacy session id", err)
		}
	}
	return nil
}

func (s *SQLSessionStore) Create(ctx context.Context, session *Session) error {
	if session == nil {
		return errs.UsageError("identity: session is required")
	}
	if session.ID == "" {
		session.ID = NewSessionID()
	}

	roles, err := marshalRoles(session.Roles)
	if err != nil {
		return err
	}

	query := fmt.Sprintf(`INSERT INTO %s (id, user_id, tenant_id, roles, expires_at, ip_address, user_agent)
  VALUES (%s)
  ON CONFLICT (id) DO UPDATE SET
    user_id = excluded.user_id,
    tenant_id = excluded.tenant_id,
    roles = excluded.roles,
    expires_at = excluded.expires_at,
    ip_address = excluded.ip_address,
    user_agent = excluded.user_agent`,
		sqlSessionsTable, placeholderList(s.dialect, 1, 7))

	if _, err := s.db.ExecContext(ctx, query,
		HashSessionID(session.ID), session.UserID, session.TenantID, roles,
		session.ExpiresAt.UnixNano(), session.IPAddress, session.UserAgent,
	); err != nil {
		return translateSQLError("create session", err)
	}
	return nil
}

func (s *SQLSessionStore) Get(ctx context.Context, sessionID string) (*Session, error) {
	query := fmt.Sprintf(`SELECT id, user_id, tenant_id, roles, expires_at, ip_address, user_agent
  FROM %s WHERE id = %s`, sqlSessionsTable, s.dialect.Placeholder(1))

	var (
		session   Session
		roles     string
		expiresAt int64
	)
	var storedID string
	err := s.db.QueryRowContext(ctx, query, HashSessionID(sessionID)).Scan(
		&storedID, &session.UserID, &session.TenantID, &roles,
		&expiresAt, &session.IPAddress, &session.UserAgent,
	)
	// Callers address the session by the token they hold, never the digest.
	session.ID = sessionID
	if errors.Is(err, sql.ErrNoRows) {
		return nil, errs.FailureError("identity: session not found or expired")
	}
	if err != nil {
		return nil, translateSQLError("load session", err)
	}

	if err := json.Unmarshal([]byte(roles), &session.Roles); err != nil {
		return nil, errs.FailureError(fmt.Sprintf("identity: corrupt roles payload for session %s: %v", storedID, err))
	}
	session.ExpiresAt = time.Unix(0, expiresAt).UTC()
	if session.IsExpired() {
		return nil, errs.FailureError("identity: session not found or expired")
	}
	return &session, nil
}

func (s *SQLSessionStore) Delete(ctx context.Context, sessionID string) error {
	query := fmt.Sprintf("DELETE FROM %s WHERE id = %s", sqlSessionsTable, s.dialect.Placeholder(1))
	if _, err := s.db.ExecContext(ctx, query, HashSessionID(sessionID)); err != nil {
		return translateSQLError("delete session", err)
	}
	return nil
}

func (s *SQLSessionStore) DeleteUserSessions(ctx context.Context, userID string) error {
	query := fmt.Sprintf("DELETE FROM %s WHERE user_id = %s", sqlSessionsTable, s.dialect.Placeholder(1))
	if _, err := s.db.ExecContext(ctx, query, userID); err != nil {
		return translateSQLError("delete user sessions", err)
	}
	return nil
}

// ----------------------------------------------------------------------------
// Schema migration
// ----------------------------------------------------------------------------

// MigrateSQL creates every identity table. It is idempotent and safe to run on
// every server boot.
func MigrateSQL(ctx context.Context, db *sql.DB, driver string) error {
	users, err := NewSQLUserStore(db, driver)
	if err != nil {
		return err
	}
	sessions, err := NewSQLSessionStore(db, driver)
	if err != nil {
		return err
	}
	tokens, err := NewSQLTokenStore(db, driver)
	if err != nil {
		return err
	}
	resets, err := NewSQLResetTokenStore(db, driver)
	if err != nil {
		return err
	}
	verifications, err := NewSQLEmailVerificationStore(db, driver)
	if err != nil {
		return err
	}
	if err := users.Migrate(ctx); err != nil {
		return err
	}
	if err := sessions.Migrate(ctx); err != nil {
		return err
	}
	if err := tokens.Migrate(ctx); err != nil {
		return err
	}
	if err := resets.Migrate(ctx); err != nil {
		return err
	}
	return verifications.Migrate(ctx)
}

// ----------------------------------------------------------------------------
// Helpers
// ----------------------------------------------------------------------------

var (
	_ BackupCodeStore = (*SQLUserStore)(nil)
	_ UserStore       = (*SQLUserStore)(nil)
	_ SessionStore    = (*SQLSessionStore)(nil)
)

func placeholderList(dialect data.Dialect, start, count int) string {
	parts := make([]string, count)
	for i := 0; i < count; i++ {
		parts[i] = dialect.Placeholder(start + i)
	}
	return strings.Join(parts, ", ")
}

func marshalRoles(roles []string) (string, error) {
	if roles == nil {
		return "[]", nil
	}
	payload, err := json.Marshal(roles)
	if err != nil {
		return "", errs.FailureError(fmt.Sprintf("identity: failed to encode roles: %v", err))
	}
	return string(payload), nil
}

func unmarshalRoles(raw string) ([]string, error) {
	if raw == "" || raw == "[]" {
		return []string{}, nil
	}
	var roles []string
	if err := json.Unmarshal([]byte(raw), &roles); err != nil {
		return nil, errs.FailureError(fmt.Sprintf("identity: failed to decode roles: %v", err))
	}
	if roles == nil {
		return []string{}, nil
	}
	return roles, nil
}

// isUniqueViolation reports whether err is a unique-constraint failure. Messages
// are matched because database/sql exposes no engine-neutral sentinel.
func isUniqueViolation(err error) bool {
	if err == nil {
		return false
	}
	msg := strings.ToLower(err.Error())
	return strings.Contains(msg, "unique constraint") ||
		strings.Contains(msg, "duplicate key") ||
		strings.Contains(msg, "sqlstate 23505")
}

func translateSQLError(action string, err error) error {
	if err == nil {
		return nil
	}
	return errs.FailureError(fmt.Sprintf("identity: failed to %s: %v", action, err))
}
