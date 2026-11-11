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

const sqlResetTokensDDL = `CREATE TABLE IF NOT EXISTS auth_password_reset_tokens (
  token_hash TEXT PRIMARY KEY,
  user_id    TEXT NOT NULL,
  email      TEXT NOT NULL,
  expires_at BIGINT NOT NULL,
  created_at BIGINT NOT NULL,
  used       BOOLEAN NOT NULL DEFAULT FALSE
)`

var sqlResetTokenIndexes = []string{
	`CREATE INDEX IF NOT EXISTS auth_reset_user_id_idx ON auth_password_reset_tokens (user_id)`,
}

// SQLResetTokenStore implements ResetTokenStore on PostgreSQL or SQLite.
type SQLResetTokenStore struct {
	db      *sql.DB
	dialect orm.Dialect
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
	return &SQLResetTokenStore{db: db, dialect: dialect}, nil
}

// Migrate creates the password reset tokens table and indexes.
func (s *SQLResetTokenStore) Migrate(ctx context.Context) error {
	if _, err := s.db.ExecContext(ctx, sqlResetTokensDDL); err != nil {
		return translateSQLError("migrate reset tokens table", err)
	}
	for _, idx := range sqlResetTokenIndexes {
		if _, err := s.db.ExecContext(ctx, idx); err != nil {
			return translateSQLError("create reset token index", err)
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

	now := time.Now().UTC()
	expiresAt := now.Add(ttl)

	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return "", translateSQLError("begin reset token tx", err)
	}
	defer func() { _ = tx.Rollback() }()

	// Invalidate any older unused tokens for this user
	invalidateQuery := fmt.Sprintf(`UPDATE %s SET used = true WHERE user_id = %s AND used = false`,
		sqlResetTokensTable, s.dialect.Placeholder(1))
	if _, err := tx.ExecContext(ctx, invalidateQuery, userID); err != nil {
		return "", translateSQLError("invalidate older reset tokens", err)
	}

	insertQuery := fmt.Sprintf(`INSERT INTO %s
  (token_hash, user_id, email, expires_at, created_at, used)
  VALUES (%s)`, sqlResetTokensTable, placeholderList(s.dialect, 1, 6))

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
  FROM %s WHERE token_hash = %s`, sqlResetTokensTable, s.dialect.Placeholder(1))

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
	if time.Now().UTC().After(expiresAt) {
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

	query := fmt.Sprintf(`UPDATE %s SET used = true WHERE token_hash = %s AND used = false`,
		sqlResetTokensTable, s.dialect.Placeholder(1))
	res, err := s.db.ExecContext(ctx, query, tok.TokenHash)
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
