package identity

import (
	"crypto/pbkdf2"
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/base64"
	"fmt"
	"strconv"
	"strings"

	"pkg.krewire.com/go/core/errors"
)

const (
	// AlgorithmPBKDF2SHA256 is the algorithm identifier for PBKDF2-HMAC-SHA256 password hashes.
	AlgorithmPBKDF2SHA256 = "pbkdf2-sha256"

	// DefaultIterations is the default PBKDF2 iteration count (OWASP recommended baseline).
	DefaultIterations = 600000

	// MinIterations is the lower bound on acceptable PBKDF2 iterations.
	MinIterations = 10000

	// MaxIterations is the upper bound on acceptable PBKDF2 iterations to prevent CPU DoS.
	MaxIterations = 2000000

	// DefaultSaltLength is the standard salt length in bytes.
	DefaultSaltLength = 16

	// MinSaltLength is the minimum acceptable salt length in bytes.
	MinSaltLength = 16

	// MaxSaltLength is the maximum acceptable salt length in bytes.
	MaxSaltLength = 64

	// DefaultKeyLength is the standard derived key length in bytes (256 bits).
	DefaultKeyLength = 32

	// MinKeyLength is the minimum acceptable derived key length in bytes.
	MinKeyLength = 32

	// MaxKeyLength is the maximum acceptable derived key length in bytes.
	MaxKeyLength = 64

	// Backward-compatible internal aliases
	defaultIterations = DefaultIterations
	saltLength        = DefaultSaltLength
	keyLength         = DefaultKeyLength
)

// HashPassword hashes a plain-text password with a cryptographically secure salt.
func HashPassword(password string) (string, error) {
	if len(password) < 8 {
		return "", errs.UsageError("identity: password must be at least 8 characters long")
	}

	salt := make([]byte, DefaultSaltLength)
	if _, err := rand.Read(salt); err != nil {
		return "", errs.FailureError(fmt.Sprintf("identity: generate salt: %v", err))
	}

	hash, err := pbkdf2.Key(sha256.New, password, salt, DefaultIterations, DefaultKeyLength)
	if err != nil {
		return "", errs.FailureError(fmt.Sprintf("identity: derive key: %v", err))
	}

	saltB64 := base64.RawStdEncoding.EncodeToString(salt)
	hashB64 := base64.RawStdEncoding.EncodeToString(hash)

	return fmt.Sprintf("$%s$i=%d$%s$%s", AlgorithmPBKDF2SHA256, DefaultIterations, saltB64, hashB64), nil
}

// VerifyPassword checks if a plain-text password matches the stored hash format.
// It enforces bounds on iterations, salt length, and key length before calling PBKDF2
// to prevent denial of service and memory exhaustion from poisoned parameters.
func VerifyPassword(password, storedHash string) (bool, error) {
	parts := strings.Split(storedHash, "$")
	// Expected parts: ["", "pbkdf2-sha256", "i=600000", "salt", "hash"]
	if len(parts) != 5 || parts[1] != AlgorithmPBKDF2SHA256 {
		return false, errs.UsageError("identity: invalid password hash format")
	}

	if !strings.HasPrefix(parts[2], "i=") {
		return false, errs.UsageError("identity: invalid iterations in hash")
	}

	iterStr := strings.TrimPrefix(parts[2], "i=")
	iterations, err := strconv.Atoi(iterStr)
	if err != nil || iterations < MinIterations || iterations > MaxIterations {
		return false, errs.UsageError("identity: iterations out of supported bounds")
	}

	salt, err := base64.RawStdEncoding.DecodeString(parts[3])
	if err != nil || len(salt) < MinSaltLength || len(salt) > MaxSaltLength {
		return false, errs.UsageError("identity: invalid salt encoding or length")
	}

	expectedHash, err := base64.RawStdEncoding.DecodeString(parts[4])
	if err != nil || len(expectedHash) < MinKeyLength || len(expectedHash) > MaxKeyLength {
		return false, errs.UsageError("identity: invalid hash encoding or length")
	}

	computed, err := pbkdf2.Key(sha256.New, password, salt, iterations, len(expectedHash))
	if err != nil {
		return false, errs.FailureError(fmt.Sprintf("identity: derive key: %v", err))
	}

	// Constant-time comparison to prevent timing attacks
	if subtle.ConstantTimeCompare(computed, expectedHash) == 1 {
		return true, nil
	}
	return false, nil
}

// NeedsRehash reports whether storedHash was generated with outdated parameters
// (e.g. fewer iterations than DefaultIterations, different key length, or outdated algorithm).
func NeedsRehash(storedHash string) bool {
	parts := strings.Split(storedHash, "$")
	if len(parts) != 5 || parts[1] != AlgorithmPBKDF2SHA256 {
		return true
	}
	if !strings.HasPrefix(parts[2], "i=") {
		return true
	}
	iterations, err := strconv.Atoi(strings.TrimPrefix(parts[2], "i="))
	if err != nil || iterations < DefaultIterations {
		return true
	}
	salt, err := base64.RawStdEncoding.DecodeString(parts[3])
	if err != nil || len(salt) != DefaultSaltLength {
		return true
	}
	expectedHash, err := base64.RawStdEncoding.DecodeString(parts[4])
	if err != nil || len(expectedHash) != DefaultKeyLength {
		return true
	}
	return false
}
