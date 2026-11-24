package app_test

import (
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"

	"github.com/krewire/auth/internal/app"
	"github.com/krewire/auth/pkg/middleware"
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

func TestLoadConfig_TrustedProxies(t *testing.T) {
	t.Setenv("AUTH_TRUSTED_PROXIES", "10.0.0.0/8, 172.16.0.1, 192.168.1.0/24")
	cfg, err := app.LoadConfig(nil)
	if err != nil {
		t.Fatalf("LoadConfig unexpected error: %v", err)
	}
	if !cfg.TrustProxy {
		t.Fatal("expected TrustProxy to be true")
	}
	if len(cfg.TrustedProxyRanges) != 3 {
		t.Fatalf("expected 3 proxy ranges, got %d", len(cfg.TrustedProxyRanges))
	}
}

func TestLoadConfig_InvalidTrustedProxies(t *testing.T) {
	t.Setenv("AUTH_TRUSTED_PROXIES", "invalid-network-cidr")
	_, err := app.LoadConfig(nil)
	if err == nil {
		t.Fatal("expected error for invalid CIDR, got nil")
	}
	if !strings.Contains(err.Error(), "AUTH_TRUSTED_PROXIES") {
		t.Fatalf("error missing AUTH_TRUSTED_PROXIES prefix: %v", err)
	}
}

func TestLoadConfig_TrustProxyWithoutExplicitRanges(t *testing.T) {
	t.Setenv("AUTH_TRUST_PROXY", "true")
	t.Setenv("AUTH_TRUSTED_PROXIES", "")
	cfg, err := app.LoadConfig(nil)
	if err != nil {
		t.Fatalf("LoadConfig unexpected error: %v", err)
	}
	if !cfg.TrustProxy {
		t.Fatal("expected TrustProxy to be true")
	}
	if len(cfg.TrustedProxyRanges) == 0 {
		t.Fatal("expected default private networks when AUTH_TRUST_PROXY=true")
	}
}

func TestServerLogRequests_ProxyIntegration(t *testing.T) {
	trusted, _ := middleware.ParseCIDRs("10.0.0.0/8")

	logger := &testLogger{}
	var capturedIP string
	handler := middleware.TrustProxyNetworks(trusted...)(
		app.LogRequests(logger)(
			http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				capturedIP = middleware.ClientIP(r)
				w.WriteHeader(http.StatusOK)
			}),
		),
	)

	// 1. Untrusted peer trying to spoof X-Forwarded-For
	rec1 := httptest.NewRecorder()
	req1 := httptest.NewRequest(http.MethodGet, "/test", nil)
	req1.RemoteAddr = "203.0.113.100:1234"
	req1.Header.Set("X-Forwarded-For", "1.1.1.1")
	handler.ServeHTTP(rec1, req1)
	if capturedIP != "203.0.113.100" {
		t.Fatalf("untrusted peer: expected 203.0.113.100, got %q", capturedIP)
	}

	// 2. Trusted proxy forwarding valid client IP
	rec2 := httptest.NewRecorder()
	req2 := httptest.NewRequest(http.MethodGet, "/test", nil)
	req2.RemoteAddr = "10.0.0.1:4567"
	req2.Header.Set("X-Forwarded-For", "203.0.113.50")
	handler.ServeHTTP(rec2, req2)
	if capturedIP != "203.0.113.50" {
		t.Fatalf("trusted proxy: expected 203.0.113.50, got %q", capturedIP)
	}

	// 3. Logger records the validated client IP
	logs := logger.Output()
	if !strings.Contains(logs, "203.0.113.50") {
		t.Fatalf("logger expected to record validated IP 203.0.113.50: %s", logs)
	}
}
