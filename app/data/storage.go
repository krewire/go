package data

import (
	kfs "pkg.krewire.com/go/data/fs"
	"pkg.krewire.com/go/data/storage"
)

// Storage is re-exported from pkg.krewire.com/go/data/storage so apps stay decoupled from concrete backends.
type Storage = storage.Store

// NewLocalStorage constructs a traversal-safe local file storage rooted at root.
func NewLocalStorage(root string) (*storage.Local, error) {
	return storage.NewLocal(root, kfs.OS{})
}
