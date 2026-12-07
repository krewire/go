package compliance

import (
	"context"
	"crypto/aes"
	"crypto/cipher"
	"crypto/rand"
	"encoding/base64"
	"errors"
	"fmt"
	"io"
	"strings"
	"time"

	"github.com/krewire/services/auth/audit"
)

var (
	// ErrDataResidencyViolation is returned when data volume residency is outside Indonesian jurisdiction.
	ErrDataResidencyViolation = errors.New("compliance violation (UU PDP Pasal 56): data storage location must reside within Republic of Indonesia")
	// ErrInvalidCiphertext is returned when AES-GCM authentication fails or payload is corrupt.
	ErrInvalidCiphertext = errors.New("invalid or tampered ciphertext")
)

// AllowedIndonesianRegions lists valid Indonesian data residency zones per PP 71/2019 & UU PDP.
var AllowedIndonesianRegions = map[string]struct{}{
	"id":              {},
	"id-jkt":          {},
	"jakarta":         {},
	"indonesia":       {},
	"ap-southeast-3":  {}, // AWS Jakarta Region
	"asia-southeast2": {}, // Google Cloud Jakarta Region
}

// EnforceDataResidency validates that the data storage region conforms to UU PDP residency rules.
func EnforceDataResidency(region string) error {
	norm := strings.ToLower(strings.TrimSpace(region))
	if _, ok := AllowedIndonesianRegions[norm]; !ok {
		return fmt.Errorf("%w: region %q is outside Indonesia", ErrDataResidencyViolation, region)
	}
	return nil
}

// EncryptPII encrypts sensitive personal data using AES-256-GCM authenticated encryption.
func EncryptPII(plaintext string, key32Bytes []byte) (string, error) {
	if len(key32Bytes) != 32 {
		return "", fmt.Errorf("AES-256 requires exactly 32-byte encryption key")
	}

	block, err := aes.NewCipher(key32Bytes)
	if err != nil {
		return "", err
	}

	gcm, err := cipher.NewGCM(block)
	if err != nil {
		return "", err
	}

	nonce := make([]byte, gcm.NonceSize())
	if _, err := io.ReadFull(rand.Reader, nonce); err != nil {
		return "", err
	}

	ciphertext := gcm.Seal(nonce, nonce, []byte(plaintext), nil)
	return base64.StdEncoding.EncodeToString(ciphertext), nil
}

// DecryptPII decrypts and verifies ciphertext using AES-256-GCM authenticated encryption.
func DecryptPII(ciphertextB64 string, key32Bytes []byte) (string, error) {
	if len(key32Bytes) != 32 {
		return "", fmt.Errorf("AES-256 requires exactly 32-byte encryption key")
	}

	data, err := base64.StdEncoding.DecodeString(ciphertextB64)
	if err != nil {
		return "", fmt.Errorf("base64 decode: %w", err)
	}

	block, err := aes.NewCipher(key32Bytes)
	if err != nil {
		return "", err
	}

	gcm, err := cipher.NewGCM(block)
	if err != nil {
		return "", err
	}

	nonceSize := gcm.NonceSize()
	if len(data) < nonceSize {
		return "", ErrInvalidCiphertext
	}

	nonce, encryptedPayload := data[:nonceSize], data[nonceSize:]
	plaintext, err := gcm.Open(nil, nonce, encryptedPayload, nil)
	if err != nil {
		return "", ErrInvalidCiphertext
	}

	return string(plaintext), nil
}

// AuditDataSubjectAccess records an immutable audit log when a personal data subject is accessed per UU PDP.
func AuditDataSubjectAccess(ctx context.Context, ledger audit.Ledger, actorID, dataSubjectID, purpose string, allowed bool) error {
	if ledger == nil {
		return nil
	}

	status := "success"
	if !allowed {
		status = "denied"
	}

	event := &audit.Event{
		Action:    "pdp.data_access",
		Resource:  "personal_data",
		TargetID:  dataSubjectID,
		ActorID:   actorID,
		Status:    status,
		Timestamp: time.Now().UTC(),
		Metadata: map[string]any{
			"purpose":         purpose,
			"regulation":      "UU PDP No. 27/2022",
			"data_subject_id": dataSubjectID,
		},
	}

	return ledger.Record(ctx, event)
}
