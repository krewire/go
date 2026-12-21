// Package data composes pkg.krewire.com/go/data/cache and
// pkg.krewire.com/go/data/orm into clean, swappable data adapters for Krewire apps.
package data

import (
	"context"
	"fmt"
	"io/fs"
	"sort"
	"strings"
	"time"

	"pkg.krewire.com/go/data/cache"
	"pkg.krewire.com/go/data/orm"
)

// NewMemoryCache returns an in-memory cache.Cache backend.
func NewMemoryCache() cache.Cache {
	return cache.NewMemory()
}

// Cache is re-exported from pkg.krewire.com/go/data/cache so applications depend on
// the swappable port interface rather than a concrete vendor driver.
type Cache = cache.Cache

// MigrateFS applies embedded *.sql migration files (using "-- +up" / "-- +down"
// markers) in lexical order and tracks applied versions in schema_migrations.
func MigrateFS(ctx context.Context, db *orm.DB, fsys fs.FS) error {
	if _, err := db.Exec(ctx, `
CREATE TABLE IF NOT EXISTS schema_migrations (
  version    TEXT PRIMARY KEY,
  applied_at TEXT NOT NULL
)`); err != nil {
		return fmt.Errorf("data: create schema_migrations: %w", err)
	}

	entries, err := fs.Glob(fsys, "*.sql")
	if err != nil {
		return fmt.Errorf("data: list migrations: %w", err)
	}
	sort.Strings(entries)

	for _, name := range entries {
		var count int
		if err := db.QueryRow(ctx, `SELECT COUNT(1) FROM schema_migrations WHERE version = ?`, name).Scan(&count); err != nil {
			return fmt.Errorf("data: check migration %s: %w", name, err)
		}
		if count > 0 {
			continue
		}
		raw, err := fs.ReadFile(fsys, name)
		if err != nil {
			return fmt.Errorf("data: read migration %s: %w", name, err)
		}
		upSQL := extractUpSQL(string(raw))
		if strings.TrimSpace(upSQL) == "" {
			continue
		}
		if _, err := db.Exec(ctx, upSQL); err != nil {
			return fmt.Errorf("data: apply migration %s: %w", name, err)
		}
		if _, err := db.Exec(ctx, `INSERT INTO schema_migrations (version, applied_at) VALUES (?, ?)`, name, time.Now().UTC().Format(time.RFC3339)); err != nil {
			return fmt.Errorf("data: record migration %s: %w", name, err)
		}
	}
	return nil
}

func extractUpSQL(content string) string {
	idx := strings.Index(content, "-- +up")
	if idx >= 0 {
		content = content[idx+len("-- +up"):]
	}
	if downIdx := strings.Index(content, "-- +down"); downIdx >= 0 {
		content = content[:downIdx]
	}
	return strings.TrimSpace(content)
}
