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
	if cfg.LogDir != "data/logs" || cfg.LogLevel != "info" || cfg.LogFormat != "text" {
		t.Fatalf("unexpected logging defaults: dir=%q level=%q format=%q", cfg.LogDir, cfg.LogLevel, cfg.LogFormat)
	}
	if !cfg.PersistErrorFiles() {
		t.Fatalf("expected PersistErrorFiles()=true in staging")
	}
	if got := config.Get("MISSING_KREWIRE_VAR", "fallback"); got != "fallback" {
		t.Fatalf("Get fallback = %q, want fallback", got)
	}
}

func TestConfigDebugAndLoggingEnvOverrides(t *testing.T) {
	t.Setenv("APP_ENV", "production")
	t.Setenv("APP_DEBUG", "true")
	t.Setenv("KREWIRE_LOG_DIR", "/tmp/krewire-logs")
	t.Setenv("LOG_FORMAT", "json")

	cfg := (config.Config{}).Normalize()
	if cfg.Environment != "production" || !cfg.Debug {
		t.Fatalf("expected env=production debug=true, got env=%q debug=%v", cfg.Environment, cfg.Debug)
	}
	if cfg.LogDir != "/tmp/krewire-logs" || cfg.LogLevel != "debug" || cfg.LogFormat != "json" {
		t.Fatalf("unexpected overrides: dir=%q level=%q format=%q", cfg.LogDir, cfg.LogLevel, cfg.LogFormat)
	}

	testCfg := (config.Config{Environment: "testing"}).Normalize()
	if testCfg.PersistErrorFiles() {
		t.Fatalf("expected PersistErrorFiles()=false in testing env")
	}
}
