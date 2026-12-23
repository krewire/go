package identity

import (
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/hex"
	"fmt"
	"strings"
)

const superAdminLicensePrefix = "krw_lic_"

// HashSuperAdminLicense derives a system- and email-bound SHA-256 digest for a
// permanent superadmin license key. Only the returned hash should be persisted.
func HashSuperAdminLicense(email, systemID, plaintext string) string {
	em := strings.ToLower(strings.TrimSpace(email))
	sys := strings.TrimSpace(systemID)
	if sys == "" {
		sys = "default"
	}
	payload := "krewire-superadmin-license:v1:" + em + ":" + sys + ":" + strings.TrimSpace(plaintext)
	sum := sha256.Sum256([]byte(payload))
	return hex.EncodeToString(sum[:])
}

// GeneratePermanentSuperAdminLicense creates a new random permanent license key
// for a single system's superadmin account along with its stored SHA-256 hash.
func GeneratePermanentSuperAdminLicense(email, systemID string) (plaintext, hash string, err error) {
	buf := make([]byte, 24)
	if _, err := rand.Read(buf); err != nil {
		return "", "", fmt.Errorf("generate superadmin license: %w", err)
	}
	plaintext = superAdminLicensePrefix + hex.EncodeToString(buf)
	hash = HashSuperAdminLicense(email, systemID, plaintext)
	return plaintext, hash, nil
}

// VerifySuperAdminLicense checks in constant time whether plaintext matches
// expectedHash for the given email and systemID.
func VerifySuperAdminLicense(email, systemID, plaintext, expectedHash string) bool {
	if strings.TrimSpace(plaintext) == "" || strings.TrimSpace(expectedHash) == "" {
		return false
	}
	actual := HashSuperAdminLicense(email, systemID, plaintext)
	if len(actual) != len(expectedHash) {
		return false
	}
	return subtle.ConstantTimeCompare([]byte(actual), []byte(strings.ToLower(strings.TrimSpace(expectedHash)))) == 1
}
