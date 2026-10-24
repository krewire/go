package identity

import (
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/base64"
	"fmt"
	"strconv"
	"strings"

	"github.com/krewire/krewire/packages/errs"
	"golang.org/x/crypto/pbkdf2"
)

const (
	defaultIterations = 600000 // OWASP recommended for PBKDF2-HMAC-SHA256
	saltLength        = 16
	keyLength         = 32
)

// HashPassword hashes a plain-text password with a cryptographically secure salt.
func HashPassword(password string) (string, error) {
	if len(password) < 8 {
		return "", errs.UsageError("identity: password must be at least 8 characters long")
	}

	salt := make([]byte, saltLength)
	if _, err := rand.Read(salt); err != nil {
		return "", errs.FailureError(fmt.Sprintf("identity: generate salt: %v", err))
	}

	hash := pbkdf2.Key([]byte(password), salt, defaultIterations, keyLength, sha256.New)

	saltB64 := base64.RawStdEncoding.EncodeToString(salt)
	hashB64 := base64.RawStdEncoding.EncodeToString(hash)

	return fmt.Sprintf("$pbkdf2-sha256$i=%d$%s$%s", defaultIterations, saltB64, hashB64), nil
}

// VerifyPassword checks if a plain-text password matches the stored hash format.
func VerifyPassword(password, storedHash string) (bool, error) {
	parts := strings.Split(storedHash, "$")
	// Expected parts: ["", "pbkdf2-sha256", "i=600000", "salt", "hash"]
	if len(parts) != 5 || parts[1] != "pbkdf2-sha256" {
		return false, errs.UsageError("identity: invalid password hash format")
	}

	iterStr := strings.TrimPrefix(parts[2], "i=")
	iterations, err := strconv.Atoi(iterStr)
	if err != nil || iterations <= 0 {
		return false, errs.UsageError("identity: invalid iterations in hash")
	}

	salt, err := base64.RawStdEncoding.DecodeString(parts[3])
	if err != nil {
		return false, errs.UsageError("identity: invalid salt encoding")
	}

	expectedHash, err := base64.RawStdEncoding.DecodeString(parts[4])
	if err != nil {
		return false, errs.UsageError("identity: invalid hash encoding")
	}

	computed := pbkdf2.Key([]byte(password), salt, iterations, len(expectedHash), sha256.New)

	// Constant-time comparison to prevent timing attacks
	if subtle.ConstantTimeCompare(computed, expectedHash) == 1 {
		return true, nil
	}
	return false, nil
}
