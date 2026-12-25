package storage

import (
	"pkg.krewire.com/go/storage/file"
	"pkg.krewire.com/go/storage/fs"
)

// Filesystem abstraction re-exported from storage/fs.
type (
	FileSystem = fs.FileSystem
	OSFS       = fs.OS
	MemoryFS   = fs.Memory
)

var (
	NewMemoryFS = fs.NewMemory
	CleanPath   = fs.Clean
)

// Atomic file I/O helpers re-exported from storage/file.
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
