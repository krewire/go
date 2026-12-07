# `version` — Platform Version & Ecosystem Compatibility

**Import path:** `github.com/krewire/services/cloud/version`  
**Source directory:** `cloud/version/`

## Purpose & PaaS Role

`version` declares the canonical semantic version of Krewire Cloud and the minimum compatible versions of sibling Krewire ecosystem repositories. `server` prints `version.Version` on startup.

## Architectural Position

- **Layer:** Layer 4 (PaaS metadata module).
- **Dependencies (`go.mod`):** `github.com/krewire/krewire/version` (Layer 1 core kernel).
- **Layering rules:** Imports only the Layer 1 `version` package.

## Core Concepts & APIs (`version.go`)

- `Version`: `version.MustParseVersion("0.2.0")` — semantic version of Krewire Cloud.
- `EcosystemRequires`: `map[string]version.Version` declaring minimum required versions (`"krewire": 0.2.0`, `"auth": 0.2.0`).
- `VersionString() string`: Returns `Version.String()`.

## Realistic Usage Example

```go
package main

import (
	"fmt"

	"github.com/krewire/services/cloud/version"
)

func main() {
	fmt.Printf("Krewire Cloud v%s\n", version.VersionString())
	for repo, minVer := range version.EcosystemRequires {
		fmt.Printf("  requires %s >= %s\n", repo, minVer)
	}
}
```

## Verification

```bash
cd /home/krewire/workspace/krewire/cloud/version
gofmt -l .
go vet ./...
go test -v ./...
CGO_ENABLED=0 go build ./...
```
