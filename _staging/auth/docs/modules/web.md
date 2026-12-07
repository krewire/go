# Module `web`

**Import path:** `github.com/krewire/services/auth/web`

## Purpose & Security Role

The `web` module packages the canonical Krewire Auth user interface — `.kiw` layout templates, authentication page templates, and static public assets — directly into the compiled Go binary via `embed.FS`.

Security and sustainability invariants enforced by `web`:

- **Single Static Binary Embedding**: All templates and static assets (`layouts/*`, `pages/*`, `public/*`) are compiled into `WebFS` at build time, eliminating runtime filesystem lookups and path-traversal surface for UI templates.
- **Auto-Escaping Source Templates**: `.kiw` templates are parsed by `github.com/krewire/ui/kiw` and compiled into standard `html/template` pipelines in `webauth`, ensuring contextual XSS auto-escaping.

## Architectural Position

- **Layer**: Layer 4 (IAM) static asset & UI template module.
- **Dependencies**: Pure Go standard library (`embed`). Zero internal or third-party dependencies.
- **Layering & Lateral Decoupling**: Consumed by `webauth`; has no knowledge of HTTP handlers, stores, or authentication logic.

## Core Concepts & APIs

- `WebFS embed.FS`: Embedded filesystem containing:
  - `layouts/AuthLayout.kiw`: Shared clean, modern authentication layout.
  - `pages/Login.kiw`, `pages/Register.kiw`, `pages/ForgotPassword.kiw`, `pages/ResetPassword.kiw`, `pages/TwoFactorChallenge.kiw`, `pages/TwoFactorSetup.kiw`, `pages/Logout.kiw`, `pages/Account.kiw`.
  - `public/favicon.ico`, `public/favicon.svg`.

## Realistic Usage Examples

```go
package main

import (
	"fmt"

	"github.com/krewire/services/auth/web"
)

func readLoginTemplate() (string, error) {
	b, err := web.WebFS.ReadFile("pages/Login.kiw")
	if err != nil {
		return "", err
	}
	return fmt.Sprintf("loaded %d bytes", len(b)), nil
}
```

## Verification

```bash
cd /home/krewire/workspace/krewire/auth
gofmt -l ./web
go vet ./web/...
CGO_ENABLED=0 go build ./web/...
```
