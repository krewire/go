package audit

import (
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"regexp"
	"strings"
)

var (
	// resetLinkRegex matches one-time password reset links containing tokens.
	resetLinkRegex = regexp.MustCompile(`(?i)(?:https?://[^\s/]+)?/reset-password\?token=[^\s&"'>]+`)

	// verificationLinkRegex matches one-time email verification links containing tokens.
	verificationLinkRegex = regexp.MustCompile(`(?i)(?:https?://[^\s/]+)?/verify-email\?token=[^\s&"'>]+`)

	// tokenParamRegex matches query token parameters in URLs: e.g. "?token=..." or "&token=...".
	tokenParamRegex = regexp.MustCompile(`(?i)([?&]token=)[^\s&"'>]+`)

	// recoveryCodeRegex matches MFA recovery/backup codes (e.g. "ABCD-1234" or "ABCDE-12345").
	recoveryCodeRegex = regexp.MustCompile(`(?i)\b[A-Za-z0-9]{4,5}-[A-Za-z0-9]{4,5}\b`)
)

// HashRecipient computes a deterministic SHA-256 hex digest of a recipient email address.
func HashRecipient(email string) string {
	clean := strings.ToLower(strings.TrimSpace(email))
	sum := sha256.Sum256([]byte(clean))
	return hex.EncodeToString(sum[:])
}

// MaskEmail minimizes an email address for logging (e.g. "j***@example.com").
func MaskEmail(email string) string {
	clean := strings.TrimSpace(email)
	parts := strings.SplitN(clean, "@", 2)
	if len(parts) != 2 {
		return "[REDACTED_EMAIL]"
	}
	local := parts[0]
	domain := parts[1]
	if len(local) > 1 {
		return local[:1] + "***@" + domain
	}
	return "***@" + domain
}

// IsSensitiveField returns true if the key name indicates a sensitive credential, token, or message body.
func IsSensitiveField(key string) bool {
	normalized := strings.ToLower(strings.ReplaceAll(strings.ReplaceAll(key, "-", ""), "_", ""))
	switch normalized {
	case "token", "rawtoken", "resettoken", "verificationtoken", "bearertoken",
		"body", "emailbody", "messagebody",
		"password", "newpassword", "oldpassword", "passwd",
		"code", "recoverycode", "backupcode", "totpcode", "mfacode",
		"secret", "mfasecret", "totpsecret", "clientsecret",
		"cookie", "session", "sessiontoken", "auth":
		return true
	default:
		return false
	}
}

// RedactString sanitizes sensitive tokens, recovery codes, and password reset links from a string.
func RedactString(s string) string {
	s = resetLinkRegex.ReplaceAllString(s, "[REDACTED_RESET_LINK]")
	s = verificationLinkRegex.ReplaceAllString(s, "[REDACTED_VERIFY_LINK]")
	s = tokenParamRegex.ReplaceAllString(s, "${1}[REDACTED_TOKEN]")
	s = recoveryCodeRegex.ReplaceAllString(s, "[REDACTED_RECOVERY_CODE]")
	return s
}

// SanitizeLogArgs sanitizes key-value pairs passed to structured loggers.
// Any sensitive key (e.g. "body", "token", "password", "recovery_code") has its value replaced with "[REDACTED]".
func SanitizeLogArgs(args ...any) []any {
	if len(args) == 0 {
		return nil
	}
	out := make([]any, len(args))
	for i := 0; i < len(args); i += 2 {
		if i+1 >= len(args) {
			// Odd argument, copy as is or redact if string
			if str, ok := args[i].(string); ok {
				out[i] = RedactString(str)
			} else {
				out[i] = args[i]
			}
			break
		}

		k := fmt.Sprintf("%v", args[i])
		v := args[i+1]

		out[i] = args[i]
		if IsSensitiveField(k) {
			out[i+1] = "[REDACTED]"
		} else if str, ok := v.(string); ok {
			out[i+1] = RedactString(str)
		} else {
			out[i+1] = v
		}
	}
	return out
}

// SanitizeMetadata sanitizes audit event metadata maps.
func SanitizeMetadata(m map[string]any) map[string]any {
	if m == nil {
		return nil
	}
	out := make(map[string]any, len(m))
	for k, v := range m {
		if IsSensitiveField(k) {
			out[k] = "[REDACTED]"
			continue
		}
		if str, ok := v.(string); ok {
			out[k] = RedactString(str)
		} else if subMap, ok := v.(map[string]any); ok {
			out[k] = SanitizeMetadata(subMap)
		} else {
			out[k] = v
		}
	}
	return out
}

// Logger is the minimal structured logging contract required for auditing and diagnostics.
type Logger interface {
	Info(msg string, args ...any)
	Warn(msg string, args ...any)
	Error(msg string, args ...any)
	Debug(msg string, args ...any)
}

// RedactingLogger wraps any Logger and sanitizes sensitive credentials before logging.
type RedactingLogger struct {
	inner Logger
}

// NewRedactingLogger wraps a Logger with centralized sensitive data redaction.
func NewRedactingLogger(l Logger) Logger {
	if l == nil {
		return nil
	}
	if already, ok := l.(*RedactingLogger); ok {
		return already
	}
	return &RedactingLogger{inner: l}
}

func (r *RedactingLogger) Info(msg string, args ...any) {
	r.inner.Info(RedactString(msg), SanitizeLogArgs(args...)...)
}

func (r *RedactingLogger) Warn(msg string, args ...any) {
	r.inner.Warn(RedactString(msg), SanitizeLogArgs(args...)...)
}

func (r *RedactingLogger) Error(msg string, args ...any) {
	r.inner.Error(RedactString(msg), SanitizeLogArgs(args...)...)
}

func (r *RedactingLogger) Debug(msg string, args ...any) {
	r.inner.Debug(RedactString(msg), SanitizeLogArgs(args...)...)
}

// WarnErrorLogger is a diagnostics logger contract accepting Warn and Error logs.
type WarnErrorLogger interface {
	Warn(msg string, args ...any)
	Error(msg string, args ...any)
}

// RedactingWarnErrorLogger wraps any WarnErrorLogger with automatic argument and message redaction.
type RedactingWarnErrorLogger struct {
	inner WarnErrorLogger
}

func (r *RedactingWarnErrorLogger) Warn(msg string, args ...any) {
	r.inner.Warn(RedactString(msg), SanitizeLogArgs(args...)...)
}

func (r *RedactingWarnErrorLogger) Error(msg string, args ...any) {
	r.inner.Error(RedactString(msg), SanitizeLogArgs(args...)...)
}

// NewRedactingWarnErrorLogger wraps a WarnErrorLogger with centralized sensitive data redaction.
func NewRedactingWarnErrorLogger(l WarnErrorLogger) WarnErrorLogger {
	if l == nil {
		return nil
	}
	if already, ok := l.(*RedactingWarnErrorLogger); ok {
		return already
	}
	return &RedactingWarnErrorLogger{inner: l}
}
