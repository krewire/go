package krewire_test

import (
	"encoding/json"
	"flag"
	"os"
	"path/filepath"
	"testing"

	"pkg.krewire.com/go/internal/devtools/conformance/archcheck"
)

var updateDocs = flag.Bool("update", false, "rewrite contract-derived documentation blocks")

func loadContract(t *testing.T) (*archcheck.Contract, string) {
	t.Helper()
	root := repoRoot(t)
	c, err := archcheck.LoadContract(filepath.Join(root, archcheck.DefaultContractPath))
	if err != nil {
		t.Fatal(err)
	}
	return c, root
}

// TestArchitectureContractInventory keeps conformance/architecture.json and
// go.work in agreement (ARCH-C001, ref #161).
func TestArchitectureContractInventory(t *testing.T) {
	c, root := loadContract(t)
	fs, err := c.CheckInventory(root)
	if err != nil {
		t.Fatal(err)
	}
	for _, f := range fs {
		t.Errorf("%s %s: %s", f.Rule, f.Pos, f.Message)
	}
}

// TestArchitectureDocsDeriveFromContract asserts that the layer and exception
// tables in the docs are the contract's own rendering. Run with -update to
// regenerate them after editing the contract.
func TestArchitectureDocsDeriveFromContract(t *testing.T) {
	c, root := loadContract(t)
	blocks := []struct{ file, name, body string }{
		{"docs/foundation/architecture.md", "layers", c.LayerTable()},
		{"docs/foundation/phase0/architecture-contract.md", "layers", c.LayerTable()},
		{"docs/foundation/phase0/architecture-contract.md", "exceptions", c.ExceptionTable()},
		{"docs/foundation/dependency-policy.md", "layers", c.LayerTable()},
		{"docs/foundation/dependency-policy.md", "drivers", c.DriverTable()},
	}
	for _, b := range blocks {
		path := filepath.Join(root, filepath.FromSlash(b.file))
		data, err := os.ReadFile(path)
		if err != nil {
			t.Fatal(err)
		}
		got, ok := archcheck.SyncBlock(string(data), b.name, b.body)
		if !ok {
			t.Errorf("%s: missing archcontract:%s markers", b.file, b.name)
			continue
		}
		if got == string(data) {
			continue
		}
		if *updateDocs {
			if err := os.WriteFile(path, []byte(got), 0o644); err != nil {
				t.Fatal(err)
			}
			continue
		}
		t.Errorf("%s: archcontract:%s block is out of date; run `go test ./internal/devtools/conformance -run TestArchitectureDocs -update`", b.file, b.name)
	}
}

// TestDependencyInventoryIsCurrent fails when go.work, a go.mod, or a go.sum
// changed after docs/foundation/dependency-inventory.json was generated, or
// when the contract version moved (krewire/go#859). Regenerate with
// `go run ./internal/devtools/conformance/cmd/depinventory` from the repository root.
func TestDependencyInventoryIsCurrent(t *testing.T) {
	c, root := loadContract(t)
	data, err := os.ReadFile(filepath.Join(root, "docs", "foundation", "dependency-inventory.json"))
	if err != nil {
		t.Fatal(err)
	}
	var inv struct {
		Schema          string `json:"schema"`
		ContractVersion string `json:"contractVersion"`
		ManifestDigest  string `json:"manifestDigest"`
		Modules         []struct {
			Dir string `json:"dir"`
		} `json:"modules"`
	}
	if err := json.Unmarshal(data, &inv); err != nil {
		t.Fatal(err)
	}
	digest, err := archcheck.ManifestDigest(root)
	if err != nil {
		t.Fatal(err)
	}
	const regen = "; run `go run ./internal/devtools/conformance/cmd/depinventory`"
	if inv.ManifestDigest != digest {
		t.Errorf("dependency inventory is stale: manifests changed since it was generated" + regen)
	}
	if inv.ContractVersion != c.Version {
		t.Errorf("dependency inventory was generated with contract %s, current is %s"+regen, inv.ContractVersion, c.Version)
	}
	if len(inv.Modules) != len(c.CoreUnits()) {
		t.Errorf("inventory covers %d modules, contract has %d"+regen, len(inv.Modules), len(c.CoreUnits()))
	}
}
