package identity

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"time"

	"github.com/krewire/krewire/pkg/errs"
	"github.com/krewire/krewire/pkg/orm"
)

const sqlTokensTable = "auth_personal_access_tokens"

const sqlTokensDDL = `CREATE TABLE IF NOT EXISTS auth_personal_access_tokens (
  id           TEXT PRIMARY KEY,
  token_hash   TEXT NOT NULL UNIQUE,
  prefix       TEXT NOT NULL,
  tenant_id    TEXT NOT NULL,
  user_id      TEXT NOT NULL,
  roles        TEXT NOT NULL DEFAULT '[]',
  expires_at   BIGINT NOT NULL,
  created_at   BIGINT NOT NULL,
  last_used_at BIGINT,
  revoked_at   BIGINT
)`

var sqlTokenIndexes = []string{
	`CREATE INDEX IF NOT EXISTS auth_pat_user_id_idx ON auth_personal_access_tokens (user_id)`,
	`CREATE INDEX IF NOT EXISTS auth_pat_tenant_id_idx ON auth_personal_access_tokens (tenant_id)`,
	`CREATE INDEX IF NOT EXISTS auth_pat_token_hash_idx ON auth_personal_access_tokens (token_hash)`,
}

// SQLTokenStore implements TokenStore on PostgreSQL or SQLite.
type SQLTokenStore struct {
	db      *sql.DB
	dialect orm.Dialect
}

// NewSQLTokenStore wraps db as a persistent personal access token store.
func NewSQLTokenStore(db *sql.DB, driver string) (*SQLTokenStore, error) {
	if db == nil {
		return nil, errs.UsageError("identity: SQL token store requires a database handle")
	}
	dialect, err := newSQLDialect(driver)
	if err != nil {
		return nil, err
	}
	return &SQLTokenStore{db: db, dialect: dialect}, nil
}

// Migrate creates the personal access tokens table and indexes.
func (s *SQLTokenStore) Migrate(ctx context.Context) error {
	if _, err := s.db.ExecContext(ctx, sqlTokensDDL); err != nil {
		return translateSQLError("migrate tokens table", err)
	}
	for _, idx := range sqlTokenIndexes {
		if _, err := s.db.ExecContext(ctx, idx); err != nil {
			return translateSQLError("create token index", err)
		}
	}
	return nil
}

// Create inserts a new personal access token record.
func (s *SQLTokenStore) Create(ctx context.Context, token *PersonalAccessToken) error {
	if token == nil {
		return errs.UsageError("identity: token is required")
	}
	if token.ID == "" {
		return errs.UsageError("identity: token ID is required")
	}
	if token.TokenHash == "" {
		return errs.UsageError("identity: token hash is required")
	}

	roles, err := marshalRoles(token.Roles)
	if err != nil {
		return err
	}

	var lastUsed, revoked sql.NullInt64
	if token.LastUsedAt != nil {
		lastUsed = sql.NullInt64{Int64: token.LastUsedAt.UnixNano(), Valid: true}
	}
	if token.RevokedAt != nil {
		revoked = sql.NullInt64{Int64: token.RevokedAt.UnixNano(), Valid: true}
	}

	query := fmt.Sprintf(`INSERT INTO %s
  (id, token_hash, prefix, tenant_id, user_id, roles, expires_at, created_at, last_used_at, revoked_at)
  VALUES (%s)`, sqlTokensTable, placeholderList(s.dialect, 1, 10))

	_, err = s.db.ExecContext(ctx, query,
		token.ID, token.TokenHash, token.Prefix, token.TenantID, token.UserID,
		roles, token.ExpiresAt.UnixNano(), token.CreatedAt.UnixNano(), lastUsed, revoked,
	)
	if err != nil {
		if isUniqueViolation(err) {
			return errs.FailureError("identity: token with this hash already exists")
		}
		return translateSQLError("create token", err)
	}
	return nil
}

// GetByHash retrieves a token by its cryptographic digest.
func (s *SQLTokenStore) GetByHash(ctx context.Context, tokenHash string) (*PersonalAccessToken, error) {
	query := fmt.Sprintf(`SELECT id, token_hash, prefix, tenant_id, user_id, roles, expires_at, created_at, last_used_at, revoked_at
  FROM %s WHERE token_hash = %s`, sqlTokensTable, s.dialect.Placeholder(1))

	row := s.db.QueryRowContext(ctx, query, tokenHash)
	return s.scanToken(row)
}

// ListByUser returns all tokens belonging to the given user ID.
func (s *SQLTokenStore) ListByUser(ctx context.Context, userID string) ([]*PersonalAccessToken, error) {
	query := fmt.Sprintf(`SELECT id, token_hash, prefix, tenant_id, user_id, roles, expires_at, created_at, last_used_at, revoked_at
  FROM %s WHERE user_id = %s ORDER BY created_at DESC, id ASC`, sqlTokensTable, s.dialect.Placeholder(1))

	rows, err := s.db.QueryContext(ctx, query, userID)
	if err != nil {
		return nil, translateSQLError("list user tokens", err)
	}
	defer func() { _ = rows.Close() }()

	var tokens []*PersonalAccessToken
	for rows.Next() {
		tok, err := s.scanToken(rows)
		if err != nil {
			return nil, err
		}
		tokens = append(tokens, tok)
	}
	if err := rows.Err(); err != nil {
		return nil, translateSQLError("list user tokens", err)
	}
	return tokens, nil
}

// Revoke marks a token as revoked by ID.
func (s *SQLTokenStore) Revoke(ctx context.Context, tokenID string) error {
	now := time.Now().UTC().UnixNano()
	query := fmt.Sprintf(`UPDATE %s SET revoked_at = %s WHERE id = %s AND revoked_at IS NULL`,
		sqlTokensTable, s.dialect.Placeholder(1), s.dialect.Placeholder(2))

	res, err := s.db.ExecContext(ctx, query, now, tokenID)
	if err != nil {
		return translateSQLError("revoke token", err)
	}
	n, err := res.RowsAffected()
	if err != nil {
		return translateSQLError("revoke token", err)
	}
	if n == 0 {
		// Check if it exists but is already revoked
		var existsID string
		checkQuery := fmt.Sprintf(`SELECT id FROM %s WHERE id = %s`, sqlTokensTable, s.dialect.Placeholder(1))
		if err := s.db.QueryRowContext(ctx, checkQuery, tokenID).Scan(&existsID); errors.Is(err, sql.ErrNoRows) {
			return ErrTokenNotFound
		}
		return nil
	}
	return nil
}

// UpdateLastUsed updates the last_used_at timestamp on a token.
func (s *SQLTokenStore) UpdateLastUsed(ctx context.Context, tokenID string, at time.Time) error {
	used := at.UTC().UnixNano()
	query := fmt.Sprintf(`UPDATE %s SET last_used_at = %s WHERE id = %s`,
		sqlTokensTable, s.dialect.Placeholder(1), s.dialect.Placeholder(2))

	res, err := s.db.ExecContext(ctx, query, used, tokenID)
	if err != nil {
		return translateSQLError("update token last used", err)
	}
	n, err := res.RowsAffected()
	if err != nil {
		return translateSQLError("update token last used", err)
	}
	if n == 0 {
		return ErrTokenNotFound
	}
	return nil
}

type rowScanner interface {
	Scan(dest ...interface{}) error
}

func (s *SQLTokenStore) scanToken(scanner rowScanner) (*PersonalAccessToken, error) {
	var (
		id, tokenHash, prefix, tenantID, userID, rolesRaw string
		expiresAtNanos, createdAtNanos                    int64
		lastUsedNanos, revokedNanos                       sql.NullInt64
	)

	err := scanner.Scan(
		&id, &tokenHash, &prefix, &tenantID, &userID, &rolesRaw,
		&expiresAtNanos, &createdAtNanos, &lastUsedNanos, &revokedNanos,
	)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, ErrTokenNotFound
	}
	if err != nil {
		return nil, translateSQLError("scan token", err)
	}

	roles, err := unmarshalRoles(rolesRaw)
	if err != nil {
		return nil, err
	}

	tok := &PersonalAccessToken{
		ID:        id,
		TokenHash: tokenHash,
		Prefix:    prefix,
		TenantID:  tenantID,
		UserID:    userID,
		Roles:     roles,
		ExpiresAt: time.Unix(0, expiresAtNanos).UTC(),
		CreatedAt: time.Unix(0, createdAtNanos).UTC(),
	}
	if lastUsedNanos.Valid {
		t := time.Unix(0, lastUsedNanos.Int64).UTC()
		tok.LastUsedAt = &t
	}
	if revokedNanos.Valid {
		t := time.Unix(0, revokedNanos.Int64).UTC()
		tok.RevokedAt = &t
	}

	return tok, nil
}

var _ TokenStore = (*SQLTokenStore)(nil)
