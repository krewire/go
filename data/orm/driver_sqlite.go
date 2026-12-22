package orm

import (
	"fmt"
	"net/url"
	"strings"
	"time"
)

const (
	// DefaultSQLiteInMemory is the sentinel DSN for an in-memory SQLite database.
	DefaultSQLiteInMemory = ":memory:"

	// DefaultSQLiteJournalMode is the default high-concurrency journal mode.
	DefaultSQLiteJournalMode = "WAL"

	// DefaultSQLiteBusyTimeout is the default wait timeout when database is locked.
	DefaultSQLiteBusyTimeout = 5 * time.Second

	// DefaultSQLiteDriverName is the fallback driver name for sqlite3.
	DefaultSQLiteDriverName = "sqlite3"
)

// SQLiteConfig contains connection and pragma options for SQLite databases.
type SQLiteConfig struct {
	Path            string        // File path or DefaultSQLiteInMemory (":memory:")
	InMemory        bool          // If true, forces DefaultSQLiteInMemory
	JournalMode     string        // e.g. DefaultSQLiteJournalMode ("WAL"), "DELETE", "TRUNCATE"
	ForeignKeys     bool          // Enables PRAGMA foreign_keys = ON (default: true)
	BusyTimeout     time.Duration // Lock timeout before returning busy (default: DefaultSQLiteBusyTimeout)
	DriverName      string        // Driver to use (default: DefaultSQLiteDriverName)
	TxLock          string        // BEGIN mode: "deferred", "immediate", or "exclusive" (default: driver default, deferred)
	Synchronous     string        // e.g. "NORMAL", "FULL", "OFF" (default: "NORMAL" in WAL mode)
	CacheSize       int           // Cache size in KiB (negative, e.g. -64000 = 64MB) or pages (positive)
	TempStore       string        // e.g. "MEMORY", "FILE"
	MmapSize        int64         // Maximum memory-mapped I/O address space size in bytes
	AutoVacuum      string        // e.g. "NONE", "FULL", "INCREMENTAL"
	MaxOpenConns    int
	MaxIdleConns    int
	ConnMaxLifetime time.Duration
	ConnMaxIdleTime time.Duration
}

// ModerncSQLiteDriverName is the database/sql name registered by the pure-Go
// modernc.org/sqlite driver (bundled by pkg.krewire.com/go/data/sqlite).
const ModerncSQLiteDriverName = "sqlite"

// FormatDSN generates a standard SQLite connection string with query pragmas.
//
// Every pragma is written as a "_<pragma>=<value>" parameter, the syntax
// mattn/go-sqlite3 (DriverName "sqlite3", the default) reads. modernc.org/sqlite
// (DriverName "sqlite") ignores those and only applies repeated
// "_pragma=<name>(<value>)" parameters, so for that driver the pragmas are
// emitted in that form as well. Both drivers honour _txlock.
func (c SQLiteConfig) FormatDSN() string {
	if c.InMemory || strings.TrimSpace(c.Path) == "" || c.Path == DefaultSQLiteInMemory {
		return DefaultSQLiteInMemory
	}

	type pragma struct{ name, value string }
	// busy_timeout comes first so the remaining pragmas already wait on a
	// locked database instead of failing with SQLITE_BUSY.
	var pragmas []pragma

	timeoutMs := int(DefaultSQLiteBusyTimeout.Milliseconds())
	if c.BusyTimeout > 0 {
		timeoutMs = int(c.BusyTimeout.Milliseconds())
	}
	pragmas = append(pragmas, pragma{"busy_timeout", fmt.Sprintf("%d", timeoutMs)})

	journal := strings.ToUpper(strings.TrimSpace(c.JournalMode))
	if journal == "" {
		journal = DefaultSQLiteJournalMode
	}
	pragmas = append(pragmas, pragma{"journal_mode", journal})

	if c.ForeignKeys || c.JournalMode == "" {
		pragmas = append(pragmas, pragma{"foreign_keys", "on"})
	}

	if syncMode := strings.ToUpper(strings.TrimSpace(c.Synchronous)); syncMode != "" {
		pragmas = append(pragmas, pragma{"synchronous", syncMode})
	}

	if c.CacheSize != 0 {
		pragmas = append(pragmas, pragma{"cache_size", fmt.Sprintf("%d", c.CacheSize)})
	}

	if temp := strings.ToUpper(strings.TrimSpace(c.TempStore)); temp != "" {
		pragmas = append(pragmas, pragma{"temp_store", temp})
	}

	if c.MmapSize > 0 {
		pragmas = append(pragmas, pragma{"mmap_size", fmt.Sprintf("%d", c.MmapSize)})
	}

	if autoVac := strings.ToUpper(strings.TrimSpace(c.AutoVacuum)); autoVac != "" {
		pragmas = append(pragmas, pragma{"auto_vacuum", autoVac})
	}

	params := url.Values{}
	modernc := strings.EqualFold(strings.TrimSpace(c.DriverName), ModerncSQLiteDriverName)
	for _, p := range pragmas {
		params.Set("_"+p.name, p.value)
		if modernc {
			params.Add("_pragma", p.name+"("+p.value+")")
		}
	}

	if lock := strings.ToLower(strings.TrimSpace(c.TxLock)); lock != "" {
		params.Set("_txlock", lock)
	}

	if strings.Contains(c.Path, "?") {
		return fmt.Sprintf("%s&%s", c.Path, params.Encode())
	}
	return fmt.Sprintf("%s?%s", c.Path, params.Encode())
}

// NewSQLite creates and opens a DB connection pool configured for SQLite.
func NewSQLite(config SQLiteConfig) (*DB, error) {
	driver := strings.TrimSpace(config.DriverName)
	if driver == "" {
		driver = DefaultSQLiteDriverName
	}

	dsn := config.FormatDSN()

	dbConfig := Config{
		DriverName:      driver,
		DSN:             dsn,
		MaxOpenConns:    config.MaxOpenConns,
		MaxIdleConns:    config.MaxIdleConns,
		ConnMaxLifetime: config.ConnMaxLifetime,
		ConnMaxIdleTime: config.ConnMaxIdleTime,
	}

	// SQLite in-memory databases must use a single connection pool so all queries share the in-memory schema.
	if config.InMemory || config.Path == ":memory:" {
		dbConfig.MaxOpenConns = 1
		dbConfig.MaxIdleConns = 1
	}

	return OpenWithConfig(dbConfig)
}
