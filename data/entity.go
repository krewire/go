package data

import (
	"context"
	"database/sql"
)

// Db is a concise alias for DB.
type Db = DB

// Database defines the high-level persistence engine contract implemented by *DB.
type Database interface {
	Exec(ctx context.Context, query string, args ...any) (sql.Result, error)
	Query(ctx context.Context, query string, args ...any) (*sql.Rows, error)
	QueryRow(ctx context.Context, query string, args ...any) *sql.Row
	Model(v any) *Query
	Table(name string) *Query
	Transaction(ctx context.Context, fn func(tx *Tx) error) error
	Ping(ctx context.Context) error
	Close() error
}

// Model defines a persistence-mapped domain model with an explicit table name.
type Model interface {
	TableName() string
}

// Entity defines a domain entity with a uniquely identifiable primary key.
type Entity interface {
	EntityID() any
}

// TableEntity combines Entity and Model for persistence-aware domain entities.
type TableEntity interface {
	Entity
	Model
}

// BaseEntity embeds BaseModel and satisfies Entity via EntityID().
type BaseEntity struct {
	BaseModel
}

// EntityID returns the primary key of the entity.
func (e BaseEntity) EntityID() any {
	return e.ID
}

var (
	_ Database = (*DB)(nil)
	_ Entity   = BaseEntity{}
)
