package mail_test

import (
	"bytes"
	"fmt"
	"log/slog"
	"strings"
	"testing"

	"pkg.krewire.com/go/messaging/mail"
)

func TestSMTPPresets_AreDataAndVerifiedOrFlagged(t *testing.T) {
	presets := mail.SMTPPresets()
	if len(presets) < 3 {
		t.Fatalf("expected gmail, brevo and mailketing presets, got %d", len(presets))
	}
	for _, p := range presets {
		if p.Docs == "" || !strings.Contains(strings.ToLower(p.Notes), "verify against provider docs") {
			t.Errorf("%s: every preset must cite docs and say verify against provider docs", p.Name)
		}
		if p.Verified && (p.Host == "" || p.Port == 0) {
			t.Errorf("%s: verified preset without host/port", p.Name)
		}
	}
	g, ok := mail.LookupSMTPPreset("Gmail")
	if !ok || g.Host != "smtp.gmail.com" || g.Port != 587 || g.Encryption != mail.SMTPEncryptionSTARTTLS {
		t.Fatalf("gmail preset = %+v", g)
	}
	cfg, err := g.Config("me@example.com", "app-password")
	if err != nil || cfg.Host != "smtp.gmail.com" || cfg.Password != "app-password" {
		t.Fatalf("config = %v, %v", cfg, err)
	}
	mk, ok := mail.LookupSMTPPreset("mailketing")
	if !ok || mk.Verified {
		t.Fatalf("mailketing must stay an unverified example: %+v", mk)
	}
	if _, err := mk.Config("u", "p"); err == nil {
		t.Fatal("a preset without a verified host must not produce a dialable config")
	}
}

func TestSMTPConfig_NeverLeaksPassword(t *testing.T) {
	cfg := mail.SMTPConfig{Host: "smtp.example.com", Port: 587, Username: "u", Password: "s3cr3t-pass"}
	var logBuf bytes.Buffer
	logger := slog.New(slog.NewJSONHandler(&logBuf, nil))
	logger.Info("smtp", "config", cfg)
	slog.New(slog.NewTextHandler(&logBuf, nil)).Info("smtp", "config", cfg)
	outs := []string{
		fmt.Sprintf("%v", cfg), fmt.Sprintf("%+v", cfg), fmt.Sprintf("%#v", cfg),
		fmt.Sprintf("%s", cfg), fmt.Sprintf("%v", &cfg), logBuf.String(),
	}
	for _, o := range outs {
		if strings.Contains(o, "s3cr3t-pass") {
			t.Fatalf("password leaked: %s", o)
		}
		if !strings.Contains(o, "REDACTED") {
			t.Fatalf("expected redaction marker in %q", o)
		}
	}
}

func TestBuildMIME_RejectsHeaderInjection(t *testing.T) {
	base := func() *mail.Message {
		return mail.NewMessage().SetFrom("a@example.com").AddTo("b@example.com").SetSubject("hi").SetText("x")
	}
	m := base().SetHeader("List-Unsubscribe", "<https://x>\r\nBcc: evil@example.com")
	if _, err := mail.BuildMIME(m); err == nil {
		t.Fatal("expected CRLF in header value to be rejected")
	}
	m = base()
	m.Subject = "hi\nBcc: evil@example.com"
	if _, err := mail.BuildMIME(m); err == nil {
		t.Fatal("expected CRLF in subject to be rejected")
	}
	if _, err := mail.BuildMIME(base().SetHeader("X-Ok", "fine")); err != nil {
		t.Fatalf("valid header rejected: %v", err)
	}
}
