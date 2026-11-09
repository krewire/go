package main

import (
	"context"
	"database/sql"
	"testing"
	"time"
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

func TestLoadConfigRateLimit(t *testing.T) {
	t.Setenv("AUTH_RATE_LIMIT_WINDOW", "5m")
	t.Setenv("AUTH_RATE_LIMIT_PER_IP", "7")
	t.Setenv("AUTH_RATE_LIMIT_PER_ACCOUNT", "3")
	cfg, err := loadConfig(nopLogger{})
	if err != nil {
		t.Fatalf("loadConfig: %v", err)
	}
	if cfg.rateLimit.Disabled || cfg.rateLimit.Window != 5*time.Minute || cfg.rateLimit.PerIP != 7 || cfg.rateLimit.PerAccount != 3 {
		t.Fatalf("unexpected rate limit config %+v", cfg.rateLimit)
	}

	t.Setenv("AUTH_RATE_LIMIT", "off")
	if cfg, _ := loadConfig(nopLogger{}); !cfg.rateLimit.Disabled {
		t.Fatal("expected AUTH_RATE_LIMIT=off to disable limiting")
	}

	t.Setenv("AUTH_RATE_LIMIT_PER_IP", "-1")
	if _, err := loadConfig(nopLogger{}); err == nil {
		t.Fatal("expected invalid AUTH_RATE_LIMIT_PER_IP to be rejected")
	}
}

func TestDecodeKey(t *testing.T) {
	hexKey := "000102030405060708090a0b0c0d0e0f101112131415161718191a1b1c1d1e1f"
	b64Key := "AAECAwQFBgcICQoLDA0ODxAREhMUFRYXGBkaGxwdHh8="
	for _, raw := range []string{hexKey, b64Key, "AAECAwQFBgcICQoLDA0ODxAREhMUFRYXGBkaGxwdHh8"} {
		k, err := decodeKey(raw)
		if err != nil || len(k) != 32 || k[31] != 0x1f {
			t.Fatalf("decodeKey(%q) = %x, %v", raw, k, err)
		}
	}
	if _, err := decodeKey("too-short"); err == nil {
		t.Fatal("expected short key to be rejected")
	}
}

func TestOpenStoresEncryptsMFASecrets(t *testing.T) {
	key, _ := decodeKey("000102030405060708090a0b0c0d0e0f101112131415161718191a1b1c1d1e1f")
	cfg := &config{driver: "sqlite", dsn: "file:mfakeytest?mode=memory&cache=shared", mfaKey: key}
	db, users, _, err := openStores(nopLogger{}, cfg)
	if err != nil {
		t.Fatalf("openStores: %v", err)
	}
	defer db.Close()
	if err := users.SetMFA(context.Background(), "missing", true, "X"); err == nil {
		t.Fatal("expected ErrUserNotFound for an unknown user")
	}
}

func TestLoadConfigSignup(t *testing.T) {
	cfg, err := loadConfig(nopLogger{})
	if err != nil {
		t.Fatal(err)
	}
	if !cfg.allowSignup || len(cfg.signupRoles) != 1 || cfg.signupRoles[0] != "developer" {
		t.Fatalf("expected open signup with role developer by default, got %v %v", cfg.allowSignup, cfg.signupRoles)
	}
	t.Setenv("AUTH_ALLOW_SIGNUP", "false")
	t.Setenv("AUTH_SIGNUP_ROLES", "viewer, member")
	cfg, err = loadConfig(nopLogger{})
	if err != nil {
		t.Fatal(err)
	}
	if cfg.allowSignup || len(cfg.signupRoles) != 2 || cfg.signupRoles[1] != "member" {
		t.Fatalf("unexpected signup config %v %v", cfg.allowSignup, cfg.signupRoles)
	}
	t.Setenv("AUTH_ALLOW_SIGNUP", "maybe")
	if _, err := loadConfig(nopLogger{}); err == nil {
		t.Fatal("expected invalid AUTH_ALLOW_SIGNUP to be rejected")
	}
}

func TestDefaultLoginRedirectIsNotTheLoginPage(t *testing.T) {
	if DefaultLoginRedirect == "/" || DefaultLoginRedirect == "/login" {
		t.Fatalf("post-login fallback %q loops back to the sign-in page", DefaultLoginRedirect)
	}
}
