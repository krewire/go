package identity

import (
	"context"
	"crypto/rand"
	"database/sql"
	"encoding/hex"
	"errors"
	"fmt"
	"time"

	"github.com/krewire/krewire/pkg/errs"
	"github.com/krewire/krewire/pkg/orm"
)

const sqlResetTokensTable = "auth_password_reset_tokens"

// sqlEmailVerificationTable holds e-mail verification tokens; it has the
// same shape as the password reset table.
const sqlEmailVerificationTable = "auth_email_verification_tokens"

// sqlOneTimeTokensDDL is the schema shared by the one-time token tables;
// %s is the table name.
const sqlOneTimeTokensDDL = `CREATE TABLE IF NOT EXISTS %s (
  token_hash TEXT PRIMARY KEY,
  user_id    TEXT NOT NULL,
  email      TEXT NOT NULL,
  expires_at BIGINT NOT NULL,
  created_at BIGINT NOT NULL,
  used       BOOLEAN NOT NULL DEFAULT FALSE
)`

// sqlOneTimeTokenIndexes maps each one-time token table to its user index.
var sqlOneTimeTokenIndexes = map[string]string{
	sqlResetTokensTable:       `CREATE INDEX IF NOT EXISTS auth_reset_user_id_idx ON auth_password_reset_tokens (user_id)`,
	sqlEmailVerificationTable: `CREATE INDEX IF NOT EXISTS auth_email_verify_user_id_idx ON auth_email_verification_tokens (user_id)`,
}

// SQLResetTokenStore implements ResetTokenStore on PostgreSQL or SQLite.
// The same type backs e-mail verification tokens (see
// NewSQLEmailVerificationStore) in a table of its own. Tokens are
// single-use: ConsumeToken flips used with one conditional UPDATE that
// also rejects expired rows, so concurrent consumers on any number of
// replicas succeed at most once.
type SQLResetTokenStore struct {
	db      *sql.DB
	dialect orm.Dialect
	table   string
	now     func() time.Time
}

// NewSQLResetTokenStore wraps db as a persistent password reset token store.
func NewSQLResetTokenStore(db *sql.DB, driver string) (*SQLResetTokenStore, error) {
	if db == nil {
		return nil, errs.UsageError("identity: SQL reset token store requires a database handle")
	}
	dialect, err := newSQLDialect(driver)
	if err != nil {
		return nil, err
	}
	return &SQLResetTokenStore{db: db, dialect: dialect, table: sqlResetTokensTable, now: time.Now}, nil
}

// NewSQLEmailVerificationStore wraps db as a persistent e-mail verification
// token store (table auth_email_verification_tokens), with the same
// single-use, expiry and supersede semantics as password reset tokens.
func NewSQLEmailVerificationStore(db *sql.DB, driver string) (*SQLResetTokenStore, error) {
	s, err := NewSQLResetTokenStore(db, driver)
	if err != nil {
		return nil, err
	}
	s.table = sqlEmailVerificationTable
	return s, nil
}

// SetClock replaces the store's time source; tests use it to expire tokens.
func (s *SQLResetTokenStore) SetClock(now func() time.Time) { s.now = now }

// Migrate creates the token table and its index.
func (s *SQLResetTokenStore) Migrate(ctx context.Context) error {
	if _, err := s.db.ExecContext(ctx, fmt.Sprintf(sqlOneTimeTokensDDL, s.table)); err != nil {
		return translateSQLError("migrate one-time token table", err)
	}
	if idx := sqlOneTimeTokenIndexes[s.table]; idx != "" {
		if _, err := s.db.ExecContext(ctx, idx); err != nil {
			return translateSQLError("create one-time token index", err)
		}
	}
	return nil
}

// CreateToken generates a secure random reset token, stores its hash, and invalidates older unused tokens.
func (s *SQLResetTokenStore) CreateToken(ctx context.Context, userID, email string, ttl time.Duration) (string, error) {
	if ttl <= 0 {
		ttl = 15 * time.Minute
	}

	b := make([]byte, 32)
	if _, err := rand.Read(b); err != nil {
		return "", errs.FailureError(fmt.Sprintf("identity: generate reset token: %v", err))
	}
	rawToken := hex.EncodeToString(b)
	hashed := hashToken(rawToken)

	now := s.now().UTC()
	expiresAt := now.Add(ttl)

	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return "", translateSQLError("begin reset token tx", err)
	}
	defer func() { _ = tx.Rollback() }()

	// Invalidate any older unused tokens for this user
	invalidateQuery := fmt.Sprintf(`UPDATE %s SET used = true WHERE user_id = %s AND used = false`,
		s.table, s.dialect.Placeholder(1))
	if _, err := tx.ExecContext(ctx, invalidateQuery, userID); err != nil {
		return "", translateSQLError("invalidate older reset tokens", err)
	}

	insertQuery := fmt.Sprintf(`INSERT INTO %s
  (token_hash, user_id, email, expires_at, created_at, used)
  VALUES (%s)`, s.table, placeholderList(s.dialect, 1, 6))

	_, err = tx.ExecContext(ctx, insertQuery, hashed, userID, email, expiresAt.UnixNano(), now.UnixNano(), false)
	if err != nil {
		return "", translateSQLError("insert reset token", err)
	}

	if err := tx.Commit(); err != nil {
		return "", translateSQLError("commit reset token tx", err)
	}

	return rawToken, nil
}

// VerifyToken verifies that the raw token exists, has not expired, and has not been used.
func (s *SQLResetTokenStore) VerifyToken(ctx context.Context, rawToken string) (*ResetToken, error) {
	hashed := hashToken(rawToken)
	query := fmt.Sprintf(`SELECT token_hash, user_id, email, expires_at, used
  FROM %s WHERE token_hash = %s`, s.table, s.dialect.Placeholder(1))

	var (
		tokHash, userID, email string
		expiresAtNanos         int64
		used                   bool
	)
	err := s.db.QueryRowContext(ctx, query, hashed).Scan(&tokHash, &userID, &email, &expiresAtNanos, &used)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, ErrResetTokenInvalid
	}
	if err != nil {
		return nil, translateSQLError("verify reset token", err)
	}

	expiresAt := time.Unix(0, expiresAtNanos).UTC()
	if !s.now().UTC().Before(expiresAt) {
		return nil, ErrResetTokenInvalid
	}
	if used {
		return nil, ErrResetTokenUsed
	}

	return &ResetToken{
		TokenHash: tokHash,
		UserID:    userID,
		Email:     email,
		ExpiresAt: expiresAt,
		Used:      used,
	}, nil
}

// ConsumeToken atomically marks a reset token as used and returns its record.
func (s *SQLResetTokenStore) ConsumeToken(ctx context.Context, rawToken string) (*ResetToken, error) {
	tok, err := s.VerifyToken(ctx, rawToken)
	if err != nil {
		return nil, err
	}

	// The expiry is checked again inside the UPDATE so a token that expires
	// between VerifyToken and here is not consumed.
	query := fmt.Sprintf(`UPDATE %s SET used = true WHERE token_hash = %s AND used = false AND expires_at > %s`,
		s.table, s.dialect.Placeholder(1), s.dialect.Placeholder(2))
	res, err := s.db.ExecContext(ctx, query, tok.TokenHash, s.now().UTC().UnixNano())
	if err != nil {
		return nil, translateSQLError("consume reset token", err)
	}
	n, err := res.RowsAffected()
	if err != nil {
		return nil, translateSQLError("consume reset token", err)
	}
	if n == 0 {
		return nil, ErrResetTokenUsed
	}

	tok.Used = true
	return tok, nil
}

var _ ResetTokenStore = (*SQLResetTokenStore)(nil)
