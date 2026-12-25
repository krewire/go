// Package data provides a unified entry point for Krewire data access:
// ORM, schema builder, Go migrations, and caching. Subpackages remain available
// for backward compatibility.
package data

import (
	"context"

	"pkg.krewire.com/go/data/cache"
	"pkg.krewire.com/go/data/file"
	"pkg.krewire.com/go/data/orm"
	"pkg.krewire.com/go/data/orm/migrate"
	"pkg.krewire.com/go/data/orm/schema"
	"pkg.krewire.com/go/data/storage"
)

// ORM & query builder.
type (
	DB           = orm.DB
	QueryBuilder = orm.QueryBuilder
)

var (
	OpenDB          = orm.Open
	OpenDBForEnv    = orm.OpenForEnv
	OpenDBFromEnv   = orm.OpenFromEnv
	NewQueryBuilder = orm.NewQueryBuilder
)

// Migrations & schema builder.
type (
	GoMigration   = migrate.GoMigration
	SchemaBuilder = schema.Builder
	Blueprint     = schema.Blueprint
)

var (
	RegisterMigration = migrate.Register
	MigrateUpGo       = migrate.UpGo
	MigrateDownGo     = migrate.DownGo
)

// Cache.
type (
	Cache           = cache.Cache
	FileCache       = cache.FileCache
	FileCacheConfig = cache.FileCacheConfig
)

var (
	NewFileCache = cache.NewFileCache
)

// File I/O helpers (built on core/fs).
var (
	ReadFile               = file.Read
	WriteFile              = file.Write
	WriteFileAtomic        = file.WriteAtomic
	WriteFileStream        = file.WriteStream
	CopyFile               = file.Copy
	ReadFileContext        = file.ReadContext
	WriteFileContext       = file.WriteContext
	WriteFileAtomicContext = file.WriteAtomicContext
	CopyFileContext        = file.CopyContext
)

// Object & KV storage.
type (
	Store        = storage.Store
	ContextStore = storage.ContextStore
	LocalStore   = storage.Local
	KV           = storage.KV
	AtomicKV     = storage.AtomicKV
	MemoryKV     = storage.MemoryKV
	FileKV       = storage.FileKV
)

var (
	NewMemoryStore = storage.NewMemory
	NewMemoryKV    = storage.NewMemoryKV
	NewFileKV      = storage.NewFile
	StorageExists  = storage.Exists
	PutString      = storage.PutString
	GetString      = storage.GetString
)

func PutJSON[T any](ctx context.Context, s Store, key string, val T) error {
	return storage.PutJSON(ctx, s, key, val)
}

func GetJSON[T any](ctx context.Context, s Store, key string) (T, error) {
	return storage.GetJSON[T](ctx, s, key)
}

func KVPutJSON[T any](ctx context.Context, kv KV, key string, val T) error {
	return storage.KVPutJSON(ctx, kv, key, val)
}

func KVGetJSON[T any](ctx context.Context, kv KV, key string) (T, bool, error) {
	return storage.KVGetJSON[T](ctx, kv, key)
}
