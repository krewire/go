package data

import (
	orm "pkg.krewire.com/go/data"
	repo "pkg.krewire.com/go/data/repository"
)

// Core persistence contracts re-exported for vertical application modules.
type (
	DB               = orm.DB
	Db               = orm.Db
	Database         = orm.Database
	Tx               = orm.Tx
	Query            = orm.Query
	DataModel        = orm.Model
	Entity           = orm.Entity
	TableEntity      = orm.TableEntity
	BaseModel        = orm.BaseModel
	BaseEntity       = orm.BaseEntity
	Observer         = orm.Observer
	BaseObserver     = orm.BaseObserver
	ObserverRegistry = orm.ObserverRegistry

	Repository[T any]     = repo.Repository[T]
	BaseRepository[T any] = repo.BaseRepository[T]
	Pagination[T any]     = repo.Pagination[T]
)

var NewObserverRegistry = orm.NewObserverRegistry

// NewRepository constructs a generic BaseRepository[T] backed by db.
func NewRepository[T any](db *DB, table ...string) *BaseRepository[T] {
	return repo.New[T](db, table...)
}
