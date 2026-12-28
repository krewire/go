package cache

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/binary"
	"encoding/hex"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"
)

// FileCacheConfig contains options for disk-backed file caching.
type FileCacheConfig struct {
	Directory     string
	SweepInterval time.Duration
}

// FileCache implements Cache using local filesystem storage.
type FileCache struct {
	dir    string
	stopCh chan struct{}
}

// NewFileCache creates a disk-based Cache. When config.Directory is empty, it
// uses KREWIRE_CACHE_DIR if set, otherwise data/cache.
func NewFileCache(config FileCacheConfig) (*FileCache, error) {
	dir := config.Directory
	if dir == "" {
		if envDir := strings.TrimSpace(os.Getenv("KREWIRE_CACHE_DIR")); envDir != "" {
			dir = envDir
		} else {
			dir = filepath.Join("data", "cache")
		}
	}

	if err := os.MkdirAll(dir, 0o755); err != nil {
		return nil, fmt.Errorf("cache: create dir %s: %w", dir, err)
	}

	fc := &FileCache{
		dir:    dir,
		stopCh: make(chan struct{}),
	}

	sweepInterval := config.SweepInterval
	if sweepInterval <= 0 {
		sweepInterval = 10 * time.Minute
	}
	go fc.sweepLoop(sweepInterval)

	return fc, nil
}

func (f *FileCache) sweepLoop(interval time.Duration) {
	ticker := time.NewTicker(interval)
	defer ticker.Stop()

	for {
		select {
		case <-ticker.C:
			f.Sweep()
		case <-f.stopCh:
			return
		}
	}
}

// Sweep scans the cache directory and removes all expired or corrupt cache files.
func (f *FileCache) Sweep() {
	now := time.Now().UnixNano()
	_ = filepath.WalkDir(f.dir, func(path string, d os.DirEntry, err error) error {
		if err != nil || d.IsDir() {
			return nil
		}
		if strings.Contains(d.Name(), ".tmp.") {
			if info, err := d.Info(); err == nil && time.Since(info.ModTime()) > time.Hour {
				_ = os.Remove(path)
			}
			return nil
		}

		data, err := os.ReadFile(path)
		if err != nil {
			return nil
		}
		if len(data) < 8 {
			_ = os.Remove(path)
			return nil
		}

		expiryNano := int64(binary.BigEndian.Uint64(data[:8]))
		if expiryNano > 0 && now > expiryNano {
			_ = os.Remove(path)
		}
		return nil
	})
}

func (f *FileCache) keyPath(key string) string {
	h := sha256.Sum256([]byte(key))
	hashStr := hex.EncodeToString(h[:])
	// Split by prefix for inode distribution: dir/ab/cd/hash
	subDir := filepath.Join(f.dir, hashStr[:2], hashStr[2:4])
	return filepath.Join(subDir, hashStr)
}

func (f *FileCache) Get(_ context.Context, key string) ([]byte, error) {
	path := f.keyPath(key)
	data, err := os.ReadFile(path)
	if err != nil {
		if os.IsNotExist(err) {
			return nil, ErrCacheMiss
		}
		return nil, err
	}

	// File format: [8 bytes UnixNano expiry (0 = never)] + [payload]
	if len(data) < 8 {
		_ = os.Remove(path)
		return nil, ErrCacheMiss
	}

	expiryNano := int64(binary.BigEndian.Uint64(data[:8]))
	if expiryNano > 0 && time.Now().UnixNano() > expiryNano {
		_ = os.Remove(path)
		return nil, ErrCacheMiss
	}

	return data[8:], nil
}

func (f *FileCache) GetString(ctx context.Context, key string) (string, error) {
	b, err := f.Get(ctx, key)
	if err != nil {
		return "", err
	}
	return string(b), nil
}

func (f *FileCache) Set(_ context.Context, key string, val []byte, ttl time.Duration) error {
	path := f.keyPath(key)
	dir := filepath.Dir(path)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return err
	}

	var expiryNano int64
	if ttl > 0 {
		expiryNano = time.Now().Add(ttl).UnixNano()
	}

	buf := bytes.NewBuffer(make([]byte, 0, 8+len(val)))
	_ = binary.Write(buf, binary.BigEndian, expiryNano)
	buf.Write(val)

	// Atomic write via temp file
	tmp := fmt.Sprintf("%s.tmp.%d", path, time.Now().UnixNano())
	if err := os.WriteFile(tmp, buf.Bytes(), 0o600); err != nil {
		return err
	}
	return os.Rename(tmp, path)
}

func (f *FileCache) SetString(ctx context.Context, key string, val string, ttl time.Duration) error {
	return f.Set(ctx, key, []byte(val), ttl)
}

func (f *FileCache) Delete(_ context.Context, key string) error {
	path := f.keyPath(key)
	err := os.Remove(path)
	if err != nil && !os.IsNotExist(err) {
		return err
	}
	return nil
}

func (f *FileCache) Has(ctx context.Context, key string) (bool, error) {
	_, err := f.Get(ctx, key)
	if err == nil {
		return true, nil
	}
	if err == ErrCacheMiss {
		return false, nil
	}
	return false, err
}

func (f *FileCache) Clear(_ context.Context) error {
	return os.RemoveAll(f.dir)
}

func (f *FileCache) Remember(ctx context.Context, key string, ttl time.Duration, fn func() ([]byte, error)) ([]byte, error) {
	val, err := f.Get(ctx, key)
	if err == nil {
		return val, nil
	}
	if err != ErrCacheMiss {
		return nil, err
	}

	computed, err := fn()
	if err != nil {
		return nil, err
	}

	_ = f.Set(ctx, key, computed, ttl)
	return computed, nil
}

func (f *FileCache) Close() error {
	select {
	case <-f.stopCh:
	default:
		close(f.stopCh)
	}
	return nil
}

var _ Cache = (*FileCache)(nil)
