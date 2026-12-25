package scaffold

import (
	"fmt"
	"path/filepath"
	"strings"
)

func equipMonorepo(opts EquipOptions) ([]string, error) {
	name := appSlug(opts.Name)
	if opts.Name == "" {
		return nil, fmt.Errorf("equip monorepo: project name is required")
	}
	baseModule := strings.TrimSuffix(opts.Module, "/")
	if baseModule == "" {
		baseModule = name
	}

	apps := normalizeAppList(opts.Apps)
	if len(apps) == 0 {
		apps = []string{"web", "api"}
	}

	version := opts.Version
	if version == "" {
		version = "latest"
	}

	var goWorkUses []string
	goWorkUses = append(goWorkUses, "\t./packages/shared")
	for _, a := range apps {
		goWorkUses = append(goWorkUses, "\t./apps/"+a)
	}

	files := []file{
		{".github/workflows/ci.yml", monorepoCITemplate()},
		{".editorconfig", editorconfigTemplate()},
		{".gitattributes", gitattributesTemplate()},
		{gitignoreFile, monorepoGitignoreTemplate()},
		{"go.work", monorepoGoWorkTemplate(goWorkUses)},
		{"krewire.yaml", monorepoKrewireYamlTemplate(name, apps)},
		{"README.md", monorepoReadmeTemplate(name, apps)},
		{"SECURITY.md", securityTemplate(name)},
		{"CHANGELOG.md", changelogTemplate(name)},
		{"packages/shared/go.mod", fmt.Sprintf("module %s/packages/shared\n\ngo %s\n", baseModule, GoVersion)},
		{"packages/shared/shared.go", monorepoSharedPkgTemplate(name)},
		{"packages/shared/shared_test.go", monorepoSharedPkgTestTemplate(name)},
		{"deploy/docker/docker-compose.yml", monorepoComposeTemplate(name, apps)},
		{"docs/README.md", fmt.Sprintf("# %s Documentation\n\nWorkspace-level ADRs, runbooks, and architecture notes.\n", name)},
		{"tests/README.md", fmt.Sprintf("# %s Cross-App Tests\n\nIntegration and end-to-end test suites covering all apps under `apps/`.\n", name)},
		{"scripts/verify.sh", monorepoVerifyScriptTemplate()},
	}

	for _, appName := range apps {
		appMod := baseModule + "/apps/" + appName
		for _, f := range buildSingleAppFiles(appName, appMod, version, "") {
			// Skip workspace-level governance files already emitted at root.
			switch f.name {
			case ".editorconfig", ".gitattributes", ".gitignore", "SECURITY.md", "CHANGELOG.md":
				continue
			}
			files = append(files, file{
				name: filepath.ToSlash(filepath.Join("apps", appName, f.name)),
				body: f.body,
			})
		}
	}

	_ = removeBootstrapMain(opts.Dir)
	return writeVariant(opts.Dir, files)
}

func normalizeAppList(raw []string) []string {
	var out []string
	seen := make(map[string]bool)
	for _, entry := range raw {
		for _, part := range strings.Split(entry, ",") {
			s := appSlug(part)
			if s == "" || !namePattern.MatchString(s) || seen[s] {
				continue
			}
			seen[s] = true
			out = append(out, s)
		}
	}
	return out
}

func monorepoGoWorkTemplate(uses []string) string {
	return fmt.Sprintf("go %s\n\nuse (\n%s\n)\n", GoVersion, strings.Join(uses, "\n"))
}

func monorepoKrewireYamlTemplate(name string, apps []string) string {
	var b strings.Builder
	fmt.Fprintf(&b, "project:\n  name: %s\n  version: 0.1.0\n  kind: monorepo\n\napps:\n", name)
	for _, a := range apps {
		fmt.Fprintf(&b, "  - apps/%s\n", a)
	}
	b.WriteString("\npackages:\n  - packages/shared\n")
	return b.String()
}

func monorepoCITemplate() string {
	return `name: ci
on:
  push:
    branches: [main]
  pull_request:

jobs:
  test:
    runs-on: ubuntu-latest
    steps:
      - uses: actions/checkout@v4
      - uses: actions/setup-go@v5
        with:
          go-version: '1.27'
      - run: go test ./packages/...
`
}

func monorepoSharedPkgTemplate(name string) string {
	return fmt.Sprintf(`// Package shared holds internal contracts and utilities shared across apps.
package shared

// ServiceName returns the workspace identifier.
func ServiceName() string {
	return %q
}
`, name)
}

func monorepoSharedPkgTestTemplate(name string) string {
	return fmt.Sprintf(`package shared

import "testing"

func TestServiceName(t *testing.T) {
	if got := ServiceName(); got != %q {
		t.Fatalf("ServiceName() = %%q, want %q", got)
	}
}
`, name, name)
}

func monorepoComposeTemplate(name string, apps []string) string {
	var b strings.Builder
	fmt.Fprintf(&b, "name: %s\n\nservices:\n", name)
	for i, a := range apps {
		port := 8080 + i
		fmt.Fprintf(&b, "  %s:\n    build:\n      context: ../../apps/%s\n    container_name: %s-%s\n    restart: unless-stopped\n    ports:\n      - \"127.0.0.1:%d:8080\"\n    volumes:\n      - ../../apps/%s/data:/app/data\n\n", a, a, name, a, port, a)
	}
	return b.String()
}

func monorepoVerifyScriptTemplate() string {
	return `#!/usr/bin/env sh
set -eu

for mod in packages/shared apps/*; do
  if [ -f "$mod/go.mod" ]; then
    echo "==> checking $mod"
    (cd "$mod" && go vet ./... && go test ./...)
  fi
done
`
}

func monorepoReadmeTemplate(name string, apps []string) string {
	return fmt.Sprintf(`# %s

A Krewire monorepo workspace containing multiple independently deployable applications (`+"`%s`"+`).

## Layout

`+"```text"+`
apps/              # Independent domain-first applications (each has go.mod, cmd/, app/, views/, data/)
packages/shared/   # Shared internal Go library (never imports apps/)
deploy/docker/     # Shared Docker Compose topology
docs/              # Workspace-level ADRs and runbooks
tests/             # Cross-app integration and E2E tests
scripts/           # Workspace automation scripts
go.work            # Go workspace manifest (no root go.mod)
`+"```"+`

## Getting Started

Run workspace tests:

`+"```bash"+`
sh scripts/verify.sh
`+"```"+`
`, name, strings.Join(apps, "`, `"))
}
