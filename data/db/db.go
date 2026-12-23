// Package db is a one-stop convenience entrypoint that registers all Krewire
// SQL database drivers (SQLite, PostgreSQL, MySQL) and exposes unified Open
// helpers for pkg.krewire.com/go/orm.
//
// For minimal binary size with only a single driver, import hub/sqlite,
// hub/postgres, or hub/mysql directly together with orm.OpenURL.
package db

import (
	"pkg.krewire.com/go/data/mysql"
	"pkg.krewire.com/go/data/orm"
	"pkg.krewire.com/go/data/postgres"
	"pkg.krewire.com/go/data/sqlite"
)

// Open parses a database URL (e.g. "sqlite::memory:", "sqlite:app.db",
// "postgres://...", "mysql://...") and opens an *orm.DB with all drivers registered.
func Open(databaseURL string) (*orm.DB, error) {
	return orm.OpenURL(databaseURL)
}

// OpenSQLite opens a Go-first SQLite database with Krewire's production pragmas.
func OpenSQLite(path string) (*orm.DB, error) {
	return sqlite.Open(path)
}

// OpenPostgres opens a PostgreSQL connection pool via pgx.
func OpenPostgres(dsn string) (*orm.DB, error) {
	return postgres.Open(dsn)
}

// OpenMySQL opens a MySQL connection pool.
func OpenMySQL(dsn string) (*orm.DB, error) {
	return mysql.Open(dsn)
}
