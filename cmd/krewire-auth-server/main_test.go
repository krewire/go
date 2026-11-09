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
