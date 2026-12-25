package identity

import (
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
	"time"

	"pkg.krewire.com/go/core/errors"
)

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
