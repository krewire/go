package docscheck

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
)

// InventoryFile is the generated module inventory.
const InventoryFile = "docs/modules/inventory.md"

// WorkloadsFile declares the canonical workload kinds (type Workload); it
// moved from observe/profile.go to the observability module in the monorepo
// restructure.
const WorkloadsFile = "observability/telemetry/profile.go"

// Module describes one Core workspace module.
type Module struct {
	Dir      string   // repository-relative directory
	Path     string   // module path from go.mod
	Packages []string // package directories relative to Dir
	Page     string   // reference page relative to docs/modules, "" if none
}

// LoadModules returns every in-repository go.work member with its packages
// and reference page. The page of a nested module such as internal/devtools
// falls back to its base name (docs/modules/devtools.md).
func LoadModules(root string) ([]Module, Workspace, error) {
	ws, err := LoadWorkspace(root)
	if err != nil {
		return nil, ws, err
	}
	var mods []Module
	for _, dir := range ws.Core {
		abs := filepath.Join(root, dir)
		mp, err := ModulePath(abs)
		if err != nil {
			return nil, ws, err
		}
		pkgs, err := Packages(abs)
		if err != nil {
			return nil, ws, err
		}
		m := Module{Dir: dir, Path: mp, Packages: pkgs}
		for _, page := range []string{dir + ".md", filepath.Base(dir) + ".md"} {
			if _, err := os.Stat(filepath.Join(root, "docs/modules", page)); err == nil {
				m.Page = page
				break
			}
		}
		mods = append(mods, m)
	}
	return mods, ws, nil
}

// Module classes, in inventory order.
const (
	ClassLibrary  = "Library modules"
	ClassApp      = "Application runtime module"
	ClassInternal = "Internal tooling modules"
)

// Class reports how a workspace module is governed: the internal/ tree is
// repository tooling (not importable outside pkg.krewire.com/go), app is the
// composite application runtime, and every other module is a public library.
func (m Module) Class() string {
	switch {
	case m.Dir == "internal" || strings.HasPrefix(m.Dir, "internal/"):
		return ClassInternal
	case m.Dir == "app":
		return ClassApp
	default:
		return ClassLibrary
	}
}

// RenderInventory produces the content of InventoryFile.
func RenderInventory(mods []Module, ws Workspace) string {
	var b strings.Builder
	pkgs := 0
	count := map[string]int{}
	for _, m := range mods {
		pkgs += len(m.Packages)
		count[m.Class()]++
	}
	fmt.Fprintf(&b, "# Go Module Inventory\n\n")
	fmt.Fprintf(&b, "<!-- Generated from go.work by internal/devtools/conformance/docscheck. Do not edit by hand.\n")
	fmt.Fprintf(&b, "     Regenerate: cd internal/devtools/conformance && DOCSCHECK_UPDATE=1 go test ./docscheck -run TestModuleInventory -->\n\n")
	fmt.Fprintf(&b, "This is the single source for module and package counts. `go.work` declares **%d modules** ", len(mods))
	fmt.Fprintf(&b, "containing **%d Go packages** (directories with non-test Go files, excluding `testdata`): ", pkgs)
	fmt.Fprintf(&b, "%d libraries, %d application runtime module, and %d internal tooling module. ", count[ClassLibrary], count[ClassApp], count[ClassInternal])
	fmt.Fprintf(&b, "Layer placement and the import rules are in the [Dependency Policy](../foundation/dependency-policy.md). ")
	fmt.Fprintf(&b, "UI and TUI packages live in the separate [`krewire/ui`](https://github.com/krewire/ui) repository.\n")
	for _, class := range []string{ClassLibrary, ClassApp, ClassInternal} {
		if count[class] == 0 {
			continue
		}
		fmt.Fprintf(&b, "\n## %s\n\n", class)
		fmt.Fprintf(&b, "| Module | Import path | Packages | Reference |\n|---|---|---:|---|\n")
		for _, m := range mods {
			if m.Class() != class {
				continue
			}
			ref := "—"
			if m.Page != "" {
				ref = fmt.Sprintf("[%s](./%s)", strings.TrimSuffix(m.Page, ".md"), m.Page)
			}
			fmt.Fprintf(&b, "| `%s` | `%s` | %d | %s |\n", m.Dir, m.Path, len(m.Packages), ref)
		}
	}
	if len(ws.Siblings) > 0 {
		fmt.Fprintf(&b, "\n## Sibling workspace modules\n\n")
		fmt.Fprintf(&b, "These `go.work` members live in other repositories and are not modules of this repository.\n\n")
		for _, s := range ws.Siblings {
			fmt.Fprintf(&b, "- `%s`\n", s)
		}
	}
	return b.String()
}
