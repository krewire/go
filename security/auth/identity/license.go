package identity

import (
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/hex"
	"fmt"
	"strings"
)

const licensePrefix = "krw_lic_"

// Canonical license tiers supported by KREWIRE_LICENSE_KEY.
const (
	TierFree       = "free"
	TierPro        = "pro"
	TierEnterprise = "enterprise"
	TierPlatform   = "platform"
)

// HashLicense derives an APP_KEY- and subject-bound SHA-256 digest for a
// unified KREWIRE_LICENSE_KEY. Only the returned hash should be persisted.
func HashLicense(subject, appKey, plaintext string) string {
	sub := strings.ToLower(strings.TrimSpace(subject))
	key := strings.TrimSpace(appKey)
	if key == "" {
		key = "default"
	}
	payload := "krewire-license:v1:" + sub + ":" + key + ":" + strings.TrimSpace(plaintext)
	sum := sha256.Sum256([]byte(payload))
	return hex.EncodeToString(sum[:])
}

// GenerateLicense creates a new random KREWIRE_LICENSE_KEY bound to subject
// and appKey, returning both the plaintext key and its SHA-256 hash.
func GenerateLicense(subject, appKey string) (plaintext, hash string, err error) {
	buf := make([]byte, 24)
	if _, err := rand.Read(buf); err != nil {
		return "", "", fmt.Errorf("generate license: %w", err)
	}
	plaintext = licensePrefix + hex.EncodeToString(buf)
	hash = HashLicense(subject, appKey, plaintext)
	return plaintext, hash, nil
}

// VerifyLicense checks in constant time whether plaintext matches expectedHash
// for the given subject and appKey.
func VerifyLicense(subject, appKey, plaintext, expectedHash string) bool {
	if strings.TrimSpace(plaintext) == "" || strings.TrimSpace(expectedHash) == "" {
		return false
	}
	actual := HashLicense(subject, appKey, plaintext)
	if len(actual) != len(expectedHash) {
		return false
	}
	return subtle.ConstantTimeCompare([]byte(actual), []byte(strings.ToLower(strings.TrimSpace(expectedHash)))) == 1
}
