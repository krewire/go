# `secrets` — Secret Storage, Template Resolution & Rotation

**Import path:** `github.com/krewire/services/cloud/secrets`  
**Source directory:** `cloud/secrets/`

## Purpose & PaaS Role

`secrets` provides an interface-backed secret manager capable of resolving `${env:NAME}` and `${secret:NAME}` placeholders in configuration strings, notifying subscribers when secrets rotate, and running periodic background rotation loops.

> **Current wiring status:** Standalone library module; not yet wired into `server` workload environment injection.

## Architectural Position

- **Layer:** Layer 4 (PaaS subsystem).
- **Dependencies (`go.mod`):** 100% Go standard library (`context`, `os`, `regexp`, `sync`, `time`). Zero external dependencies.
- **Layering rules:** Scanned by `conformance/layering_test.go` as a leaf subsystem.

## Core Concepts & APIs (`secrets.go`)

- `SecretStore`: Persistence interface with `Get(ctx, name) (string, error)`, `Set(ctx, name, value) error`, and `Rotate(ctx, name, newValue) error`.
- `MemorySecretStore` (`NewMemorySecretStore()`): Thread-safe in-memory `SecretStore` implementation.
- `RotationCallback`: `func(name, oldValue, newValue string)` invoked after a secret rotates.
- `Manager` (`NewManager(store SecretStore) *Manager`, defaults to `NewMemorySecretStore()` when `store == nil`):
  - `Resolve(ctx context.Context, template string) (string, error)`: Expands `${env:NAME}` via `os.Getenv` and `${secret:NAME}` via `SecretStore.Get`. Returns an error if any referenced `${secret:NAME}` is missing.
  - `OnRotate(cb RotationCallback)`: Registers a rotation listener.
  - `Rotate(ctx context.Context, name, newValue string) error`: Updates the store and invokes all registered `RotationCallback`s with the old and new values.
  - `ScheduleRotation(ctx context.Context, name string, interval time.Duration, generator func() string)`: Spawns a background ticker goroutine that rotates `name` every `interval` until `ctx` is cancelled.

## Realistic Usage Example

```go
package main

import (
	"context"
	"fmt"
	"log"

	"github.com/krewire/services/cloud/secrets"
)

func main() {
	ctx := context.Background()
	store := secrets.NewMemorySecretStore()
	_ = store.Set(ctx, "DB_PASS", "s3cr3t-initial")

	mgr := secrets.NewManager(store)
	mgr.OnRotate(func(name, oldVal, newVal string) {
		fmt.Printf("rotated %s (changed=%v)\n", name, oldVal != newVal)
	})

	dsn, err := mgr.Resolve(ctx, "postgres://app:${secret:DB_PASS}@127.0.0.1:5432/app")
	if err != nil {
		log.Fatal(err)
	}
	fmt.Println("Resolved:", dsn)

	_ = mgr.Rotate(ctx, "DB_PASS", "s3cr3t-next")
}
```

## Verification

```bash
cd /home/krewire/workspace/krewire/cloud/secrets
gofmt -l .
go vet ./...
go test -v ./...
CGO_ENABLED=0 go build ./...
```
