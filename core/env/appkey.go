package env

import (
	"crypto/hmac"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"os"
	"strings"

	"pkg.krewire.com/go/core/errors"
)

// ErrMissingAppKey is returned when APP_KEY is unset or empty.
var ErrMissingAppKey = errs.UsageError("APP_KEY is required (generate one with 'krew key generate')")

// AppKey returns the trimmed APP_KEY from the process environment.
func AppKey() string {
	return strings.TrimSpace(os.Getenv("APP_KEY"))
}

// RequireAppKey ensures APP_KEY is present in the environment and returns it.
func RequireAppKey() (string, error) {
	k := AppKey()
	if k == "" {
		return "", ErrMissingAppKey
	}
	return k, nil
}

// DecodeAppKey decodes an APP_KEY ("base64:..." or raw string) into key bytes.
func DecodeAppKey(appKey string) ([]byte, error) {
	s := strings.TrimSpace(appKey)
	if s == "" {
		return nil, ErrMissingAppKey
	}
	if strings.HasPrefix(s, "base64:") {
		raw := strings.TrimPrefix(s, "base64:")
		b, err := base64.StdEncoding.DecodeString(raw)
		if err != nil {
			b, err = base64.RawURLEncoding.DecodeString(raw)
		}
		if err != nil || len(b) == 0 {
			return nil, errs.UsageError("invalid base64 APP_KEY")
		}
		return b, nil
	}
	return []byte(s), nil
}

// DeriveAppSecret derives a domain-separated 256-bit key from APP_KEY using
// HMAC-SHA256 for application hashing, cookie signing, or encryption.
func DeriveAppSecret(appKey, purpose string) ([32]byte, error) {
	var out [32]byte
	keyBytes, err := DecodeAppKey(appKey)
	if err != nil {
		return out, err
	}
	mac := hmac.New(sha256.New, keyBytes)
	mac.Write([]byte("krewire-app-key:v1:" + strings.TrimSpace(purpose)))
	copy(out[:], mac.Sum(nil))
	return out, nil
}

// AppFingerprint returns a deterministic 16-hex-char public identity fingerprint
// derived from APP_KEY.
func AppFingerprint(appKey string) (string, error) {
	keyBytes, err := DecodeAppKey(appKey)
	if err != nil {
		return "", err
	}
	sum := sha256.Sum256(keyBytes)
	return hex.EncodeToString(sum[:8]), nil
}
