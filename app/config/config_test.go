package config_test

import (
	"os"
	"path/filepath"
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

func TestLoadWithEnvPrecedenceAndProjectEnv(t *testing.T) {
	yamlPath := filepath.Join(t.TempDir(), "krewire.yaml")
	if err := os.WriteFile(yamlPath, []byte("name: yaml-app\nenvironment: staging\naddr: \":7070\"\n"), 0o644); err != nil {
		t.Fatal(err)
	}

	envMap := map[string]string{
		"APP_NAME": "env-app",
	}
	cfg, err := config.LoadWithEnv(yamlPath, func(key string) (string, bool) {
		v, ok := envMap[key]
		return v, ok
	})
	if err != nil {
		t.Fatalf("LoadWithEnv: %v", err)
	}
	if cfg.Name != "env-app" {
		t.Fatalf("expected ENV override Name=env-app, got %q", cfg.Name)
	}
	if cfg.Environment != "staging" || cfg.Addr != ":7070" {
		t.Fatalf("expected YAML values for unset env keys, got env=%q addr=%q", cfg.Environment, cfg.Addr)
	}

	projected := cfg.ProjectEnv()
	if projected["APP_NAME"] != "env-app" || projected["APP_ENV"] != "staging" || projected["APP_ADDR"] != ":7070" {
		t.Fatalf("unexpected ProjectEnv: %v", projected)
	}
}
