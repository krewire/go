package app_test

import (
	"errors"
	"fmt"
	"strings"
	"sync"
	"testing"

	"github.com/krewire/auth/internal/app"
)

type testLogger struct {
	mu      sync.Mutex
	entries []string
}

func (l *testLogger) log(level, msg string, args ...any) {
	l.mu.Lock()
	defer l.mu.Unlock()
	entry := fmt.Sprintf("[%s] %s %v", level, msg, args)
	l.entries = append(l.entries, entry)
}

func (l *testLogger) Info(msg string, args ...any)  { l.log("INFO", msg, args...) }
func (l *testLogger) Warn(msg string, args ...any)  { l.log("WARN", msg, args...) }
func (l *testLogger) Error(msg string, args ...any) { l.log("ERROR", msg, args...) }
func (l *testLogger) Debug(msg string, args ...any) { l.log("DEBUG", msg, args...) }

func (l *testLogger) Output() string {
	l.mu.Lock()
	defer l.mu.Unlock()
	return strings.Join(l.entries, "\n")
}

func TestEmailSender_NoMailTransport(t *testing.T) {
	logger := &testLogger{}
	cfg := &app.Config{}

	sender := app.NewEmailSender(cfg, logger)

	toEmail := "user@example.com"
	rawToken := "tok_secret_999888777"
	subject := "Reset your password"
	body := fmt.Sprintf("Click to reset: https://id.krewire.com/reset-password?token=%s", rawToken)

	err := sender(toEmail, subject, body)
	if !errors.Is(err, app.ErrNoMailTransport) {
		t.Fatalf("expected ErrNoMailTransport, got %v", err)
	}

	out := logger.Output()

	// Must never leak body or raw token in logs
	if strings.Contains(out, rawToken) {
		t.Fatalf("logger leaked raw reset token: %s", out)
	}
	if strings.Contains(out, "Click to reset:") {
		t.Fatalf("logger leaked email body: %s", out)
	}

	// Must contain metadata
	if !strings.Contains(out, "delivery_unavailable") {
		t.Fatalf("logger expected delivery_unavailable status: %s", out)
	}
	if !strings.Contains(out, "recipient_hash") {
		t.Fatalf("logger expected recipient_hash: %s", out)
	}
	if !strings.Contains(out, "message_id") {
		t.Fatalf("logger expected message_id: %s", out)
	}
	if !strings.Contains(out, "u***@example.com") {
		t.Fatalf("logger expected masked recipient: %s", out)
	}
}

func TestEmailSender_DebugLoggingDoesNotLeakSecrets(t *testing.T) {
	logger := &testLogger{}
	cfg := &app.Config{}

	sender := app.NewEmailSender(cfg, logger)

	token := "sensitive_auth_token_value_abc123"
	recoveryCode := "ABCDE-12345"
	body := fmt.Sprintf("Reset: https://id.krewire.com/reset-password?token=%s\nBackup: %s", token, recoveryCode)

	_ = sender("developer@krewire.io", "Security Notice", body)

	logs := logger.Output()
	if strings.Contains(logs, token) {
		t.Fatalf("token leaked to logs: %s", logs)
	}
	if strings.Contains(logs, recoveryCode) {
		t.Fatalf("recovery code leaked to logs: %s", logs)
	}
}

func TestEmailSender_SMTPFailureRedacted(t *testing.T) {
	logger := &testLogger{}
	cfg := &app.Config{
		SMTPHost: "127.0.0.1",
		SMTPPort: "65534", // closed port
		SMTPFrom: "auth@krewire.test",
	}

	sender := app.NewEmailSender(cfg, logger)

	token := "tok_smtp_secret_456"
	body := fmt.Sprintf("Your reset token: https://auth.krewire.test/reset-password?token=%s", token)

	err := sender("test@krewire.test", "Test Subject", body)
	if err == nil {
		t.Fatalf("expected error sending to closed port, got nil")
	}

	logs := logger.Output()
	if strings.Contains(logs, token) {
		t.Fatalf("token leaked to error logs: %s", logs)
	}
}
