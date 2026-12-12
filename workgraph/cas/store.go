package cas

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"sync/atomic"
	"time"
)

// DefaultDir is the cache root relative to a project.
const DefaultDir = ".krew/cache"

// DefaultQuota is the default disk quota enforced by Prune (contracts §8).
const DefaultQuota int64 = 2 << 30

// ActionSchema versions the action entry format.
const ActionSchema = "krew-cas-action/v1"

// Lookup errors.
var (
	ErrMiss    = errors.New("cas: miss")
	ErrCorrupt = errors.New("cas: corrupt entry")
)

// Store is a CAS rooted at Dir: blobs under cas/{h[0:2]}/{h[2:4]}/{h},
// actions under ac/{k[0:2]}/{k[2:4]}/{k}.json.
type Store struct {
	Dir          string
	hits, misses atomic.Uint64
}

// Open returns a store rooted at dir, creating it if needed.
func Open(dir string) (*Store, error) {
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return nil, err
	}
	return &Store{Dir: dir}, nil
}

func shard(base, name string) string {
	return filepath.Join(base, name[:2], name[2:4], name)
}

// Path returns the object path for d.
func (s *Store) Path(d Digest) string { return shard(filepath.Join(s.Dir, "cas"), string(d)) }

func (s *Store) actionPath(key string) (string, error) {
	if !Digest(key).valid() {
		return "", fmt.Errorf("cas: invalid action key %q", key)
	}
	return shard(filepath.Join(s.Dir, "ac"), key) + ".json", nil
}

// Has reports whether the blob d is stored.
func (s *Store) Has(d Digest) bool {
	if !d.valid() {
		return false
	}
	_, err := os.Stat(s.Path(d))
	return err == nil
}

// Put stores the content of r and returns its digest. Executable content
// (exec true) is stored 0555, everything else 0444; objects are immutable.
func (s *Store) Put(r io.Reader, exec bool) (Digest, int64, error) {
	tmpDir := filepath.Join(s.Dir, "tmp")
	if err := os.MkdirAll(tmpDir, 0o755); err != nil {
		return "", 0, err
	}
	tmp, err := os.CreateTemp(tmpDir, "put-*")
	if err != nil {
		return "", 0, err
	}
	defer os.Remove(tmp.Name())
	d, n, err := digestReader(io.TeeReader(r, tmp))
	if cerr := tmp.Close(); err == nil {
		err = cerr
	}
	if err != nil {
		return "", n, err
	}
	p := s.Path(d)
	if _, err := os.Stat(p); err == nil {
		return d, n, nil // already stored; content is identical by address
	}
	mode := os.FileMode(0o444)
	if exec {
		mode = 0o555
	}
	if err := os.Chmod(tmp.Name(), mode); err != nil {
		return "", n, err
	}
	if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
		return "", n, err
	}
	return d, n, os.Rename(tmp.Name(), p)
}

// PutFile stores the file at path, preserving its executable bit.
func (s *Store) PutFile(path string) (Digest, int64, error) {
	f, err := os.Open(path)
	if err != nil {
		return "", 0, err
	}
	defer f.Close()
	st, err := f.Stat()
	if err != nil {
		return "", 0, err
	}
	return s.Put(f, st.Mode()&0o111 != 0)
}

// Verify re-hashes object d; a mismatching object is removed.
func (s *Store) Verify(d Digest) error {
	f, err := os.Open(s.Path(d))
	if err != nil {
		return fmt.Errorf("%w: %s: %v", ErrMiss, d, err)
	}
	got, _, err := digestReader(f)
	f.Close()
	if err != nil || got != d {
		remove(s.Path(d))
		return fmt.Errorf("%w: %s: content hash %s", ErrCorrupt, d, got)
	}
	return nil
}

// Restore materializes object d at dst. It hard-links the immutable object
// (copy-on-write by replacement: writers must rename over dst, never write
// in place) and falls back to a copy across filesystems or when the stored
// mode lacks the executable bit requested by exec.
func (s *Store) Restore(d Digest, dst string, exec bool) error {
	src := s.Path(d)
	st, err := os.Stat(src)
	if err != nil {
		return fmt.Errorf("%w: %s", ErrMiss, d)
	}
	if err := os.MkdirAll(filepath.Dir(dst), 0o755); err != nil {
		return err
	}
	if err := os.Remove(dst); err != nil && !errors.Is(err, fs.ErrNotExist) {
		return err
	}
	if !exec || st.Mode()&0o111 != 0 {
		if os.Link(src, dst) == nil {
			s.touch(src)
			return nil
		}
	}
	in, err := os.Open(src)
	if err != nil {
		return err
	}
	defer in.Close()
	mode := os.FileMode(0o644)
	if exec {
		mode = 0o755
	}
	tmp, err := os.CreateTemp(filepath.Dir(dst), ".restore-*")
	if err != nil {
		return err
	}
	defer os.Remove(tmp.Name())
	if _, err := io.Copy(tmp, in); err != nil {
		tmp.Close()
		return err
	}
	if err := tmp.Close(); err != nil {
		return err
	}
	if err := os.Chmod(tmp.Name(), mode); err != nil {
		return err
	}
	s.touch(src)
	return os.Rename(tmp.Name(), dst)
}

// touch refreshes the LRU clock of a blob or action file.
func (s *Store) touch(p string) {
	now := time.Now()
	_ = os.Chtimes(p, now, now)
}

func remove(p string) {
	_ = os.Chmod(p, 0o644) // read-only files cannot be removed on Windows
	_ = os.Remove(p)
}

// Output is one artifact of an action.
type Output struct {
	Name   string `json:"name"`
	Digest Digest `json:"digest"`
	Size   int64  `json:"size"`
	Exec   bool   `json:"exec,omitempty"`
}

// Action maps an input key to its outputs. Only successful actions are
// stored (HERM-5).
type Action struct {
	Schema   string            `json:"schema"`
	Key      string            `json:"key"`
	Outputs  []Output          `json:"outputs"`
	Meta     map[string]string `json:"meta,omitempty"`
	Checksum string            `json:"checksum"`
}

func (a Action) checksum() string {
	a.Checksum = ""
	data, _ := json.Marshal(a)
	sum := sha256.Sum256(data)
	return hex.EncodeToString(sum[:])
}

// GetAction returns the verified action for key. A malformed entry, a
// checksum mismatch, or a missing output blob is deleted and reported as
// ErrCorrupt so the caller rebuilds. Hits refresh the LRU clock.
func (s *Store) GetAction(key string) (*Action, error) {
	a, err := s.lookup(key, true)
	if err != nil {
		s.misses.Add(1)
		return nil, err
	}
	s.hits.Add(1)
	return a, nil
}

// lookup loads and verifies an action; observe refreshes the LRU clock.
func (s *Store) lookup(key string, observe bool) (*Action, error) {
	p, err := s.actionPath(key)
	if err != nil {
		return nil, err
	}
	data, err := os.ReadFile(p)
	if errors.Is(err, fs.ErrNotExist) {
		return nil, ErrMiss
	}
	corrupt := func(why string) (*Action, error) {
		remove(p)
		return nil, fmt.Errorf("%w: %s: %s", ErrCorrupt, key, why)
	}
	if err != nil {
		return corrupt(err.Error())
	}
	var a Action
	switch {
	case json.Unmarshal(data, &a) != nil:
		return corrupt("malformed JSON")
	case a.Schema != ActionSchema:
		return corrupt("schema " + a.Schema)
	case a.Key != key:
		return corrupt("key mismatch")
	case a.Checksum != a.checksum():
		return corrupt("checksum mismatch")
	}
	for _, o := range a.Outputs {
		if !s.Has(o.Digest) {
			return corrupt("missing output " + o.Name)
		}
		if observe {
			s.touch(s.Path(o.Digest))
		}
	}
	if observe {
		s.touch(p)
	}
	return &a, nil
}

// PutAction stores a atomically after checking every output blob exists.
func (s *Store) PutAction(a *Action) error {
	p, err := s.actionPath(a.Key)
	if err != nil {
		return err
	}
	for _, o := range a.Outputs {
		if !s.Has(o.Digest) {
			return fmt.Errorf("cas: action %s: output %s not stored", a.Key, o.Name)
		}
	}
	a.Schema = ActionSchema
	a.Checksum = a.checksum()
	data, err := json.Marshal(a)
	if err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
		return err
	}
	tmp, err := os.CreateTemp(filepath.Dir(p), ".tmp-*")
	if err != nil {
		return err
	}
	defer os.Remove(tmp.Name())
	if _, err := tmp.Write(data); err != nil {
		tmp.Close()
		return err
	}
	if err := tmp.Close(); err != nil {
		return err
	}
	return os.Rename(tmp.Name(), p)
}

// HitRate returns action-cache hits and misses since Open.
func (s *Store) HitRate() (hits, misses uint64) { return s.hits.Load(), s.misses.Load() }

// Status summarizes the store for `krew cache status`.
type Status struct {
	Dir                    string
	Objects, Actions       int
	Bytes                  int64
	Oldest, Newest         time.Time
	ObjectsDir, ActionsDir string
}

type entry struct {
	path  string
	size  int64
	mtime time.Time
}

func (s *Store) list(sub string) ([]entry, error) {
	var out []entry
	err := filepath.WalkDir(filepath.Join(s.Dir, sub), func(p string, d fs.DirEntry, err error) error {
		if errors.Is(err, fs.ErrNotExist) {
			return nil
		}
		if err != nil || d.IsDir() {
			return err
		}
		info, err := d.Info()
		if err != nil {
			return err
		}
		out = append(out, entry{p, info.Size(), info.ModTime()})
		return nil
	})
	return out, err
}

// Status walks the store.
func (s *Store) Status() (Status, error) {
	st := Status{Dir: s.Dir, ObjectsDir: filepath.Join(s.Dir, "cas"), ActionsDir: filepath.Join(s.Dir, "ac")}
	objs, err := s.list("cas")
	if err != nil {
		return st, err
	}
	acts, err := s.list("ac")
	if err != nil {
		return st, err
	}
	st.Objects, st.Actions = len(objs), len(acts)
	for _, e := range append(objs, acts...) {
		st.Bytes += e.size
		if st.Oldest.IsZero() || e.mtime.Before(st.Oldest) {
			st.Oldest = e.mtime
		}
		if e.mtime.After(st.Newest) {
			st.Newest = e.mtime
		}
	}
	return st, nil
}

// PruneResult reports what Prune removed.
type PruneResult struct {
	RemovedObjects, RemovedActions int
	FreedBytes, RemainingBytes     int64
}

// Prune evicts least-recently-used blobs until the store fits maxBytes,
// then drops actions whose outputs are gone and stale temp files.
func (s *Store) Prune(maxBytes int64) (PruneResult, error) {
	var r PruneResult
	objs, err := s.list("cas")
	if err != nil {
		return r, err
	}
	acts, err := s.list("ac")
	if err != nil {
		return r, err
	}
	for _, e := range append(objs, acts...) {
		r.RemainingBytes += e.size
	}
	sort.Slice(objs, func(i, j int) bool { return objs[i].mtime.Before(objs[j].mtime) })
	for _, e := range objs {
		if r.RemainingBytes <= maxBytes {
			break
		}
		remove(e.path)
		r.RemovedObjects++
		r.FreedBytes += e.size
		r.RemainingBytes -= e.size
	}
	for _, e := range acts {
		key := strings.TrimSuffix(filepath.Base(e.path), ".json")
		if _, err := s.lookup(key, false); err != nil {
			remove(e.path) // stale temp file, corrupt entry, or missing outputs
			r.RemovedActions++
			r.FreedBytes += e.size
			r.RemainingBytes -= e.size
		}
	}
	_ = os.RemoveAll(filepath.Join(s.Dir, "tmp"))
	return r, nil
}

// Clean removes every blob and action (`krew cache clean`).
func (s *Store) Clean() error {
	for _, sub := range []string{"cas", "ac", "tmp"} {
		entries, _ := s.list(sub)
		for _, e := range entries {
			remove(e.path)
		}
		if err := os.RemoveAll(filepath.Join(s.Dir, sub)); err != nil {
			return err
		}
	}
	return nil
}
