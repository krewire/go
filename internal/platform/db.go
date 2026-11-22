package platform

import (
	"context"
	"database/sql"
	"fmt"
	"strings"
	"time"

	// Database drivers registered for runtime selection via AUTH_DATABASE_DRIVER.
	_ "github.com/jackc/pgx/v5/stdlib"
	_ "modernc.org/sqlite"
)

const (
	// SQLite connection pool defaults.
	DefaultSQLiteMaxOpenConns    = 25
	DefaultSQLiteMaxIdleConns    = 5
	DefaultSQLiteConnMaxLifetime = 10 * time.Minute

	// Remote DB connection pool defaults.
	DefaultRemoteMaxOpenConns    = 25
	DefaultRemoteMaxIdleConns    = 10
	DefaultRemoteConnMaxIdleTime = 5 * time.Minute
	DefaultRemoteConnMaxLifetime = 30 * time.Minute
)

// SQLDriverName maps accepted driver aliases to registered driver names.
func SQLDriverName(driver string) string {
	switch strings.ToLower(strings.TrimSpace(driver)) {
	case "sqlite", "sqlite3":
		return "sqlite"
	case "pgx", "postgres", "postgresql":
		return "pgx"
	default:
		return driver
	}
}

// OpenDatabase opens and configures an SQL database connection pool.
func OpenDatabase(ctx context.Context, driver, dsn string) (*sql.DB, error) {
	name := SQLDriverName(driver)
	db, err := sql.Open(name, dsn)
	if err != nil {
		return nil, fmt.Errorf("open %s database: %w", name, err)
	}

	if strings.Contains(driver, "sqlite") {
		if dsn == ":memory:" || strings.Contains(dsn, "mode=memory") {
			db.SetMaxOpenConns(1)
		} else {
			db.SetMaxOpenConns(DefaultSQLiteMaxOpenConns)
			db.SetMaxIdleConns(DefaultSQLiteMaxIdleConns)
			db.SetConnMaxLifetime(DefaultSQLiteConnMaxLifetime)
		}

		pragmas := `
			PRAGMA journal_mode=WAL;
			PRAGMA busy_timeout=5000;
			PRAGMA foreign_keys=ON;
			PRAGMA synchronous=NORMAL;
		`
		if _, err := db.ExecContext(ctx, pragmas); err != nil {
			_ = db.Close()
			return nil, fmt.Errorf("apply sqlite pragmas: %w", err)
		}
	} else {
		db.SetMaxOpenConns(DefaultRemoteMaxOpenConns)
		db.SetMaxIdleConns(DefaultRemoteMaxIdleConns)
		db.SetConnMaxIdleTime(DefaultRemoteConnMaxIdleTime)
		db.SetConnMaxLifetime(DefaultRemoteConnMaxLifetime)
	}

	return db, nil
}
