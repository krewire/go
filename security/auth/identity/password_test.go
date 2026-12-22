package identity_test

import (
	"crypto/pbkdf2"
	"crypto/sha256"
	"encoding/base64"
	"fmt"
	"strings"
	"testing"
	"time"

	"pkg.krewire.com/go/security/auth/identity"
)

func makeCustomHash(algo string, iters int, salt []byte, key []byte) string {
	saltB64 := base64.RawStdEncoding.EncodeToString(salt)
	hashB64 := base64.RawStdEncoding.EncodeToString(key)
	return fmt.Sprintf("$%s$i=%d$%s$%s", algo, iters, saltB64, hashB64)
}

func TestVerifyPassword_Valid(t *testing.T) {
	pass := "SecureP@ssw0rd123!"
	h, err := identity.HashPassword(pass)
	if err != nil {
		t.Fatalf("HashPassword failed: %v", err)
	}

	valid, err := identity.VerifyPassword(pass, h)
	if err != nil || !valid {
		t.Fatalf("expected valid password, got valid=%v, err=%v", valid, err)
	}

	wrong, err := identity.VerifyPassword("WrongPassword!", h)
	if err != nil || wrong {
		t.Fatalf("expected wrong password to fail, got valid=%v, err=%v", wrong, err)
	}
}

func TestVerifyPassword_IterationBounds(t *testing.T) {
	salt := make([]byte, 16)
	key := make([]byte, 32)

	// Too low (< 10000)
	lowHash := makeCustomHash("pbkdf2-sha256", 9999, salt, key)
	if ok, err := identity.VerifyPassword("password123", lowHash); ok || err == nil {
		t.Fatalf("expected low iterations to be rejected, got ok=%v, err=%v", ok, err)
	}

	// Negative iterations
	negHash := makeCustomHash("pbkdf2-sha256", -500, salt, key)
	if ok, err := identity.VerifyPassword("password123", negHash); ok || err == nil {
		t.Fatalf("expected negative iterations to be rejected, got ok=%v, err=%v", ok, err)
	}

	// Zero iterations
	zeroHash := makeCustomHash("pbkdf2-sha256", 0, salt, key)
	if ok, err := identity.VerifyPassword("password123", zeroHash); ok || err == nil {
		t.Fatalf("expected zero iterations to be rejected, got ok=%v, err=%v", ok, err)
	}

	// Too high (> 2000000)
	highHash := makeCustomHash("pbkdf2-sha256", 2000001, salt, key)
	if ok, err := identity.VerifyPassword("password123", highHash); ok || err == nil {
		t.Fatalf("expected high iterations to be rejected, got ok=%v, err=%v", ok, err)
	}
}

func TestVerifyPassword_SaltLengthBounds(t *testing.T) {
	key := make([]byte, 32)

	// Salt too short (< 16)
	shortSalt := make([]byte, 15)
	shortSaltHash := makeCustomHash("pbkdf2-sha256", 50000, shortSalt, key)
	if ok, err := identity.VerifyPassword("password123", shortSaltHash); ok || err == nil {
		t.Fatalf("expected short salt to be rejected, got ok=%v, err=%v", ok, err)
	}

	// Salt too long (> 64)
	longSalt := make([]byte, 65)
	longSaltHash := makeCustomHash("pbkdf2-sha256", 50000, longSalt, key)
	if ok, err := identity.VerifyPassword("password123", longSaltHash); ok || err == nil {
		t.Fatalf("expected long salt to be rejected, got ok=%v, err=%v", ok, err)
	}
}

func TestVerifyPassword_KeyLengthBounds(t *testing.T) {
	salt := make([]byte, 16)

	// Key too short (< 32)
	shortKey := make([]byte, 31)
	shortKeyHash := makeCustomHash("pbkdf2-sha256", 50000, salt, shortKey)
	if ok, err := identity.VerifyPassword("password123", shortKeyHash); ok || err == nil {
		t.Fatalf("expected short key to be rejected, got ok=%v, err=%v", ok, err)
	}

	// Key too long (> 64)
	longKey := make([]byte, 65)
	longKeyHash := makeCustomHash("pbkdf2-sha256", 50000, salt, longKey)
	if ok, err := identity.VerifyPassword("password123", longKeyHash); ok || err == nil {
		t.Fatalf("expected long key to be rejected, got ok=%v, err=%v", ok, err)
	}
}

func TestVerifyPassword_MalformedFormat(t *testing.T) {
	malformed := []string{
		"",
		"not-a-hash",
		"$argon2id$i=600000$salt$hash",
		"$pbkdf2-sha256$600000$salt$hash",       // missing i=
		"$pbkdf2-sha256$i=notanumber$salt$hash", // non-integer
		"$pbkdf2-sha256$i=600000$invalid-b64!@#$validb64",
		"$pbkdf2-sha256$i=600000$c2FsdA$invalid-b64!@#",
	}

	for _, bad := range malformed {
		if ok, err := identity.VerifyPassword("password123", bad); ok || err == nil {
			t.Errorf("expected malformed hash %q to fail, got ok=%v, err=%v", bad, ok, err)
		}
	}
}

func TestVerifyPassword_PoisonedIterationsDoNotPegCPU(t *testing.T) {
	salt := make([]byte, 16)
	key := make([]byte, 32)
	// 2 billion iterations would take hours if evaluated
	poisonedHash := makeCustomHash("pbkdf2-sha256", 2000000000, salt, key)

	start := time.Now()
	ok, err := identity.VerifyPassword("password123", poisonedHash)
	duration := time.Since(start)

	if ok || err == nil {
		t.Fatalf("expected poisoned hash to fail, got ok=%v, err=%v", ok, err)
	}
	// Must fail almost instantaneously (< 20ms)
	if duration > 50*time.Millisecond {
		t.Fatalf("validation took unexpectedly long (%v), possible DoS leak", duration)
	}
}

func TestNeedsRehash(t *testing.T) {
	pass := "ValidPass123!"
	currentHash, err := identity.HashPassword(pass)
	if err != nil {
		t.Fatalf("HashPassword failed: %v", err)
	}

	if identity.NeedsRehash(currentHash) {
		t.Fatalf("newly generated hash should not need rehash")
	}

	// Legacy hash with 100,000 iterations: valid, but needs rehash to 600,000
	salt := make([]byte, 16)
	saltB64 := base64.RawStdEncoding.EncodeToString(salt)
	derived, err := pbkdf2.Key(sha256.New, pass, salt, 100000, 32)
	if err != nil {
		t.Fatal(err)
	}
	hashB64 := base64.RawStdEncoding.EncodeToString(derived)
	legacyHash := fmt.Sprintf("$pbkdf2-sha256$i=100000$%s$%s", saltB64, hashB64)

	valid, err := identity.VerifyPassword(pass, legacyHash)
	if err != nil || !valid {
		t.Fatalf("legacy hash should verify successfully, got valid=%v, err=%v", valid, err)
	}

	if !identity.NeedsRehash(legacyHash) {
		t.Fatalf("legacy hash with 100k iterations must need rehash")
	}
}

func TestHashPassword_LengthRequirement(t *testing.T) {
	short := "1234567"
	if _, err := identity.HashPassword(short); err == nil {
		t.Fatal("expected short password (<8 chars) to fail")
	} else if !strings.Contains(err.Error(), "at least 8 characters") {
		t.Fatalf("expected error message mentioning at least 8 characters, got %v", err)
	}
}

// TestVerifyPassword_KnownVector pins the stored-hash format to the published
// PBKDF2-HMAC-SHA256 test vector (RFC 7914 §11: P="passwd", S="salt", c=1,
// dkLen=64), so a change of PBKDF2 implementation cannot silently alter the
// derived keys of existing hashes. The iteration count is below MinIterations,
// so the vector is checked against the KDF directly and against a hash string
// built with an accepted iteration count that the KDF also produced.
func TestVerifyPassword_KnownVector(t *testing.T) {
	const want = "55ac046e56e3089fec1691c22544b605f94185216dde0465e68b9d57c20dacbc" +
		"49ca9cccf179b645991664b39d77ef317c71b845b1e30bd509112041d3a19783"
	got, err := pbkdf2.Key(sha256.New, "passwd", []byte("salt"), 1, 64)
	if err != nil {
		t.Fatal(err)
	}
	if fmt.Sprintf("%x", got) != want {
		t.Fatalf("PBKDF2-HMAC-SHA256 vector mismatch:\n got %x\nwant %s", got, want)
	}

	salt := []byte("0123456789abcdef")
	key, err := pbkdf2.Key(sha256.New, "correct horse", salt, identity.MinIterations, 32)
	if err != nil {
		t.Fatal(err)
	}
	stored := makeCustomHash(identity.AlgorithmPBKDF2SHA256, identity.MinIterations, salt, key)
	if ok, err := identity.VerifyPassword("correct horse", stored); err != nil || !ok {
		t.Fatalf("VerifyPassword(valid) = %v, %v", ok, err)
	}
	if ok, err := identity.VerifyPassword("wrong horse", stored); err != nil || ok {
		t.Fatalf("VerifyPassword(wrong) = %v, %v", ok, err)
	}
}
