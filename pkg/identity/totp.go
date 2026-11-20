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

	"github.com/krewire/krewire/pkg/errs"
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
	_, ok := VerifyCodeStep(secret, code, t, window)
	return ok
}

// VerifyCodeStep validates a 6-digit TOTP code with time-drift tolerance window,
// returning the matching time step counter and whether it matched.
// Offsets are evaluated starting with the exact current timestamp (0), followed
// by forward and backward drift tolerance (+1, -1, ..., +window, -window).
func VerifyCodeStep(secret, code string, t time.Time, window int) (uint64, bool) {
	cleanCode := strings.TrimSpace(code)
	if len(cleanCode) != totpDigits {
		return 0, false
	}

	steps := make([]int, 0, 2*window+1)
	steps = append(steps, 0)
	for w := 1; w <= window; w++ {
		steps = append(steps, w, -w)
	}

	for _, i := range steps {
		testTime := t.Add(time.Duration(i*totpPeriod) * time.Second)
		expected, err := GenerateCode(secret, testTime)
		if err == nil && expected == cleanCode {
			step := uint64(testTime.Unix() / totpPeriod)
			return step, true
		}
	}
	return 0, false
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

		hashedCodes = append(hashedCodes, HashBackupCode(formatted))
	}

	return plainCodes, hashedCodes, nil
}

// HashBackupCode returns the stored form of a recovery code: the hex SHA-256
// of its canonical spelling (upper case, "XXXXX-XXXXX"). User input is
// normalised first, so lower case, spaces and a missing dash are accepted.
func HashBackupCode(code string) string {
	h := sha256.Sum256([]byte(normalizeBackupCode(code)))
	return hex.EncodeToString(h[:])
}

func normalizeBackupCode(code string) string {
	c := strings.ToUpper(strings.Join(strings.Fields(code), ""))
	if len(c) == 10 && !strings.Contains(c, "-") {
		c = c[:5] + "-" + c[5:]
	}
	return c
}
