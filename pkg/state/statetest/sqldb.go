package statetest

import (
	"database/sql"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

// SQLDatabase opens raw database handles of one SQL engine for integration
// tests of the persistent stores (one-time tokens, audit ledger,
// delegations).
type SQLDatabase struct {
	Name   string
	Driver string
	// Open returns a handle on a fresh, empty database (a temporary SQLite
	// file or a new PostgreSQL schema). It skips the test when the engine
	// is not available.
	Open func(t testing.TB) *sql.DB
	// Reopen returns another, independent handle on the database of the
	// latest Open: a second replica, or the same process after a restart
	// once the first handle is closed.
	Reopen func(t testing.TB) *sql.DB
}

// SQLDatabases returns SQLite (always) and PostgreSQL (when
// AUTH_TEST_POSTGRES_DSN is set).
func SQLDatabases() []SQLDatabase {
	return []SQLDatabase{SQLiteDatabase(), PostgresDatabase()}
}

// SQLiteDatabase opens WAL-mode SQLite files with a busy timeout, as a
// deployment sharing one file between processes would.
func SQLiteDatabase() SQLDatabase {
	var path string
	open := func(t testing.TB) *sql.DB {
		db, err := sql.Open("sqlite", "file:"+path+"?_pragma=busy_timeout(10000)&_pragma=journal_mode(WAL)")
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { _ = db.Close() })
		return db
	}
	return SQLDatabase{
		Name:   "sqlite",
		Driver: "sqlite",
		Open: func(t testing.TB) *sql.DB {
			path = filepath.Join(t.TempDir(), "auth.db")
			return open(t)
		},
		Reopen: open,
	}
}

var pgSchemaSeq atomic.Int64

// PostgresDatabase opens a new schema per Open on AUTH_TEST_POSTGRES_DSN
// and drops it when the test ends.
func PostgresDatabase() SQLDatabase {
	var schema string
	open := func(t testing.TB) *sql.DB {
		dsn := os.Getenv("AUTH_TEST_POSTGRES_DSN")
		sep := "?"
		if strings.Contains(dsn, "?") {
			sep = "&"
		}
		db, err := sql.Open("pgx", dsn+sep+"search_path="+schema)
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { _ = db.Close() })
		return db
	}
	return SQLDatabase{
		Name:   "postgres",
		Driver: "pgx",
		Open: func(t testing.TB) *sql.DB {
			dsn := os.Getenv("AUTH_TEST_POSTGRES_DSN")
			if dsn == "" {
				t.Skip("PostgreSQL skipped: set AUTH_TEST_POSTGRES_DSN")
			}
			schema = fmt.Sprintf("auth_it_%d_%d", time.Now().UnixNano(), pgSchemaSeq.Add(1))
			admin, err := sql.Open("pgx", dsn)
			if err != nil {
				t.Fatal(err)
			}
			defer admin.Close()
			if _, err := admin.Exec("CREATE SCHEMA " + schema); err != nil {
				t.Fatal(err)
			}
			s := schema
			t.Cleanup(func() {
				if a, err := sql.Open("pgx", dsn); err == nil {
					_, _ = a.Exec("DROP SCHEMA " + s + " CASCADE")
					_ = a.Close()
				}
			})
			return open(t)
		},
		Reopen: open,
	}
}
