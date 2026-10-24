package identity

import (
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha1"
	"crypto/sha256"
	"encoding/base32"
	"encoding/binary"
	"encoding/hex"
	"fmt"
	"net/url"
	"strconv"
	"strings"
	"time"

	"github.com/krewire/krewire/packages/errs"
)

const (
	totpPeriod = 30 // seconds
	totpDigits = 6
)

// GenerateTOTPSecret creates a new random 20-byte Base32-encoded secret.
func GenerateTOTPSecret() (string, error) {
	b := make([]byte, 20)
	if _, err := rand.Read(b); err != nil {
		return "", errs.FailureError(fmt.Sprintf("identity: generate totp secret: %v", err))
	}
	return base32.StdEncoding.WithPadding(base32.NoPadding).EncodeToString(b), nil
}

// GenerateCode computes the 6-digit TOTP code for a given timestamp.
func GenerateCode(secret string, t time.Time) (string, error) {
	cleanSecret := strings.ToUpper(strings.ReplaceAll(secret, " ", ""))
	key, err := base32.StdEncoding.WithPadding(base32.NoPadding).DecodeString(cleanSecret)
	if err != nil {
		return "", errs.UsageError("identity: invalid base32 secret")
	}

	counter := uint64(t.Unix() / totpPeriod)
	buf := make([]byte, 8)
	binary.BigEndian.PutUint64(buf, counter)

	mac := hmac.New(sha1.New, key)
	mac.Write(buf)
	h := mac.Sum(nil)

	// RFC 4226 Dynamic Truncation
	offset := h[len(h)-1] & 0x0f
	binaryCode := binary.BigEndian.Uint32(h[offset:offset+4]) & 0x7fffffff
	code := binaryCode % 1000000

	return fmt.Sprintf("%06d", code), nil
}

// VerifyCode validates a 6-digit TOTP code with time-drift tolerance window.
func VerifyCode(secret, code string, t time.Time, window int) bool {
	cleanCode := strings.TrimSpace(code)
	if len(cleanCode) != totpDigits {
		return false
	}

	for i := -window; i <= window; i++ {
		testTime := t.Add(time.Duration(i*totpPeriod) * time.Second)
		expected, err := GenerateCode(secret, testTime)
		if err == nil && expected == cleanCode {
			return true
		}
	}
	return false
}

// ProvisioningURI returns the standard otpauth:// URL for scanning into authenticator apps.
func ProvisioningURI(secret, accountName, issuer string) string {
	label := url.PathEscape(fmt.Sprintf("%s:%s", issuer, accountName))
	v := url.Values{}
	v.Set("secret", secret)
	v.Set("issuer", issuer)
	v.Set("algorithm", "SHA1")
	v.Set("digits", strconv.Itoa(totpDigits))
	v.Set("period", strconv.Itoa(totpPeriod))

	return fmt.Sprintf("otpauth://totp/%s?%s", label, v.Encode())
}

// GenerateBackupCodes produces human-readable recovery codes along with their cryptographic hashes.
func GenerateBackupCodes(count int) (plainCodes []string, hashedCodes []string, err error) {
	if count <= 0 {
		count = 8
	}

	for i := 0; i < count; i++ {
		b := make([]byte, 5)
		if _, err := rand.Read(b); err != nil {
			return nil, nil, err
		}
		raw := strings.ToUpper(hex.EncodeToString(b))
		formatted := fmt.Sprintf("%s-%s", raw[:5], raw[5:])
		plainCodes = append(plainCodes, formatted)

		h := sha256.Sum256([]byte(formatted))
		hashedCodes = append(hashedCodes, hex.EncodeToString(h[:]))
	}

	return plainCodes, hashedCodes, nil
}
