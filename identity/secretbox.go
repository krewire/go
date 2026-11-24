package identity

import (
	"context"
	"crypto/aes"
	"crypto/cipher"
	"crypto/rand"
	"encoding/base64"
	"fmt"
	"strings"

	"github.com/krewire/krewire/pkg/errs"
)

// encryptedSecretPrefix marks an mfa_secret value sealed with AES-256-GCM.
const encryptedSecretPrefix = "enc:v1:"

// SetSecretKey enables at-rest encryption of TOTP secrets with a 32-byte
// AES-256-GCM key. Secrets written afterwards are sealed (bound to the user
// ID); plaintext secrets written earlier stay readable until rewritten, see
// EncryptMFASecrets. Sealed secrets cannot be read without the key, and key
// rotation is not supported.
func (s *SQLUserStore) SetSecretKey(key []byte) error {
	if len(key) != 32 {
		return errs.UsageError("identity: MFA secret key must be 32 bytes")
	}
	block, err := aes.NewCipher(key)
	if err != nil {
		return errs.UsageError(fmt.Sprintf("identity: MFA secret key: %v", err))
	}
	aead, err := cipher.NewGCM(block)
	if err != nil {
		return errs.UsageError(fmt.Sprintf("identity: MFA secret key: %v", err))
	}
	s.secretAEAD = aead
	return nil
}

// EncryptMFASecrets seals every plaintext mfa_secret with the key set by
// SetSecretKey. It is idempotent and returns the number of rows rewritten.
func (s *SQLUserStore) EncryptMFASecrets(ctx context.Context) (int, error) {
	if s.secretAEAD == nil {
		return 0, errs.UsageError("identity: EncryptMFASecrets requires SetSecretKey")
	}
	query := fmt.Sprintf("SELECT id, mfa_secret FROM %s WHERE mfa_secret <> '' AND mfa_secret NOT LIKE %s",
		sqlUsersTable, s.dialect.Placeholder(1))
	rows, err := s.db.QueryContext(ctx, query, encryptedSecretPrefix+"%")
	if err != nil {
		return 0, translateSQLError("scan mfa secrets", err)
	}
	type pending struct{ id, secret string }
	var plain []pending
	for rows.Next() {
		var p pending
		if err := rows.Scan(&p.id, &p.secret); err != nil {
			_ = rows.Close()
			return 0, translateSQLError("scan mfa secrets", err)
		}
		plain = append(plain, p)
	}
	if err := rows.Close(); err != nil {
		return 0, translateSQLError("scan mfa secrets", err)
	}
	update := fmt.Sprintf("UPDATE %s SET mfa_secret = %s WHERE id = %s AND mfa_secret = %s",
		sqlUsersTable, s.dialect.Placeholder(1), s.dialect.Placeholder(2), s.dialect.Placeholder(3))
	for _, p := range plain {
		sealed, err := s.sealSecret(p.id, p.secret)
		if err != nil {
			return 0, err
		}
		if _, err := s.db.ExecContext(ctx, update, sealed, p.id, p.secret); err != nil {
			return 0, translateSQLError("encrypt mfa secret", err)
		}
	}
	return len(plain), nil
}

// sealSecret encrypts a TOTP secret for storage when a key is configured.
func (s *SQLUserStore) sealSecret(userID, secret string) (string, error) {
	if s.secretAEAD == nil || secret == "" || strings.HasPrefix(secret, encryptedSecretPrefix) {
		return secret, nil
	}
	nonce := make([]byte, s.secretAEAD.NonceSize())
	if _, err := rand.Read(nonce); err != nil {
		return "", errs.FailureError(fmt.Sprintf("identity: seal mfa secret: %v", err))
	}
	sealed := s.secretAEAD.Seal(nonce, nonce, []byte(secret), []byte(userID))
	return encryptedSecretPrefix + base64.StdEncoding.EncodeToString(sealed), nil
}

// openSecret decrypts a stored TOTP secret; plaintext values pass through.
func (s *SQLUserStore) openSecret(userID, stored string) (string, error) {
	if !strings.HasPrefix(stored, encryptedSecretPrefix) {
		return stored, nil
	}
	if s.secretAEAD == nil {
		return "", errs.FailureError("identity: mfa secret is encrypted but no secret key is configured")
	}
	raw, err := base64.StdEncoding.DecodeString(strings.TrimPrefix(stored, encryptedSecretPrefix))
	ns := s.secretAEAD.NonceSize()
	if err != nil || len(raw) < ns {
		return "", errs.FailureError("identity: corrupt encrypted mfa secret")
	}
	plain, err := s.secretAEAD.Open(nil, raw[:ns], raw[ns:], []byte(userID))
	if err != nil {
		return "", errs.FailureError("identity: cannot decrypt mfa secret (wrong key or tampered value)")
	}
	return string(plain), nil
}
