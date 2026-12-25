package scaffold

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
)

const modKrewire = "pkg.krewire.com/go/app"

func detectLocalModulePath(startDir string) string {
	dir := startDir
	for {
		modPath := filepath.Join(dir, "go.mod")
		if data, err := os.ReadFile(modPath); err == nil {
			if strings.Contains(string(data), "module "+modKrewire) {
				return dir
			}
		}
		parent := filepath.Dir(dir)
		if parent == dir {
			break
		}
		dir = parent
	}
	return ""
}

func goModTemplate(module, version, localPath string) string {
	return fmt.Sprintf("module %s\n\ngo %s\n", module, GoVersion)
}

// pinnedVersion normalizes a version into the v-prefixed form that go.mod
// require directives mandate ("0.1.0" -> "v0.1.0").
func pinnedVersion(v string) string {
	v = strings.TrimSpace(v)
	if v == "" || strings.HasPrefix(v, "v") {
		return v
	}
	return "v" + v
}

func dotenvExampleTemplate(name string) string {
	return fmt.Sprintf(`# %s environment configuration
APP_NAME=%s
APP_ENV=local
APP_DEBUG=true
APP_PORT=8080
`, name, name)
}

func cmdMainTemplate(module string) string {
	return fmt.Sprintf(`// Thin entry point: load config, build app, run.
package main

import (
	"fmt"
	"os"

	"%s/app/config"
	"%s/app/providers"
)

// Signature is the ecosystem watermark embedded into the binary at compile time via -ldflags.
var Signature = "build with krewire"

func main() {
	cfg, err := config.Load()
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
	a, err := providers.NewApp(cfg)
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
	if err := a.Run(cfg.Addr()); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}
`, module, module)
}

func readmeTemplate(name string) string {
	slug := appSlug(name)
	return fmt.Sprintf(`# %s

A Krewire project scaffolded by the [krew CLI](https://github.com/krewire/krew) (binary `+"`krew`"+`).

Built on the [Krewire Ecosystem](https://github.com/krewire/go).

## Project Structure

This project follows the canonical Krewire domain-first layout:

	cmd/%s/main.go   # thin entry point
	app/config/      # typed configuration (defaults < YAML < env)
	app/providers/   # service & route provider assembly
	app/modules/     # vertical domain slices (model, store, service, handler, module, tests)
	routes/          # modular web, api, and mcp route groups
	views/           # layouts, pages, components, and theme
	public/          # embedded static assets (/assets)
	lang/            # localization catalogs (en, id)
	data/            # runtime state (db, media, cache, logs — gitignored)

## Getting Started

	go run ./cmd/%s

## Testing

	go test ./...
`, name, slug, slug)
}
