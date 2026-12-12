# Package Reference: `storage`

Import: `github.com/krewire/krewire/storage`

## 1. Purpose & Architecture

The `storage` package defines a clean, backend-independent object storage abstraction boundary. Applications depend strictly on the `storage.Store` or `storage.StreamStore` interface, allowing transparent swapping between local disk, in-memory mocks, and S3-compatible cloud storage.

For detailed storage architecture and filesystem operations, see [Storage & Filesystem Guide](./system/storage-and-fs.md).

---

## 2. Main API Reference

- **`storage.Store`**: Core contract with `Put(key string, data []byte)`, `Get(key string)`, `Delete(key string)`, and `Stat(key string) (ObjectInfo, error)`.
- **`storage.Provider`**: Type alias for `Store` conforming to Krewire dependency naming conventions.
- **`storage.StreamStore`**: Extends `Store` with `PutStream(key string, r io.Reader)` and `GetStream(key string) (io.ReadCloser, error)`.
- **`storage.NewLocal(root string, fsys fs.FileSystem) (*Local, error)`**: Creates local filesystem storage with path-traversal prevention.
- **`storage.NewMemory() *Memory`**: Ephemeral in-memory mock store for unit tests.
- **`storage.NewS3(cfg S3Config) (*S3, error)`**: Cloud object storage driver (AWS S3, Cloudflare R2, MinIO).
- **`storage.NewRedis(client) (*Redis, error)`**: Redis/Valkey backed binary storage.
- **`storage.URLer`** (`URL(key) (string, error)`): optional interface for stores that can derive a browser URL. Store keys in your database and build URLs at render time; changing the configured base changes every URL with no data migration.
  - `Local.PublicBase` (for example `/media` or `https://cdn.example.com/media`) makes `*Local` a `URLer`; serve the directory with `web/media.FileServer`.
  - `S3Config.PublicBaseURL` returns public URLs; otherwise `S3Config.PresignTTL` (at most 7 days) returns SigV4 presigned GET URLs (`S3Store.PresignGet`). Presigned URLs carry the access key ID and signature, never the secret.
  - `storage.NewPublicURL(base)` validates a base: absolute `http(s)` or root-relative, no query, fragment or userinfo.
- **`storage.ValidateKey(key)`**: rejects empty, absolute, `.`/`..`/empty segments, backslashes and control characters (`ErrInvalidKey`) instead of rewriting them like `CleanKey`.
- **`storage.Lister`** (`List(prefix)`): implemented by the memory store and by `Local` on the host filesystem (walked through `os.Root`); used for orphan cleanup. `ObjectInfo.ModTime` is filled by local and memory stores.

---

## 3. Usage Example

<!-- docs:compile id=storage-example -->
```go
package main

import (
    "fmt"
    "github.com/krewire/krewire/storage"
)

func main() {
    // In production: storage.NewLocal or storage.NewS3
    store, _ := storage.NewLocal("/var/data/uploads", nil)

    // Put object
    _ = store.Put("reports/2026-q1.pdf", []byte("%PDF-1.4..."))

    // Get object
    data, err := store.Get("reports/2026-q1.pdf")
    if err == nil {
        fmt.Printf("Retrieved %d bytes\n", len(data))
    }
}
```

---

## 4. Alignment with the Three Pillars (3S)

- **Secure (S1)**: `Local` driver integrates `SafePath` validation, preventing directory traversal breakouts.
- **Sustainable (S2)**: `Memory` store eliminates disk I/O in automated test suites; sub-millisecond setup.
- **Scalable (S3)**: Reversible driver swapping; switch from single-node local storage to S3 cloud storage via configuration without rewriting business logic.
