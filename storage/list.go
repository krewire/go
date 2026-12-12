package storage

import (
	"errors"
	"io/fs"
	"os"
	"path"
	"sort"
	"strings"

	kfs "github.com/krewire/krewire/fs"
)

// Lister is implemented by stores that can enumerate keys under a prefix,
// which orphan cleanup needs.
type Lister interface {
	List(prefix string) ([]ObjectInfo, error)
}

// List implements Lister for the in-memory store.
func (m *MemoryStore) List(prefix string) ([]ObjectInfo, error) {
	m.mu.RLock()
	defer m.mu.RUnlock()
	var out []ObjectInfo
	for k, o := range m.items {
		if strings.HasPrefix(k, prefix) {
			out = append(out, ObjectInfo{Key: k, Size: int64(len(o.data)), Mode: 0o644, ModTime: o.modTime})
		}
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Key < out[j].Key })
	return out, nil
}

// List implements Lister for a Local store on the host filesystem. It walks
// through an os.Root, so symlinks cannot lead outside Root.
func (s *Local) List(prefix string) ([]ObjectInfo, error) {
	if _, ok := s.FS.(kfs.OS); !ok {
		return nil, errors.ErrUnsupported
	}
	dir := strings.TrimSuffix(prefix, "/")
	if dir == "" {
		dir = "."
	} else if err := ValidateKey(dir); err != nil {
		return nil, err
	}
	root, err := os.OpenRoot(s.Root)
	if err != nil {
		return nil, errors.New("storage: open local root failed")
	}
	defer root.Close()
	var out []ObjectInfo
	err = fs.WalkDir(root.FS(), dir, func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			if errors.Is(err, fs.ErrNotExist) {
				return fs.SkipAll
			}
			return err
		}
		if !d.Type().IsRegular() || strings.HasPrefix(path.Base(p), ".") {
			return nil
		}
		info, err := d.Info()
		if err != nil {
			return err
		}
		out = append(out, ObjectInfo{Key: p, Size: info.Size(), Mode: info.Mode(), ModTime: info.ModTime()})
		return nil
	})
	return out, err
}

var (
	_ Lister = (*MemoryStore)(nil)
	_ Lister = (*Local)(nil)
)
