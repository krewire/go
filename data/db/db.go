// Package db is a one-stop convenience entrypoint that registers all Krewire
// SQL database drivers (SQLite, PostgreSQL, MySQL) and exposes unified Open
// helpers for pkg.krewire.com/go/data.
//
// For minimal binary size with only a single driver, import
// pkg.krewire.com/go/data/db/sqlite, postgres, or mysql directly together with
// data.OpenURL.
package db

import (
	"pkg.krewire.com/go/data"
	"pkg.krewire.com/go/data/db/mysql"
	"pkg.krewire.com/go/data/db/postgres"
	"pkg.krewire.com/go/data/db/sqlite"
)

// Open parses a database URL (e.g. "sqlite::memory:", "sqlite:app.db",
// "postgres://...", "mysql://...") and opens a *data.DB with all drivers registered.
func Open(databaseURL string) (*data.DB, error) {
	return data.OpenURL(databaseURL)
}

// OpenSQLite opens a Go-first SQLite database with Krewire's production pragmas.
func OpenSQLite(path string) (*data.DB, error) {
	return sqlite.Open(path)
}

// OpenPostgres opens a PostgreSQL connection pool via pgx.
func OpenPostgres(dsn string) (*data.DB, error) {
	return postgres.Open(dsn)
}

// OpenMySQL opens a MySQL connection pool.
func OpenMySQL(dsn string) (*data.DB, error) {
	return mysql.Open(dsn)
}
