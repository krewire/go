// Package sqlite bundles a Go-first SQLite driver for pkg/orm.
//
// Importing this package registers modernc.org/sqlite under the driver name
// "sqlite" (no cgo, so CGO_ENABLED=0 cross-compiles keep working) and offers
// Open and DSN helpers with production-friendly defaults:
//
//   - journal_mode=WAL: readers do not block the writer;
//   - foreign_keys=on: REFERENCES clauses are enforced;
//   - busy_timeout=5000: a locked database is retried for 5s instead of
//     failing at once with "database is locked";
//   - _txlock=immediate: BEGIN takes the write lock up front, so busy_timeout
//     also covers transactions that read before they write;
//   - synchronous=NORMAL: zero data loss in WAL mode while maximizing disk IOPS;
//   - cache_size=-64000: 64 MB thread-safe in-memory page cache;
//   - temp_store=MEMORY: transient sorting and indices reside in memory.
//
// The driver is opt-in: pkg/orm itself never imports it, so programs that use
// another database do not link SQLite.
package sqlite

import (
	"fmt"
	"strings"
	"time"

	"pkg.krewire.com/go/data"

	_ "modernc.org/sqlite" // registers the "sqlite" database/sql driver
)

// DriverName is the database/sql driver name registered by this package.
const DriverName = "sqlite"

// DefaultTxLock is the BEGIN mode Config applies when TxLock is empty.
const DefaultTxLock = "immediate"

// CheckpointMode defines the WAL checkpoint mode.
type CheckpointMode string

const (
	// CheckpointPassive checkpoints as many frames as possible without blocking.
	CheckpointPassive CheckpointMode = "PASSIVE"

	// CheckpointFull blocks until all current readers finish and checkpoints all frames.
	CheckpointFull CheckpointMode = "FULL"

	// CheckpointRestart blocks like FULL and ensures subsequent writers start at frame 1.
	CheckpointRestart CheckpointMode = "RESTART"

	// CheckpointTruncate blocks, checkpoints everything, and truncates the WAL file to 0 bytes.
	CheckpointTruncate CheckpointMode = "TRUNCATE"
)

// Config returns the orm.SQLiteConfig for path with standard safe defaults:
// the bundled driver, WAL, foreign keys on, a 5s busy timeout, and immediate
// transactions. Adjust the returned value before passing it to OpenConfig.
// A path of "" or ":memory:" selects a private in-memory database.
func Config(path string) data.SQLiteConfig {
	return data.SQLiteConfig{
		Path:            path,
		JournalMode:     "WAL",
		ForeignKeys:     true,
		DriverName:      DriverName,
		TxLock:          DefaultTxLock,
		BusyTimeout:     5 * time.Second,
		Synchronous:     "NORMAL",
		MaxOpenConns:    10,
		MaxIdleConns:    5,
		ConnMaxLifetime: 10 * time.Minute,
		ConnMaxIdleTime: 2 * time.Minute,
	}
}

// ProductionConfig returns an enterprise-tuned orm.SQLiteConfig:
// WAL mode, synchronous NORMAL, 64MB memory page cache, in-memory temp tables,
// 256MB memory-mapped I/O, and incremental auto-vacuum.
func ProductionConfig(path string) data.SQLiteConfig {
	config := Config(path)
	config.CacheSize = -64000           // 64 MB page cache
	config.TempStore = "MEMORY"         // memory temp store
	config.MmapSize = 256 * 1024 * 1024 // 256 MB mmap
	config.AutoVacuum = "INCREMENTAL"
	return config
}

// DSN returns the connection string for path with the defaults of Config,
// for use with orm.Open(sqlite.DriverName, dsn) or database/sql directly.
func DSN(path string) string {
	return Config(path).FormatDSN()
}

// Open opens (creating it when missing) the SQLite database at path with the
// defaults of Config.
func Open(path string) (*data.DB, error) {
	return OpenConfig(Config(path))
}

// OpenProduction opens a SQLite database optimized for heavy production workloads.
func OpenProduction(path string) (*data.DB, error) {
	return OpenConfig(ProductionConfig(path))
}

// OpenConfig opens a SQLite database from config. An empty DriverName selects the
// bundled driver; an empty TxLock selects DefaultTxLock.
// It appends modernc.org/sqlite "_pragma=" DSN parameters so every pooled
// connection receives the configured PRAGMAs.
func OpenConfig(config data.SQLiteConfig) (*data.DB, error) {
	if strings.TrimSpace(config.DriverName) == "" {
		config.DriverName = DriverName
	}
	if strings.TrimSpace(config.TxLock) == "" {
		config.TxLock = DefaultTxLock
	}
	return data.NewSQLite(withModerncPragmas(config))
}

func withModerncPragmas(config data.SQLiteConfig) data.SQLiteConfig {
	if config.InMemory || strings.TrimSpace(config.Path) == "" || config.Path == data.DefaultSQLiteInMemory {
		return config
	}
	var pragmas []string
	if j := strings.ToUpper(strings.TrimSpace(config.JournalMode)); j != "" {
		pragmas = append(pragmas, "_pragma=journal_mode("+j+")")
	} else {
		pragmas = append(pragmas, "_pragma=journal_mode("+data.DefaultSQLiteJournalMode+")")
	}
	if config.ForeignKeys || config.JournalMode == "" {
		pragmas = append(pragmas, "_pragma=foreign_keys(1)")
	}
	timeoutMs := int(data.DefaultSQLiteBusyTimeout.Milliseconds())
	if config.BusyTimeout > 0 {
		timeoutMs = int(config.BusyTimeout.Milliseconds())
	}
	pragmas = append(pragmas, fmt.Sprintf("_pragma=busy_timeout(%d)", timeoutMs))
	if s := strings.ToUpper(strings.TrimSpace(config.Synchronous)); s != "" {
		pragmas = append(pragmas, "_pragma=synchronous("+s+")")
	}
	if config.CacheSize != 0 {
		pragmas = append(pragmas, fmt.Sprintf("_pragma=cache_size(%d)", config.CacheSize))
	}
	if t := strings.ToUpper(strings.TrimSpace(config.TempStore)); t != "" {
		pragmas = append(pragmas, "_pragma=temp_store("+t+")")
	}
	if config.MmapSize > 0 {
		pragmas = append(pragmas, fmt.Sprintf("_pragma=mmap_size(%d)", config.MmapSize))
	}
	if av := strings.ToUpper(strings.TrimSpace(config.AutoVacuum)); av != "" {
		pragmas = append(pragmas, "_pragma=auto_vacuum("+av+")")
	}
	if len(pragmas) > 0 {
		sep := "?"
		if strings.Contains(config.Path, "?") {
			sep = "&"
		}
		config.Path = config.Path + sep + strings.Join(pragmas, "&")
	}
	return config
}
