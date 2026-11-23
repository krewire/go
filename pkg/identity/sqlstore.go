package identity

import (
	"context"
	"crypto/cipher"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/krewire/krewire/pkg/errs"
	"github.com/krewire/krewire/pkg/orm"
)

var (
	_ BackupCodeStore = (*SQLUserStore)(nil)
	_ TOTPReplayStore = (*SQLUserStore)(nil)
)

// SQL schema objects owned by the identity package.
const (
	sqlUsersTable    = "auth_users"
	sqlSessionsTable = "auth_sessions"
)

// Supported SQL drivers. PostgreSQL and SQLite are the only engines the
// identity schema targets; MySQL is intentionally rejected because its
// TEXT primary keys require a length prefix.
const (
	driverSQLite     = "sqlite"
	driverSQLite3    = "sqlite3"
	driverPostgres   = "postgres"
	driverPGX        = "pgx"
	driverPostgresQL = "postgresql"
)

const sqlUsersDDL = `CREATE TABLE IF NOT EXISTS auth_users (
  id            TEXT PRIMARY KEY,
  tenant_id     TEXT NOT NULL,
  email         TEXT NOT NULL,
  name          TEXT NOT NULL,
  password_hash TEXT NOT NULL,
  mfa_enabled   BOOLEAN NOT NULL DEFAULT FALSE,
  mfa_secret    TEXT NOT NULL DEFAULT '',
  roles         TEXT NOT NULL DEFAULT '[]',
  status        TEXT NOT NULL,
  created_at    BIGINT NOT NULL,
  UNIQUE(tenant_id, email)
)`

var sqlUserIndexes = []string{
	`CREATE INDEX IF NOT EXISTS auth_users_tenant_id_idx ON auth_users (tenant_id)`,
}

// sqlBackupCodesDDL holds MFA recovery codes as HashBackupCode digests.
const sqlBackupCodesDDL = `CREATE TABLE IF NOT EXISTS auth_mfa_backup_codes (
  user_id   TEXT NOT NULL,
  code_hash TEXT NOT NULL,
  PRIMARY KEY (user_id, code_hash)
)`

// sqlTOTPReplaysDDL holds consumed TOTP time steps per user to prevent replay within the validity window.
const sqlTOTPReplaysDDL = `CREATE TABLE IF NOT EXISTS auth_totp_consumed (
  user_id   TEXT NOT NULL,
  time_step BIGINT NOT NULL,
  used_at   BIGINT NOT NULL,
  PRIMARY KEY (user_id, time_step)
)`

var sqlTOTPReplayIndexes = []string{
	`CREATE INDEX IF NOT EXISTS auth_totp_consumed_used_at_idx ON auth_totp_consumed (used_at)`,
}

const sqlSessionsDDL = `CREATE TABLE IF NOT EXISTS auth_sessions (
  id         TEXT PRIMARY KEY,
  user_id    TEXT NOT NULL,
  tenant_id  TEXT NOT NULL,
  roles      TEXT NOT NULL DEFAULT '[]',
  expires_at BIGINT NOT NULL,
  ip_address TEXT NOT NULL DEFAULT '',
  user_agent TEXT NOT NULL DEFAULT ''
)`

var sqlSessionIndexes = []string{
	`CREATE INDEX IF NOT EXISTS auth_sessions_user_id_idx ON auth_sessions (user_id)`,
	`CREATE INDEX IF NOT EXISTS auth_sessions_tenant_id_idx ON auth_sessions (tenant_id)`,
	`CREATE INDEX IF NOT EXISTS auth_sessions_expires_at_idx ON auth_sessions (expires_at)`,
}

// newSQLDialect resolves the dialect for a supported database/sql driver name.
func newSQLDialect(driver string) (orm.Dialect, error) {
	switch strings.ToLower(strings.TrimSpace(driver)) {
	case driverSQLite, driverSQLite3:
		return &orm.SQLiteDialect{}, nil
	case driverPostgres, driverPostgresQL, driverPGX:
		return &orm.PostgresDialect{}, nil
	default:
		return nil, errs.UsageError(fmt.Sprintf(
			"identity: unsupported SQL driver %q (supported: sqlite, sqlite3, postgres, postgresql, pgx)", driver))
	}
}

// ----------------------------------------------------------------------------
// SQLUserStore
// ----------------------------------------------------------------------------

// SQLUserStore implements UserStore on a PostgreSQL or SQLite database.
type SQLUserStore struct {
	db      *sql.DB
	dialect orm.Dialect
	// secretAEAD, when set by SetSecretKey, seals mfa_secret at rest.
	secretAEAD cipher.AEAD
}

// NewSQLUserStore wraps db as a persistent user store. driver must name the
// registered database/sql driver backing db.
func NewSQLUserStore(db *sql.DB, driver string) (*SQLUserStore, error) {
	if db == nil {
		return nil, errs.UsageError("identity: SQL user store requires a database handle")
	}
	dialect, err := newSQLDialect(driver)
	if err != nil {
		return nil, err
	}
	return &SQLUserStore{db: db, dialect: dialect}, nil
}

// Migrate creates the users table when it does not exist. It is idempotent.
func (s *SQLUserStore) Migrate(ctx context.Context) error {
	if _, err := s.db.ExecContext(ctx, sqlUsersDDL); err != nil {
		return errs.FailureError(fmt.Sprintf("identity: failed to migrate users table: %v", err))
	}
	for _, idx := range sqlUserIndexes {
		if _, err := s.db.ExecContext(ctx, idx); err != nil {
			return errs.FailureError(fmt.Sprintf("identity: failed to migrate users index: %v", err))
		}
	}
	if _, err := s.db.ExecContext(ctx, sqlBackupCodesDDL); err != nil {
		return errs.FailureError(fmt.Sprintf("identity: failed to migrate backup codes table: %v", err))
	}
	if _, err := s.db.ExecContext(ctx, sqlTOTPReplaysDDL); err != nil {
		return errs.FailureError(fmt.Sprintf("identity: failed to migrate totp consumed table: %v", err))
	}
	for _, idx := range sqlTOTPReplayIndexes {
		if _, err := s.db.ExecContext(ctx, idx); err != nil {
			return errs.FailureError(fmt.Sprintf("identity: failed to migrate totp consumed index: %v", err))
		}
	}
	return nil
}

// SetBackupCodes implements BackupCodeStore.
func (s *SQLUserStore) SetBackupCodes(ctx context.Context, userID string, hashes []string) error {
	if _, err := s.GetUserByID(ctx, userID); err != nil {
		return err
	}
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return translateSQLError("store backup codes", err)
	}
	defer func() { _ = tx.Rollback() }()
	if _, err := tx.ExecContext(ctx, fmt.Sprintf("DELETE FROM auth_mfa_backup_codes WHERE user_id = %s", s.dialect.Placeholder(1)), userID); err != nil {
		return translateSQLError("store backup codes", err)
	}
	insert := fmt.Sprintf("INSERT INTO auth_mfa_backup_codes (user_id, code_hash) VALUES (%s, %s)", s.dialect.Placeholder(1), s.dialect.Placeholder(2))
	for _, h := range hashes {
		if _, err := tx.ExecContext(ctx, insert, userID, h); err != nil {
			return translateSQLError("store backup codes", err)
		}
	}
	if err := tx.Commit(); err != nil {
		return translateSQLError("store backup codes", err)
	}
	return nil
}

// ConsumeBackupCode implements BackupCodeStore. The DELETE is the single
// atomic check-and-use step, so concurrent attempts cannot reuse a code.
func (s *SQLUserStore) ConsumeBackupCode(ctx context.Context, userID, code string) (bool, error) {
	res, err := s.db.ExecContext(ctx,
		fmt.Sprintf("DELETE FROM auth_mfa_backup_codes WHERE user_id = %s AND code_hash = %s", s.dialect.Placeholder(1), s.dialect.Placeholder(2)),
		userID, HashBackupCode(code))
	if err != nil {
		return false, translateSQLError("consume backup code", err)
	}
	n, err := res.RowsAffected()
	if err != nil {
		return false, translateSQLError("consume backup code", err)
	}
	return n == 1, nil
}

// ConsumeTOTPStep implements TOTPReplayStore. The INSERT into auth_totp_consumed
// is the single atomic check-and-record step. If the (user_id, time_step) pair already
// exists, a unique constraint violation occurs and false is returned without error.
func (s *SQLUserStore) ConsumeTOTPStep(ctx context.Context, userID string, step uint64) (bool, error) {
	if _, err := s.GetUserByID(ctx, userID); err != nil {
		return false, err
	}
	query := fmt.Sprintf(
		"INSERT INTO auth_totp_consumed (user_id, time_step, used_at) VALUES (%s, %s, %s)",
		s.dialect.Placeholder(1), s.dialect.Placeholder(2), s.dialect.Placeholder(3),
	)
	now := time.Now().Unix()
	_, err := s.db.ExecContext(ctx, query, userID, int64(step), now)
	if err != nil {
		if isUniqueViolation(err) {
			return false, nil
		}
		return false, translateSQLError("consume totp step", err)
	}
	return true, nil
}

func (s *SQLUserStore) CreateUser(ctx context.Context, user *User) error {
	if user == nil {
		return errs.UsageError("identity: user is required")
	}

	normEmail := strings.ToLower(strings.TrimSpace(user.Email))
	if normEmail == "" {
		return errs.UsageError("identity: user email is required")
	}

	if user.ID == "" {
		user.ID = "usr_" + NewSessionID()[:16]
	}
	if user.Status == "" {
		user.Status = "active"
	}
	if user.CreatedAt.IsZero() {
		user.CreatedAt = time.Now().UTC()
	}
	user.Email = normEmail

	roles, err := marshalRoles(user.Roles)
	if err != nil {
		return err
	}
	mfaSecret, err := s.sealSecret(user.ID, user.MFASecret)
	if err != nil {
		return err
	}

	var existingID string
	var checkQuery string
	var checkArgs []any
	if user.TenantID != "" {
		checkQuery = fmt.Sprintf("SELECT id FROM %s WHERE tenant_id = %s AND email = %s", sqlUsersTable, s.dialect.Placeholder(1), s.dialect.Placeholder(2))
		checkArgs = []any{user.TenantID, normEmail}
	} else {
		checkQuery = fmt.Sprintf("SELECT id FROM %s WHERE email = %s", sqlUsersTable, s.dialect.Placeholder(1))
		checkArgs = []any{normEmail}
	}
	if err := s.db.QueryRowContext(ctx, checkQuery, checkArgs...).Scan(&existingID); err == nil {
		return ErrUserAlreadyExists
	} else if !errors.Is(err, sql.ErrNoRows) {
		return translateSQLError("look up user", err)
	}

	query := fmt.Sprintf(`INSERT INTO %s
  (id, tenant_id, email, name, password_hash, mfa_enabled, mfa_secret, roles, status, created_at)
  VALUES (%s)`, sqlUsersTable, placeholderList(s.dialect, 1, 10))

	_, err = s.db.ExecContext(ctx, query,
		user.ID, user.TenantID, user.Email, user.Name, user.PasswordHash,
		user.MFAEnabled, mfaSecret, roles, user.Status, user.CreatedAt.UnixNano(),
	)
	if err != nil {
		if isUniqueViolation(err) {
			return ErrUserAlreadyExists
		}
		return translateSQLError("create user", err)
	}
	return nil
}

func (s *SQLUserStore) GetUserByID(ctx context.Context, id string) (*User, error) {
	return s.getUser(ctx, "id", id)
}

func (s *SQLUserStore) GetUserByEmail(ctx context.Context, email string) (*User, error) {
	return s.getUser(ctx, "email", strings.ToLower(strings.TrimSpace(email)))
}

// GetUserByTenantAndEmail resolves a user by scoped tenant ID and email address.
func (s *SQLUserStore) GetUserByTenantAndEmail(ctx context.Context, tenantID, email string) (*User, error) {
	normEmail := strings.ToLower(strings.TrimSpace(email))
	query := fmt.Sprintf(`SELECT id, tenant_id, email, name, password_hash, mfa_enabled, mfa_secret, roles, status, created_at
  FROM %s WHERE tenant_id = %s AND email = %s`, sqlUsersTable, s.dialect.Placeholder(1), s.dialect.Placeholder(2))

	user, err := s.scanUser(s.db.QueryRowContext(ctx, query, tenantID, normEmail))
	if errors.Is(err, sql.ErrNoRows) {
		return nil, ErrUserNotFound
	}
	if err != nil {
		return nil, translateSQLError("load tenant user", err)
	}
	return user, nil
}

func (s *SQLUserStore) getUser(ctx context.Context, column, value string) (*User, error) {
	query := fmt.Sprintf(`SELECT id, tenant_id, email, name, password_hash, mfa_enabled, mfa_secret, roles, status, created_at
  FROM %s WHERE %s = %s`, sqlUsersTable, column, s.dialect.Placeholder(1))

	user, err := s.scanUser(s.db.QueryRowContext(ctx, query, value))
	if errors.Is(err, sql.ErrNoRows) {
		return nil, ErrUserNotFound
	}
	if err != nil {
		return nil, translateSQLError("load user", err)
	}
	return user, nil
}

func (s *SQLUserStore) UpdateUser(ctx context.Context, user *User) error {
	if user == nil {
		return errs.UsageError("identity: user is required")
	}

	normEmail := strings.ToLower(strings.TrimSpace(user.Email))
	if normEmail != "" {
		var otherID string
		var checkQuery string
		var checkArgs []any
		if user.TenantID != "" {
			checkQuery = fmt.Sprintf("SELECT id FROM %s WHERE tenant_id = %s AND email = %s", sqlUsersTable, s.dialect.Placeholder(1), s.dialect.Placeholder(2))
			checkArgs = []any{user.TenantID, normEmail}
		} else {
			checkQuery = fmt.Sprintf("SELECT id FROM %s WHERE email = %s", sqlUsersTable, s.dialect.Placeholder(1))
			checkArgs = []any{normEmail}
		}
		err := s.db.QueryRowContext(ctx, checkQuery, checkArgs...).Scan(&otherID)
		switch {
		case err == nil && otherID != user.ID:
			return ErrUserAlreadyExists
		case err != nil && !errors.Is(err, sql.ErrNoRows):
			return translateSQLError("look up user", err)
		}
		user.Email = normEmail
	}

	roles, err := marshalRoles(user.Roles)
	if err != nil {
		return err
	}
	mfaSecret, err := s.sealSecret(user.ID, user.MFASecret)
	if err != nil {
		return err
	}

	query := fmt.Sprintf(`UPDATE %s SET
    tenant_id = %s, email = %s, name = %s, password_hash = %s,
    mfa_enabled = %s, mfa_secret = %s, roles = %s, status = %s, created_at = %s
  WHERE id = %s`,
		sqlUsersTable,
		s.dialect.Placeholder(1), s.dialect.Placeholder(2), s.dialect.Placeholder(3),
		s.dialect.Placeholder(4), s.dialect.Placeholder(5), s.dialect.Placeholder(6),
		s.dialect.Placeholder(7), s.dialect.Placeholder(8), s.dialect.Placeholder(9),
		s.dialect.Placeholder(10),
	)

	res, err := s.db.ExecContext(ctx, query,
		user.TenantID, user.Email, user.Name, user.PasswordHash,
		user.MFAEnabled, mfaSecret, roles, user.Status, user.CreatedAt.UnixNano(),
		user.ID,
	)
	if err != nil {
		if isUniqueViolation(err) {
			return ErrUserAlreadyExists
		}
		return translateSQLError("update user", err)
	}

	affected, err := res.RowsAffected()
	if err != nil {
		return translateSQLError("update user", err)
	}
	if affected == 0 {
		return ErrUserNotFound
	}
	return nil
}

func (s *SQLUserStore) UpdatePassword(ctx context.Context, userID, newPasswordHash string) error {
	return s.execUserUpdate(ctx,
		fmt.Sprintf("UPDATE %s SET password_hash = %s WHERE id = %s",
			sqlUsersTable, s.dialect.Placeholder(1), s.dialect.Placeholder(2)),
		newPasswordHash, userID)
}

func (s *SQLUserStore) SetMFA(ctx context.Context, userID string, enabled bool, secret string) error {
	secret, err := s.sealSecret(userID, secret)
	if err != nil {
		return err
	}
	if err := s.execUserUpdate(ctx,
		fmt.Sprintf("UPDATE %s SET mfa_enabled = %s, mfa_secret = %s WHERE id = %s",
			sqlUsersTable, s.dialect.Placeholder(1), s.dialect.Placeholder(2), s.dialect.Placeholder(3)),
		enabled, secret, userID); err != nil {
		return err
	}
	// Reset any consumed TOTP time step history on MFA reconfiguration or disable
	_, _ = s.db.ExecContext(ctx, fmt.Sprintf("DELETE FROM auth_totp_consumed WHERE user_id = %s", s.dialect.Placeholder(1)), userID)
	return nil
}

func (s *SQLUserStore) execUserUpdate(ctx context.Context, query string, args ...interface{}) error {
	res, err := s.db.ExecContext(ctx, query, args...)
	if err != nil {
		return translateSQLError("update user", err)
	}
	affected, err := res.RowsAffected()
	if err != nil {
		return translateSQLError("update user", err)
	}
	if affected == 0 {
		return ErrUserNotFound
	}
	return nil
}

func (s *SQLUserStore) ListUsers(ctx context.Context, tenantID string, limit, offset int) ([]*User, error) {
	var query string
	var args []any
	argIndex := 1

	query = fmt.Sprintf("SELECT id, tenant_id, email, name, password_hash, mfa_enabled, mfa_secret, roles, status, created_at FROM %s", sqlUsersTable)
	if tenantID != "" {
		query += fmt.Sprintf(" WHERE tenant_id = %s", s.dialect.Placeholder(argIndex))
		args = append(args, tenantID)
		argIndex++
	}
	query += " ORDER BY created_at DESC, id ASC"

	if limit > 0 {
		query += fmt.Sprintf(" LIMIT %d", limit)
	}
	if offset > 0 {
		query += fmt.Sprintf(" OFFSET %d", offset)
	}

	rows, err := s.db.QueryContext(ctx, query, args...)
	if err != nil {
		return nil, translateSQLError("list users", err)
	}
	defer func() { _ = rows.Close() }()

	var users []*User
	for rows.Next() {
		u, err := s.scanUserScanner(rows)
		if err != nil {
			return nil, err
		}
		users = append(users, u)
	}
	if err := rows.Err(); err != nil {
		return nil, translateSQLError("list users", err)
	}
	return users, nil
}

func (s *SQLUserStore) DeleteUser(ctx context.Context, id string) error {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return translateSQLError("begin delete user tx", err)
	}
	defer func() { _ = tx.Rollback() }()

	_, _ = tx.ExecContext(ctx, fmt.Sprintf("DELETE FROM auth_mfa_backup_codes WHERE user_id = %s", s.dialect.Placeholder(1)), id)
	_, _ = tx.ExecContext(ctx, fmt.Sprintf("DELETE FROM auth_totp_consumed WHERE user_id = %s", s.dialect.Placeholder(1)), id)
	_, _ = tx.ExecContext(ctx, fmt.Sprintf("DELETE FROM auth_sessions WHERE user_id = %s", s.dialect.Placeholder(1)), id)
	_, _ = tx.ExecContext(ctx, fmt.Sprintf("DELETE FROM auth_personal_access_tokens WHERE user_id = %s", s.dialect.Placeholder(1)), id)
	_, _ = tx.ExecContext(ctx, fmt.Sprintf("DELETE FROM auth_password_reset_tokens WHERE user_id = %s", s.dialect.Placeholder(1)), id)
	_, _ = tx.ExecContext(ctx, fmt.Sprintf("DELETE FROM auth_email_verification_tokens WHERE user_id = %s", s.dialect.Placeholder(1)), id)

	query := fmt.Sprintf("DELETE FROM %s WHERE id = %s", sqlUsersTable, s.dialect.Placeholder(1))
	res, err := tx.ExecContext(ctx, query, id)
	if err != nil {
		return translateSQLError("delete user", err)
	}
	n, err := res.RowsAffected()
	if err != nil {
		return translateSQLError("delete user", err)
	}
	if n == 0 {
		return ErrUserNotFound
	}

	return tx.Commit()
}

func (s *SQLUserStore) CountUsers(ctx context.Context, tenantID string) (int, error) {
	var query string
	var args []any
	if tenantID != "" {
		query = fmt.Sprintf("SELECT COUNT(*) FROM %s WHERE tenant_id = %s", sqlUsersTable, s.dialect.Placeholder(1))
		args = []any{tenantID}
	} else {
		query = fmt.Sprintf("SELECT COUNT(*) FROM %s", sqlUsersTable)
	}
	var count int
	if err := s.db.QueryRowContext(ctx, query, args...).Scan(&count); err != nil {
		return 0, translateSQLError("count users", err)
	}
	return count, nil
}

type sqlScanner interface {
	Scan(dest ...interface{}) error
}

func (s *SQLUserStore) scanUserScanner(scanner sqlScanner) (*User, error) {
	var (
		user      User
		roles     string
		createdAt int64
	)
	if err := scanner.Scan(
		&user.ID, &user.TenantID, &user.Email, &user.Name, &user.PasswordHash,
		&user.MFAEnabled, &user.MFASecret, &roles, &user.Status, &createdAt,
	); err != nil {
		return nil, err
	}

	if err := json.Unmarshal([]byte(roles), &user.Roles); err != nil {
		return nil, errs.FailureError(fmt.Sprintf("identity: corrupt roles payload for user %s: %v", user.ID, err))
	}
	if createdAt != 0 {
		user.CreatedAt = time.Unix(0, createdAt).UTC()
	}
	secret, err := s.openSecret(user.ID, user.MFASecret)
	if err != nil {
		return nil, err
	}
	user.MFASecret = secret
	return &user, nil
}

func (s *SQLUserStore) scanUser(row *sql.Row) (*User, error) {
	return s.scanUserScanner(row)
}

// ----------------------------------------------------------------------------
// SQLSessionStore
// ----------------------------------------------------------------------------

// SQLSessionStore implements SessionStore on a PostgreSQL or SQLite database.
// Session identifiers are stored only as HashSessionID digests.
type SQLSessionStore struct {
	db      *sql.DB
	dialect orm.Dialect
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

func placeholderList(dialect orm.Dialect, start, count int) string {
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
