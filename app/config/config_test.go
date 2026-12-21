package config_test

import (
	"testing"
	"time"

	"pkg.krewire.com/go/app/config"
)

func TestConfigNormalizeAndEnv(t *testing.T) {
	t.Setenv("KREWIRE_ENV", "staging")
	t.Setenv("PORT", "9090")

	cfg := (config.Config{}).Normalize()
	if cfg.Name != "krewire-app" {
		t.Fatalf("Name = %q, want krewire-app", cfg.Name)
	}
	if cfg.Environment != "staging" {
		t.Fatalf("Environment = %q, want staging", cfg.Environment)
	}
	if cfg.Addr != ":9090" {
		t.Fatalf("Addr = %q, want :9090", cfg.Addr)
	}
	if cfg.HealthPath != "/healthz" || cfg.ReadyPath != "/readyz" || cfg.MetricsPath != "/metrics" {
		t.Fatalf("unexpected probe paths: %+v", cfg)
	}
	if cfg.ShutdownTimeout != 10*time.Second {
		t.Fatalf("ShutdownTimeout = %v, want 10s", cfg.ShutdownTimeout)
	}
	if got := config.Get("MISSING_KREWIRE_VAR", "fallback"); got != "fallback" {
		t.Fatalf("Get fallback = %q, want fallback", got)
	}
}
