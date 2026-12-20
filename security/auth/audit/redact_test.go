package audit_test

import (
	"fmt"
	"strings"
	"sync"
	"testing"

	"pkg.krewire.com/go/security/auth/audit"
)

type memoryLogger struct {
	mu      sync.Mutex
	entries []string
}

func (m *memoryLogger) log(level, msg string, args ...any) {
	m.mu.Lock()
	defer m.mu.Unlock()
	entry := fmt.Sprintf("[%s] %s %v", level, msg, args)
	m.entries = append(m.entries, entry)
}

func (m *memoryLogger) Info(msg string, args ...any)  { m.log("INFO", msg, args...) }
func (m *memoryLogger) Warn(msg string, args ...any)  { m.log("WARN", msg, args...) }
func (m *memoryLogger) Error(msg string, args ...any) { m.log("ERROR", msg, args...) }
func (m *memoryLogger) Debug(msg string, args ...any) { m.log("DEBUG", msg, args...) }

func (m *memoryLogger) Output() string {
	m.mu.Lock()
	defer m.mu.Unlock()
	return strings.Join(m.entries, "\n")
}

func TestHashRecipient(t *testing.T) {
	h1 := audit.HashRecipient("Alice@Example.com")
	h2 := audit.HashRecipient("  alice@example.com ")
	if h1 != h2 {
		t.Fatalf("expected identical hash for normalized emails, got %q vs %q", h1, h2)
	}
	if len(h1) != 64 {
		t.Fatalf("expected 64-char hex digest, got %d chars: %s", len(h1), h1)
	}
}

func TestMaskEmail(t *testing.T) {
	tests := []struct {
		input    string
		expected string
	}{
		{"alice@example.com", "a***@example.com"},
		{"bob.builder@krewire.io", "b***@krewire.io"},
		{"x@y.z", "***@y.z"},
		{"not-an-email", "[REDACTED_EMAIL]"},
		{"", "[REDACTED_EMAIL]"},
	}

	for _, tc := range tests {
		got := audit.MaskEmail(tc.input)
		if got != tc.expected {
			t.Errorf("MaskEmail(%q) = %q; want %q", tc.input, got, tc.expected)
		}
	}
}

func TestIsSensitiveField(t *testing.T) {
	sensitive := []string{
		"token", "Token", "TOKEN", "raw_token", "reset_token", "verification-token", "bearer_token",
		"body", "email_body", "message_body",
		"password", "new_password", "oldPassword", "passwd",
		"code", "recovery_code", "backup-code", "totp_code", "mfa_code",
		"secret", "mfa_secret", "totp-secret", "client_secret",
		"cookie", "session", "session_token", "auth",
	}
	for _, k := range sensitive {
		if !audit.IsSensitiveField(k) {
			t.Errorf("expected %q to be identified as sensitive", k)
		}
	}

	nonSensitive := []string{"user_id", "email", "status", "action", "ip", "correlation_id", "tenant_id"}
	for _, k := range nonSensitive {
		if audit.IsSensitiveField(k) {
			t.Errorf("expected %q not to be identified as sensitive", k)
		}
	}
}

func TestRedactString(t *testing.T) {
	tests := []struct {
		input       string
		mustContain string
		mustNotHave string
	}{
		{
			input:       "Please reset password at https://auth.krewire.com/reset-password?token=secret1234567890abcdef immediately",
			mustContain: "[REDACTED_RESET_LINK]",
			mustNotHave: "secret1234567890abcdef",
		},
		{
			input:       "Local relative link: /reset-password?token=xyz987654321",
			mustContain: "[REDACTED_RESET_LINK]",
			mustNotHave: "xyz987654321",
		},
		{
			input:       "Verify email at https://auth.krewire.com/verify-email?token=verif555555",
			mustContain: "[REDACTED_VERIFY_LINK]",
			mustNotHave: "verif555555",
		},
		{
			input:       "Your MFA backup code is ABCD-1234 keep it safe",
			mustContain: "[REDACTED_RECOVERY_CODE]",
			mustNotHave: "ABCD-1234",
		},
		{
			input:       "Generated backup codes: A1B2C-D3E4F, 99999-88888",
			mustContain: "[REDACTED_RECOVERY_CODE]",
			mustNotHave: "A1B2C-D3E4F",
		},
		{
			input:       "Query string: /api/endpoint?token=supersecrettoken&user=123",
			mustContain: "[REDACTED_TOKEN]",
			mustNotHave: "supersecrettoken",
		},
	}

	for _, tc := range tests {
		res := audit.RedactString(tc.input)
		if !strings.Contains(res, tc.mustContain) {
			t.Errorf("RedactString(%q) = %q; expected to contain %q", tc.input, res, tc.mustContain)
		}
		if strings.Contains(res, tc.mustNotHave) {
			t.Errorf("RedactString(%q) = %q; must NOT contain %q", tc.input, res, tc.mustNotHave)
		}
	}
}

func TestSanitizeLogArgs(t *testing.T) {
	rawToken := "tok_secret_1234567890"
	rawBody := "Click here to reset your password: https://id.krewire.com/reset-password?token=abcdef123"

	args := []any{
		"user_id", "usr_100",
		"token", rawToken,
		"body", rawBody,
		"message", "Dispatching to /reset-password?token=" + rawToken,
		"recovery_code", "ABCDE-12345",
	}

	sanitized := audit.SanitizeLogArgs(args...)

	for i := 0; i < len(sanitized); i += 2 {
		k := sanitized[i].(string)
		v := fmt.Sprintf("%v", sanitized[i+1])
		switch k {
		case "token", "body", "recovery_code":
			if v != "[REDACTED]" {
				t.Errorf("key %q value was not redacted: got %q", k, v)
			}
		case "message":
			if strings.Contains(v, rawToken) {
				t.Errorf("message contained raw token: %q", v)
			}
			if !strings.Contains(v, "[REDACTED_RESET_LINK]") {
				t.Errorf("message did not have redacted link: %q", v)
			}
		}
	}
}

func TestSanitizeMetadata(t *testing.T) {
	meta := map[string]any{
		"tenant": "ten_default",
		"token":  "secret-token-val",
		"details": map[string]any{
			"code": "A1B2C-3D4E5",
			"url":  "https://auth.example.com/reset-password?token=linktok123",
		},
	}

	sanitized := audit.SanitizeMetadata(meta)

	if sanitized["token"] != "[REDACTED]" {
		t.Errorf("expected token to be [REDACTED], got %v", sanitized["token"])
	}

	details, ok := sanitized["details"].(map[string]any)
	if !ok {
		t.Fatalf("expected details map, got %T", sanitized["details"])
	}

	if details["code"] != "[REDACTED]" {
		t.Errorf("expected details.code to be [REDACTED], got %v", details["code"])
	}
	urlVal := fmt.Sprintf("%v", details["url"])
	if strings.Contains(urlVal, "linktok123") {
		t.Errorf("expected details.url to have link redacted, got %s", urlVal)
	}
}

func TestRedactingLogger(t *testing.T) {
	mem := &memoryLogger{}
	rl := audit.NewRedactingLogger(mem)

	token := "tok_secret_value_12345"
	rl.Debug("sending email", "body", "Secret body with reset link https://id.krewire.com/reset-password?token="+token)
	rl.Info("user requested reset", "token", token)
	rl.Warn("recovery code used", "code", "ABCD-1234")
	rl.Error("failed authentication", "password", "SuperSecretPass!")

	out := mem.Output()
	if strings.Contains(out, token) {
		t.Fatalf("output leaked token: %s", out)
	}
	if strings.Contains(out, "SuperSecretPass!") {
		t.Fatalf("output leaked password: %s", out)
	}
	if strings.Contains(out, "ABCD-1234") {
		t.Fatalf("output leaked recovery code: %s", out)
	}
	if !strings.Contains(out, "[REDACTED]") {
		t.Fatalf("output expected to contain [REDACTED]: %s", out)
	}
}
