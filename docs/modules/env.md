# Target Environment Resolution (`env`)

Import: `pkg.krewire.com/go/core/env`

## Purpose

The `env` package defines canonical target execution environments across the Krewire ecosystem, standardizing environment names, resolution order, and validation.

---

## Canonical Environments

| Environment Constant | String Value | Purpose |
| :--- | :--- | :--- |
| **`env.EnvLocal`** | `"local"` | Local development machines (`krew dev`, local debug) |
| **`env.EnvStaging`** | `"staging"` | Pre-production staging verification |
| **`env.EnvTesting`** | `"testing"` | Automated testing (`go test`, CI test pipelines) |
| **`env.EnvProduction`** | `"production"` | Production hosting, containers, and live traffic |

The default fallback when no environment is declared is `EnvLocal`.

---

## Main API

- **`Envs() []Env`**: Returns all built-in environments in standard order (`[EnvLocal, EnvStaging, EnvTesting, EnvProduction]`).
- **`ParseEnv(s string) (Env, error)`**: Resolves a string into an `Env`. Trims whitespace, evaluates case-insensitively, and accepts both built-in and custom environment identifiers (`[a-z0-9][a-z0-9_-]*`). Returns `errs.UsageError` on invalid characters.
- **`(*Env).String() string`**: Returns the canonical lowercase string identifier.
- **`(Env).IsBuiltin() bool`**: Reports whether the environment is one of the built-in targets.
- **`AppKey() string` / `RequireAppKey() (string, error)`**: Reads and enforces the mandatory `APP_KEY` environment variable (generated via `krew key generate`).
- **`DeriveAppSecret(appKey, purpose string) ([32]byte, error)` / `AppFingerprint(appKey string) (string, error)`**: Derives domain-separated 256-bit secrets (for hashing, signing, encryption) and a deterministic identity fingerprint from `APP_KEY`.
- **`URLResolver` / `ServiceURL(service, parts...)` / `AssetURL(parts...)` / `StorageURL(parts...)`**: Domain-agnostic runtime URL resolver with precedence `<SERVICE>_URL` (`APP_URL` for `web`/`home`/`site`, `ASSETS_URL` for `asset`/`assets`) → `Config` → `Container` → `Defaults` → derivation from `APP_URL` and `APP_BASE_DOMAIN`. No vendor or product domains are hardcoded in the library.

---

## Example Usage

```go
package main

import (
	"fmt"
	"os"

	"pkg.krewire.com/go/core/env"
)

func main() {
	// Parse environment from environment variable or configuration
	target, err := env.ParseEnv(os.Getenv("APP_ENV"))
	if err != nil {
		fmt.Printf("Invalid environment: %v\n", err)
		return
	}

	switch target {
	case env.EnvProduction:
		fmt.Println("Running in production mode: strict security & JSON logging enabled")
	case env.EnvLocal:
		fmt.Println("Running in local mode: pretty logging & live reload active")
	case env.EnvTesting:
		fmt.Println("Running in test mode: mock services attached")
	}
}
```

---

## Design Boundaries

- **Pure Enum & Parser**: Contains zero network or disk side effects.
- **Strict Validation**: Fails fast with actionable `errs.UsageError` when an invalid environment is supplied.
