package data

import (
	"context"
	"os"
	"path/filepath"
	"strings"
)

// OpenForEnv opens SQLite for local environments ("local" or empty) and
// PostgreSQL ("pgx") for "staging" or "production" environments.
func OpenForEnv(ctx context.Context, env, sqliteDSN, postgresDSN string) (*DB, error) {
	mode := strings.ToLower(strings.TrimSpace(env))
	if mode == "staging" || mode == "production" || mode == "prod" {
		db, err := Open("pgx", postgresDSN)
		if err != nil {
			return nil, err
		}
		if err := db.Ping(ctx); err != nil {
			_ = db.Close()
			return nil, err
		}
		return db, nil
	}

	if sqliteDSN != "" && !strings.HasPrefix(sqliteDSN, ":memory:") && !strings.HasPrefix(sqliteDSN, "file:") {
		if dir := filepath.Dir(sqliteDSN); dir != "" && dir != "." {
			_ = os.MkdirAll(dir, 0o755)
		}
	}
	db, err := Open("sqlite", sqliteDSN)
	if err != nil {
		return nil, err
	}
	if err := db.Ping(ctx); err != nil {
		_ = db.Close()
		return nil, err
	}
	return db, nil
}

// OpenFromEnv resolves the environment from APP_ENV / KREWIRE_ENV (defaulting
// to "local" when neither is set) and opens SQLite for local or PostgreSQL for
// staging/production using <PREFIX>_DATABASE_DSN (or DATABASE_URL).
func OpenFromEnv(ctx context.Context, prefix, defaultSQLiteDSN string) (*DB, error) {
	env := strings.TrimSpace(os.Getenv("APP_ENV"))
	if env == "" {
		env = strings.TrimSpace(os.Getenv("KREWIRE_ENV"))
	}
	p := strings.ToUpper(strings.TrimSpace(prefix))
	dsn := ""
	if p != "" {
		dsn = strings.TrimSpace(os.Getenv(p + "_DATABASE_DSN"))
	}
	if dsn == "" {
		dsn = strings.TrimSpace(os.Getenv("DATABASE_URL"))
	}
	sqliteDSN := defaultSQLiteDSN
	if (env == "" || strings.EqualFold(env, "local")) && dsn != "" {
		sqliteDSN = dsn
	}
	return OpenForEnv(ctx, env, sqliteDSN, dsn)
}
