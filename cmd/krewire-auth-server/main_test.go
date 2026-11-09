package main

import (
	"database/sql"
	"testing"
)

func TestSQLDriverNameResolvesRegisteredDrivers(t *testing.T) {
	registered := map[string]bool{}
	for _, d := range sql.Drivers() {
		registered[d] = true
	}
	for _, alias := range []string{"sqlite", "sqlite3", "SQLite3", "pgx", "postgres", "postgresql"} {
		name := sqlDriverName(alias)
		if !registered[name] {
			t.Errorf("AUTH_DATABASE_DRIVER=%q resolves to unregistered driver %q (registered: %v)", alias, name, sql.Drivers())
		}
	}
}

func TestOpenStoresSQLite3Alias(t *testing.T) {
	cfg := &config{driver: "sqlite3", dsn: "file:aliastest?mode=memory&cache=shared"}
	db, users, sessions, err := openStores(nopLogger{}, cfg)
	if err != nil {
		t.Fatalf("openStores with sqlite3 alias: %v", err)
	}
	defer db.Close()
	if users == nil || sessions == nil {
		t.Fatal("expected persistent stores")
	}
}

type nopLogger struct{}

func (nopLogger) Info(string, ...any) {}

func (nopLogger) Warn(string, ...any) {}

func TestLoadConfigCookieDomainDefaultsToHostOnly(t *testing.T) {
	t.Setenv("AUTH_PUBLIC_URL", "https://auth.krewire.com")
	t.Setenv("AUTH_COOKIE_DOMAIN", "")
	cfg, err := loadConfig(nopLogger{})
	if err != nil {
		t.Fatalf("loadConfig: %v", err)
	}
	if cfg.cookieDomain != "" {
		t.Fatalf("expected host-only session cookie by default, got Domain=%q", cfg.cookieDomain)
	}
}

func TestLoadConfigCookieDomainOptIn(t *testing.T) {
	t.Setenv("AUTH_COOKIE_DOMAIN", ".example.com")
	t.Setenv("AUTH_COOKIE_CLEAR_DOMAINS", ".krewire.com, ")
	cfg, err := loadConfig(nopLogger{})
	if err != nil {
		t.Fatalf("loadConfig: %v", err)
	}
	if cfg.cookieDomain != ".example.com" {
		t.Fatalf("expected explicit cookie domain, got %q", cfg.cookieDomain)
	}
	if len(cfg.clearCookieDomains) != 1 || cfg.clearCookieDomains[0] != ".krewire.com" {
		t.Fatalf("unexpected clear domains %v", cfg.clearCookieDomains)
	}
}

func TestLoadConfigRejectsMalformedCookieDomain(t *testing.T) {
	for _, bad := range []string{"https://example.com", "example.com/path", "example.com:443", "."} {
		t.Setenv("AUTH_COOKIE_DOMAIN", bad)
		if _, err := loadConfig(nopLogger{}); err == nil {
			t.Errorf("expected AUTH_COOKIE_DOMAIN=%q to be rejected", bad)
		}
	}
}
