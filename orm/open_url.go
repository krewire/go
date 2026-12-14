package orm

import (
	"database/sql"
	"fmt"
	"net/url"
	"slices"
	"strings"

	"github.com/krewire/krewire/errs"
)

// ParseDatabaseURL parses a Laravel-style database URL (e.g. "sqlite:app.db",
// "sqlite::memory:", "postgres://user:pass@localhost:5432/app", or
// "mysql://user:pass@localhost:3306/app") into a Config suitable for OpenWithConfig.
func ParseDatabaseURL(rawURL string) (Config, error) {
	u := strings.TrimSpace(rawURL)
	if u == "" {
		return Config{}, errs.UsageError("orm: database URL is required")
	}

	lower := strings.ToLower(u)
	switch {
	case strings.HasPrefix(lower, "sqlite3:"):
		dsn := strings.TrimPrefix(u[len("sqlite3:"):], "//")
		if dsn == "" {
			dsn = DefaultSQLiteInMemory
		}
		return Config{DriverName: pickDriver("sqlite", "sqlite3"), DSN: dsn}, nil

	case strings.HasPrefix(lower, "sqlite:"):
		dsn := strings.TrimPrefix(u[len("sqlite:"):], "//")
		if dsn == "" {
			dsn = DefaultSQLiteInMemory
		}
		return Config{DriverName: pickDriver("sqlite", "sqlite3"), DSN: dsn}, nil

	case strings.HasPrefix(lower, "postgres://") || strings.HasPrefix(lower, "postgresql://") || strings.HasPrefix(lower, "pgx://"):
		dsn := u
		if strings.HasPrefix(lower, "pgx://") {
			dsn = "postgres://" + u[len("pgx://"):]
		}
		return Config{DriverName: pickDriver("pgx", "postgres"), DSN: dsn}, nil

	case strings.HasPrefix(lower, "mysql://"):
		dsn, err := mysqlURLToDSN(u)
		if err != nil {
			return Config{}, err
		}
		return Config{DriverName: "mysql", DSN: dsn}, nil

	default:
		return Config{}, errs.UsageError(fmt.Sprintf("orm: unsupported database URL scheme in %q", rawURL))
	}
}

// OpenURL opens a database connection pool from a single database URL.
// It expects the matching database/sql driver (e.g. via hub/sqlite, hub/postgres,
// hub/mysql, or hub/db) to be registered.
func OpenURL(rawURL string) (*DB, error) {
	cfg, err := ParseDatabaseURL(rawURL)
	if err != nil {
		return nil, err
	}
	return OpenWithConfig(cfg)
}

func pickDriver(preferred, fallback string) string {
	drivers := sql.Drivers()
	if slices.Contains(drivers, preferred) {
		return preferred
	}
	if fallback != "" && slices.Contains(drivers, fallback) {
		return fallback
	}
	return preferred
}

func mysqlURLToDSN(rawURL string) (string, error) {
	parsed, err := url.Parse(rawURL)
	if err != nil {
		return "", errs.UsageError(fmt.Sprintf("orm: invalid mysql URL: %v", err))
	}
	var auth string
	if parsed.User != nil {
		user := parsed.User.Username()
		if pass, ok := parsed.User.Password(); ok {
			auth = user + ":" + pass + "@"
		} else {
			auth = user + "@"
		}
	}
	host := parsed.Host
	if host == "" {
		host = "127.0.0.1:3306"
	} else if !strings.Contains(host, ":") {
		host += ":3306"
	}
	dbName := strings.TrimPrefix(parsed.Path, "/")
	dsn := fmt.Sprintf("%stcp(%s)/%s", auth, host, dbName)
	if parsed.RawQuery != "" {
		dsn += "?" + parsed.RawQuery
	}
	return dsn, nil
}
