// Package data provides a unified entry point for Krewire data access:
// ORM, schema builder, Go migrations, and caching. Subpackages remain available
// for backward compatibility.
package data

import (
	"pkg.krewire.com/go/data/cache"
	"pkg.krewire.com/go/data/orm"
	"pkg.krewire.com/go/data/orm/migrate"
	"pkg.krewire.com/go/data/orm/schema"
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
