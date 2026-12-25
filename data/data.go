// Package data provides a single unified entry point for all Krewire
// persistence: Database/ORM, migrations, schema builder, filesystem (fs),
// atomic file I/O (file), object/KV storage (storage), and media (media).
package data

import (
	"context"

	"pkg.krewire.com/go/data/file"
	"pkg.krewire.com/go/data/fs"
	"pkg.krewire.com/go/data/orm"
	"pkg.krewire.com/go/data/orm/migrate"
	"pkg.krewire.com/go/data/orm/repository"
	"pkg.krewire.com/go/data/orm/schema"
	"pkg.krewire.com/go/data/storage"
)

// ORM, models, repositories, & query builder.
type (
	DB           = orm.DB
	QueryBuilder = orm.QueryBuilder
	BaseModel    = orm.BaseModel
	Timestamps   = orm.Timestamps
	SoftDeletes  = orm.SoftDeletes

	Repository[T any]     = repository.Repository[T]
	BaseRepository[T any] = repository.BaseRepository[T]
	Pagination[T any]     = repository.Pagination[T]
)

var (
	OpenDB          = orm.Open
	OpenDBForEnv    = orm.OpenForEnv
	OpenDBFromEnv   = orm.OpenFromEnv
	NewQueryBuilder = orm.NewQueryBuilder
)

// NewRepository constructs a generic BaseRepository for entity type T.
func NewRepository[T any](db *DB, table ...string) *BaseRepository[T] {
	return repository.New[T](db, table...)
}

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

// Filesystem abstraction.
type (
	FileSystem = fs.FileSystem
	OSFS       = fs.OS
	MemoryFS   = fs.Memory
)

var (
	NewMemoryFS = fs.NewMemory
	CleanPath   = fs.Clean
)

// Atomic file I/O.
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
