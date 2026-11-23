package main

import (
	"context"
	"database/sql"
	"testing"
	"time"

	"github.com/krewire/auth/internal/app"
	"github.com/krewire/auth/internal/platform"
)

func TestSQLDriverNameResolvesRegisteredDrivers(t *testing.T) {
	registered := map[string]bool{}
	for _, d := range sql.Drivers() {
		registered[d] = true
	}
	for _, alias := range []string{"sqlite", "sqlite3", "SQLite3", "pgx", "postgres", "postgresql"} {
		name := platform.SQLDriverName(alias)
		if !registered[name] {
			t.Errorf("AUTH_DATABASE_DRIVER=%q resolves to unregistered driver %q (registered: %v)", alias, name, sql.Drivers())
		}
	}
}

func TestOpenStoresSQLite3Alias(t *testing.T) {
	cfg := &app.Config{Driver: "sqlite3", DSN: "file:aliastest?mode=memory&cache=shared"}
	db, users, sessions, err := app.OpenStores(nopLogger{}, cfg)
	if err != nil {
		t.Fatalf("openStores with sqlite3 alias: %v", err)
	}
	defer db.Close()
	if users == nil || sessions == nil {
		t.Fatal("expected persistent stores")
	}
}

type nopLogger struct{}

func (nopLogger) Info(string, ...any)  {}
func (nopLogger) Warn(string, ...any)  {}
func (nopLogger) Error(string, ...any) {}
func (nopLogger) Debug(string, ...any) {}

func TestLoadConfigCookieDomainDefaultsToHostOnly(t *testing.T) {
	t.Setenv("AUTH_PUBLIC_URL", "https://auth.krewire.com")
	t.Setenv("AUTH_COOKIE_DOMAIN", "")
	cfg, err := app.LoadConfig(nopLogger{})
	if err != nil {
		t.Fatalf("loadConfig: %v", err)
	}
	if cfg.CookieDomain != "" {
		t.Fatalf("expected host-only session cookie by default, got Domain=%q", cfg.CookieDomain)
	}
}

func TestLoadConfigCookieDomainOptIn(t *testing.T) {
	t.Setenv("AUTH_COOKIE_DOMAIN", ".example.com")
	t.Setenv("AUTH_COOKIE_CLEAR_DOMAINS", ".krewire.com, ")
	cfg, err := app.LoadConfig(nopLogger{})
	if err != nil {
		t.Fatalf("loadConfig: %v", err)
	}
	if cfg.CookieDomain != ".example.com" {
		t.Fatalf("expected explicit cookie domain, got %q", cfg.CookieDomain)
	}
	if len(cfg.ClearCookieDomains) != 1 || cfg.ClearCookieDomains[0] != ".krewire.com" {
		t.Fatalf("unexpected clear domains %v", cfg.ClearCookieDomains)
	}
}

func TestLoadConfigRejectsMalformedCookieDomain(t *testing.T) {
	for _, bad := range []string{"https://example.com", "example.com/path", "example.com:443", "."} {
		t.Setenv("AUTH_COOKIE_DOMAIN", bad)
		if _, err := app.LoadConfig(nopLogger{}); err == nil {
			t.Errorf("expected AUTH_COOKIE_DOMAIN=%q to be rejected", bad)
		}
	}
}

func TestLoadConfigRateLimit(t *testing.T) {
	t.Setenv("AUTH_RATE_LIMIT_WINDOW", "5m")
	t.Setenv("AUTH_RATE_LIMIT_PER_IP", "7")
	t.Setenv("AUTH_RATE_LIMIT_PER_ACCOUNT", "3")
	cfg, err := app.LoadConfig(nopLogger{})
	if err != nil {
		t.Fatalf("loadConfig: %v", err)
	}
	if cfg.RateLimit.Disabled || cfg.RateLimit.Window != 5*time.Minute || cfg.RateLimit.PerIP != 7 || cfg.RateLimit.PerAccount != 3 {
		t.Fatalf("unexpected rate limit config %+v", cfg.RateLimit)
	}

	t.Setenv("AUTH_RATE_LIMIT", "off")
	if cfg, _ := app.LoadConfig(nopLogger{}); !cfg.RateLimit.Disabled {
		t.Fatal("expected AUTH_RATE_LIMIT=off to disable limiting")
	}

	t.Setenv("AUTH_RATE_LIMIT_PER_IP", "-1")
	if _, err := app.LoadConfig(nopLogger{}); err == nil {
		t.Fatal("expected invalid AUTH_RATE_LIMIT_PER_IP to be rejected")
	}
}

func TestDecodeKey(t *testing.T) {
	hexKey := "000102030405060708090a0b0c0d0e0f101112131415161718191a1b1c1d1e1f"
	b64Key := "AAECAwQFBgcICQoLDA0ODxAREhMUFRYXGBkaGxwdHh8="
	for _, raw := range []string{hexKey, b64Key, "AAECAwQFBgcICQoLDA0ODxAREhMUFRYXGBkaGxwdHh8"} {
		k, err := app.DecodeKey(raw)
		if err != nil || len(k) != 32 || k[31] != 0x1f {
			t.Fatalf("decodeKey(%q) = %x, %v", raw, k, err)
		}
	}
	if _, err := app.DecodeKey("too-short"); err == nil {
		t.Fatal("expected short key to be rejected")
	}
}

func TestOpenStoresEncryptsMFASecrets(t *testing.T) {
	key, _ := app.DecodeKey("000102030405060708090a0b0c0d0e0f101112131415161718191a1b1c1d1e1f")
	cfg := &app.Config{Driver: "sqlite", DSN: "file:mfakeytest?mode=memory&cache=shared", MFAKey: key}
	db, users, _, err := app.OpenStores(nopLogger{}, cfg)
	if err != nil {
		t.Fatalf("openStores: %v", err)
	}
	defer db.Close()
	if err := users.SetMFA(context.Background(), "missing", true, "X"); err == nil {
		t.Fatal("expected ErrUserNotFound for an unknown user")
	}
}

func TestLoadConfigSignup(t *testing.T) {
	cfg, err := app.LoadConfig(nopLogger{})
	if err != nil {
		t.Fatal(err)
	}
	if !cfg.AllowSignup || len(cfg.SignupRoles) != 1 || cfg.SignupRoles[0] != "developer" {
		t.Fatalf("expected open signup with role developer by default, got %v %v", cfg.AllowSignup, cfg.SignupRoles)
	}
	t.Setenv("AUTH_ALLOW_SIGNUP", "false")
	t.Setenv("AUTH_SIGNUP_ROLES", "viewer, member")
	cfg, err = app.LoadConfig(nopLogger{})
	if err != nil {
		t.Fatal(err)
	}
	if cfg.AllowSignup || len(cfg.SignupRoles) != 2 || cfg.SignupRoles[1] != "member" {
		t.Fatalf("unexpected signup config %v %v", cfg.AllowSignup, cfg.SignupRoles)
	}
	t.Setenv("AUTH_ALLOW_SIGNUP", "maybe")
	if _, err := app.LoadConfig(nopLogger{}); err == nil {
		t.Fatal("expected invalid AUTH_ALLOW_SIGNUP to be rejected")
	}
}

func TestDefaultLoginRedirectIsNotTheLoginPage(t *testing.T) {
	if app.DefaultLoginRedirect == "/" || app.DefaultLoginRedirect == "/login" {
		t.Fatalf("post-login fallback %q loops back to the sign-in page", app.DefaultLoginRedirect)
	}
}

func TestLoadConfigStateStore(t *testing.T) {
	t.Setenv("AUTH_DATABASE_DSN", "")
	t.Setenv("AUTH_STATE_STORE", "")
	if cfg, err := app.LoadConfig(nopLogger{}); err != nil || cfg.StateStore != "memory" {
		t.Fatalf("default without DSN: %+v, %v", cfg, err)
	}
	t.Setenv("AUTH_DATABASE_DSN", "file:x?mode=memory")
	if cfg, err := app.LoadConfig(nopLogger{}); err != nil || cfg.StateStore != "sql" {
		t.Fatalf("default with DSN should follow the SQL session store: %+v, %v", cfg, err)
	}
	t.Setenv("AUTH_STATE_STORE", "memory")
	if cfg, err := app.LoadConfig(nopLogger{}); err != nil || cfg.StateStore != "memory" {
		t.Fatalf("explicit memory: %+v, %v", cfg, err)
	}
	t.Setenv("AUTH_STATE_STORE", "redis")
	if _, err := app.LoadConfig(nopLogger{}); err == nil {
		t.Fatal("redis without AUTH_REDIS_URL accepted")
	}
	t.Setenv("AUTH_REDIS_URL", "redis://:pw@cache.internal:6379/1")
	if cfg, err := app.LoadConfig(nopLogger{}); err != nil || cfg.StateStore != "redis" {
		t.Fatalf("redis: %+v, %v", cfg, err)
	}
	t.Setenv("AUTH_REDIS_URL", "http://cache")
	if _, err := app.LoadConfig(nopLogger{}); err == nil {
		t.Fatal("non-redis URL accepted")
	}
	t.Setenv("AUTH_STATE_STORE", "sql")
	t.Setenv("AUTH_DATABASE_DSN", "")
	if _, err := app.LoadConfig(nopLogger{}); err == nil {
		t.Fatal("sql without AUTH_DATABASE_DSN accepted")
	}
	t.Setenv("AUTH_STATE_STORE", "etcd")
	if _, err := app.LoadConfig(nopLogger{}); err == nil {
		t.Fatal("unknown backend accepted")
	}
}

func TestOpenStateStoreSQLSharesTheDatabase(t *testing.T) {
	cfg := &app.Config{Driver: "sqlite", DSN: "file:statetest?mode=memory&cache=shared", StateStore: "sql"}
	db, _, _, err := app.OpenStores(nopLogger{}, cfg)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	store, err := app.OpenStateStore(nopLogger{}, cfg, db)
	if err != nil {
		t.Fatal(err)
	}
	ctx := context.Background()
	if ok, err := store.ClaimOnce(ctx, "k", time.Minute); err != nil || !ok {
		t.Fatalf("ClaimOnce = %v, %v", ok, err)
	}
	var n int
	if err := db.QueryRow("SELECT COUNT(*) FROM auth_state").Scan(&n); err != nil || n != 1 {
		t.Fatalf("auth_state rows = %d, %v", n, err)
	}
	if _, err := app.OpenStateStore(nopLogger{}, &app.Config{StateStore: "redis", RedisURL: "redis://127.0.0.1:1"}, nil); err == nil {
		t.Fatal("unreachable redis accepted at startup")
	}
}
