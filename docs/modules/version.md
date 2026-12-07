# Module `version`

**Import path:** `github.com/krewire/services/auth/version`

## Purpose & Security Role

The `version` module declares the semantic version of the Krewire Auth platform (`Version`) and its minimum required ecosystem dependency versions (`EcosystemRequires`). It provides a single source of truth for runtime version reporting (such as `krewire-auth-server` startup banners and CLI output) and ecosystem compatibility checks.

## Architectural Position

- **Layer**: Layer 4 (IAM) metadata leaf module.
- **Dependencies**:
  - `github.com/krewire/krewire/version` (Layer 1 core `Version` type and `MustParseVersion` parser)
- **Layering & Lateral Decoupling**: Zero dependency on any other `auth/*` module or lateral peer.

## Core Concepts & APIs

- `Version`: `version.MustParseVersion("0.2.0")` — current semantic version of the `auth` platform.
- `EcosystemRequires`: `map[string]version.Version{"krewire": version.MustParseVersion("0.2.0")}` — declares minimum compatible versions of upstream ecosystem modules.
- `VersionString() string`: Returns `Version.String()`.

## Realistic Usage Examples

```go
package main

import (
	"fmt"

	"github.com/krewire/services/auth/version"
)

func printVersion() {
	fmt.Printf("krewire-auth %s (requires krewire >= %s)\n",
		version.VersionString(),
		version.EcosystemRequires["krewire"].String(),
	)
}
```

## Verification

```bash
cd /home/krewire/workspace/krewire/auth
gofmt -l ./version
go vet ./version/...
go test -v ./version/...
CGO_ENABLED=0 go build ./version/...
```
