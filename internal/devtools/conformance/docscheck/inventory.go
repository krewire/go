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
// and reference page.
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
		if _, err := os.Stat(filepath.Join(root, "docs/modules", dir+".md")); err == nil {
			m.Page = dir + ".md"
		}
		mods = append(mods, m)
	}
	return mods, ws, nil
}

// RenderInventory produces the content of InventoryFile.
func RenderInventory(mods []Module, ws Workspace) string {
	var b strings.Builder
	pkgs := 0
	for _, m := range mods {
		pkgs += len(m.Packages)
	}
	fmt.Fprintf(&b, "# Core Module Inventory\n\n")
	fmt.Fprintf(&b, "<!-- Generated from go.work by conformance/docscheck. Do not edit by hand.\n")
	fmt.Fprintf(&b, "     Regenerate: cd internal/devtools/conformance && DOCSCHECK_UPDATE=1 go test ./docscheck -run TestModuleInventory -->\n\n")
	fmt.Fprintf(&b, "This is the single source for Core module and package counts. `go.work` declares **%d Core modules** ", len(mods))
	fmt.Fprintf(&b, "containing **%d Go packages** (directories with non-test Go files, excluding `testdata`), ", pkgs)
	fmt.Fprintf(&b, "plus **%d sibling modules** resolved from neighbouring repositories.\n\n", len(ws.Siblings))
	fmt.Fprintf(&b, "| Module | Import path | Packages | Reference |\n|---|---|---:|---|\n")
	for _, m := range mods {
		ref := "—"
		if m.Page != "" {
			ref = fmt.Sprintf("[%s](./%s)", strings.TrimSuffix(m.Page, ".md"), m.Page)
		}
		fmt.Fprintf(&b, "| `%s` | `%s` | %d | %s |\n", m.Dir, m.Path, len(m.Packages), ref)
	}
	fmt.Fprintf(&b, "\n## Sibling workspace modules\n\n")
	fmt.Fprintf(&b, "These are `go.work` members that live in other repositories. They are not Core modules; ")
	fmt.Fprintf(&b, "the [source distribution](../foundation/release-and-compatibility.md#11-source-distribution-contract-workspace-complete) bundles them.\n\n")
	for _, s := range ws.Siblings {
		fmt.Fprintf(&b, "- `%s`\n", s)
	}
	return b.String()
}
