package data

import (
	"context"
	"database/sql"
	"fmt"
	"log/slog"
	"reflect"
	"strings"
	"sync"
	"time"

	"pkg.krewire.com/go/core/errors"
)

// Default pool limits enforce bounded resource usage (Pillar 2: Sustainable).
const (
	// DefaultMaxOpenConns is the default ceiling on open connections in the pool.
	DefaultMaxOpenConns = 25

	// DefaultMaxIdleConns is the default number of idle connections maintained.
	DefaultMaxIdleConns = 5

	// DefaultConnMaxLifetime is the default maximum duration a connection may be reused.
	DefaultConnMaxLifetime = 5 * time.Minute

	// DefaultConnMaxIdleTime is the default maximum idle time before closing an idle connection.
	DefaultConnMaxIdleTime = 1 * time.Minute
)

// Config defines connection pool parameters and driver configuration.
type Config struct {
	DriverName      string
	DSN             string
	MaxOpenConns    int
	MaxIdleConns    int
	ConnMaxLifetime time.Duration
	ConnMaxIdleTime time.Duration
}

// DB represents a database connection pool with multi-driver dialect support.
type DB struct {
	sqlDB              *sql.DB
	dialect            Dialect
	driver             string
	logger             *slog.Logger
	slowQueryThreshold time.Duration
	morphMu            sync.RWMutex
	morphTargets       map[string]reflect.Type
	obsMu              sync.RWMutex
	observers          *ObserverRegistry
}

// RegisterMorphTargets registers polymorphic type names (e.g. "posts" -> &Post{})
// for N+1 batch preloading of morph_to associations on this DB instance.
func (db *DB) RegisterMorphTargets(targets map[string]any) {
	if db == nil || len(targets) == 0 {
		return
	}
	db.morphMu.Lock()
	defer db.morphMu.Unlock()
	if db.morphTargets == nil {
		db.morphTargets = make(map[string]reflect.Type, len(targets))
	}
	for k, model := range targets {
		t := reflect.TypeOf(model)
		for t != nil && t.Kind() == reflect.Ptr {
			t = t.Elem()
		}
		if t != nil && t.Kind() == reflect.Struct {
			db.morphTargets[strings.ToLower(strings.TrimSpace(k))] = t
		}
	}
}

func (db *DB) lookupMorphTarget(typeName string) (reflect.Type, bool) {
	if db == nil {
		return nil, false
	}
	db.morphMu.RLock()
	defer db.morphMu.RUnlock()
	t, ok := db.morphTargets[strings.ToLower(strings.TrimSpace(typeName))]
	return t, ok
}

// Open creates a new DB connection pool using a registered sql driver name and DSN.
func Open(driverName, dsn string) (*DB, error) {
	return OpenWithConfig(Config{
		DriverName: driverName,
		DSN:        dsn,
	})
}

// OpenWithConfig creates a DB instance with custom pool configuration.
func OpenWithConfig(config Config) (*DB, error) {
	driverName := strings.TrimSpace(config.DriverName)
	if driverName == "" {
		return nil, errs.UsageError("orm: driver name is required")
	}

	sqlDB, err := sql.Open(driverName, config.DSN)
	if err != nil {
		return nil, errs.FailureError(fmt.Sprintf("orm: failed to open driver %s: %v", driverName, err))
	}

	maxOpen := config.MaxOpenConns
	if maxOpen <= 0 {
		maxOpen = DefaultMaxOpenConns
	}
	sqlDB.SetMaxOpenConns(maxOpen)

	maxIdle := config.MaxIdleConns
	if maxIdle <= 0 {
		maxIdle = DefaultMaxIdleConns
	}
	sqlDB.SetMaxIdleConns(maxIdle)

	connMaxLifetime := config.ConnMaxLifetime
	if connMaxLifetime <= 0 {
		connMaxLifetime = DefaultConnMaxLifetime
	}
	sqlDB.SetConnMaxLifetime(connMaxLifetime)

	connMaxIdleTime := config.ConnMaxIdleTime
	if connMaxIdleTime <= 0 {
		connMaxIdleTime = DefaultConnMaxIdleTime
	}
	sqlDB.SetConnMaxIdleTime(connMaxIdleTime)

	dialect := GetDialect(driverName)

	return &DB{
		sqlDB:   sqlDB,
		dialect: dialect,
		driver:  driverName,
	}, nil
}

// New wraps an existing standard *sql.DB instance with a dialect.
func New(sqlDB *sql.DB, driverName string) *DB {
	return &DB{
		sqlDB:   sqlDB,
		dialect: GetDialect(driverName),
		driver:  driverName,
	}
}

// Close releases connection pool resources.
func (db *DB) Close() error {
	if db.sqlDB == nil {
		return nil
	}
	return db.sqlDB.Close()
}

// SQLDB returns the underlying *sql.DB.
func (db *DB) SQLDB() *sql.DB {
	return db.sqlDB
}

// Dialect returns the active database dialect.
func (db *DB) Dialect() Dialect {
	return db.dialect
}

// Ping verifies a connection to the database is still alive.
func (db *DB) Ping(ctx context.Context) error {
	if db.sqlDB == nil {
		return errs.FailureError("orm: database connection is nil")
	}
	return db.sqlDB.PingContext(ctx)
}

// Exec executes a query without returning rows.
func (db *DB) Exec(ctx context.Context, query string, args ...interface{}) (sql.Result, error) {
	if db.sqlDB == nil {
		return nil, errs.FailureError("orm: database connection is nil")
	}
	return db.sqlDB.ExecContext(ctx, query, args...)
}

// Query executes a query that returns rows.
func (db *DB) Query(ctx context.Context, query string, args ...interface{}) (*sql.Rows, error) {
	if db.sqlDB == nil {
		return nil, errs.FailureError("orm: database connection is nil")
	}
	return db.sqlDB.QueryContext(ctx, query, args...)
}

// QueryRow executes a query that is expected to return at most one row.
func (db *DB) QueryRow(ctx context.Context, query string, args ...interface{}) *sql.Row {
	if db.sqlDB == nil {
		return nil
	}
	return db.sqlDB.QueryRowContext(ctx, query, args...)
}

// Tx represents an active database transaction.
type Tx struct {
	sqlTx   *sql.Tx
	dialect Dialect
	db      *DB
}

// Begin starts a transaction with the driver's default options.
func (db *DB) Begin(ctx context.Context) (*Tx, error) {
	return db.BeginTx(ctx, nil)
}

// BeginTx starts a transaction with explicit isolation and read-only options.
// A nil opts uses the driver defaults, exactly like Begin.
func (db *DB) BeginTx(ctx context.Context, opts *sql.TxOptions) (*Tx, error) {
	if db.sqlDB == nil {
		return nil, errs.FailureError("orm: database connection is nil")
	}
	tx, err := db.sqlDB.BeginTx(ctx, opts)
	if err != nil {
		return nil, errs.FailureError(fmt.Sprintf("orm: failed to begin transaction: %v", err))
	}
	return &Tx{sqlTx: tx, dialect: db.dialect, db: db}, nil
}

// Dialect returns the dialect of the database the transaction runs on.
func (tx *Tx) Dialect() Dialect {
	return tx.dialect
}

// SQLTx returns the underlying *sql.Tx for APIs that need the standard type.
func (tx *Tx) SQLTx() *sql.Tx {
	return tx.sqlTx
}

// Exec executes a statement without returning rows inside the transaction.
// Placeholders follow the dialect (`?` for SQLite and MySQL, `$1` for
// PostgreSQL).
func (tx *Tx) Exec(ctx context.Context, query string, args ...interface{}) (sql.Result, error) {
	if tx.sqlTx == nil {
		return nil, errs.FailureError("orm: transaction is nil")
	}
	return tx.sqlTx.ExecContext(ctx, query, args...)
}

// Query executes a query that returns rows inside the transaction.
func (tx *Tx) Query(ctx context.Context, query string, args ...interface{}) (*sql.Rows, error) {
	if tx.sqlTx == nil {
		return nil, errs.FailureError("orm: transaction is nil")
	}
	return tx.sqlTx.QueryContext(ctx, query, args...)
}

// QueryRow executes a query that is expected to return at most one row inside
// the transaction. It returns nil when the transaction is nil, mirroring
// DB.QueryRow.
func (tx *Tx) QueryRow(ctx context.Context, query string, args ...interface{}) *sql.Row {
	if tx.sqlTx == nil {
		return nil
	}
	return tx.sqlTx.QueryRowContext(ctx, query, args...)
}

// Commit commits the transaction.
func (tx *Tx) Commit() error {
	if tx.sqlTx == nil {
		return errs.FailureError("orm: transaction is nil")
	}
	return tx.sqlTx.Commit()
}

// Rollback aborts the transaction.
func (tx *Tx) Rollback() error {
	if tx.sqlTx == nil {
		return errs.FailureError("orm: transaction is nil")
	}
	return tx.sqlTx.Rollback()
}

// Table creates a Query scoped to a table name within this transaction.
func (tx *Tx) Table(name string) *Query {
	var db *DB
	if tx != nil {
		db = tx.db
	}
	q := newQuery(db, name, nil)
	q.tx = tx
	if tx != nil && tx.dialect != nil {
		q.builder = NewQueryBuilder(tx.dialect).Table(name)
	}
	return q
}

// Raw creates a raw SQL query scoped to this transaction.
func (tx *Tx) Raw(query string, args ...interface{}) *RawQuery {
	var db *DB
	if tx != nil {
		db = tx.db
	}
	return &RawQuery{
		db:   db,
		tx:   tx,
		ctx:  context.Background(),
		sql:  query,
		args: args,
	}
}

// Model creates a Query scoped to a Go model struct within this transaction.
func (tx *Tx) Model(v interface{}) *Query {
	tm, _ := ParseModel(v)
	tableName := ""
	if tm != nil {
		tableName = tm.TableName
	}
	q := tx.Table(tableName)
	q.model = v
	q.tm = tm
	return q
}

// Transaction runs a closure within a transaction, committing on success or rolling back on error/panic.
func (db *DB) Transaction(ctx context.Context, fn func(tx *Tx) error) (err error) {
	tx, err := db.Begin(ctx)
	if err != nil {
		return err
	}

	defer func() {
		if p := recover(); p != nil {
			_ = tx.Rollback()
			panic(p)
		} else if err != nil {
			_ = tx.Rollback()
		} else {
			err = tx.Commit()
		}
	}()

	err = fn(tx)
	return err
}

// Table creates a Query scoped to a table name.
func (db *DB) Table(name string) *Query {
	return newQuery(db, name, nil)
}

// Model creates a Query scoped to a Go model struct.
func (db *DB) Model(v interface{}) *Query {
	tm, _ := ParseModel(v)
	tableName := ""
	if tm != nil {
		tableName = tm.TableName
	}
	return newQuery(db, tableName, v)
}

// Raw creates a raw SQL query scoped to this database.
func (db *DB) Raw(query string, args ...interface{}) *RawQuery {
	return &RawQuery{
		db:   db,
		ctx:  context.Background(),
		sql:  query,
		args: args,
	}
}
