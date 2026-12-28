package docscheck

import (
	"encoding/json"
	"os"
	"path/filepath"
	"testing"
)

func TestExtractRegistryFixture(t *testing.T) {
	reg, err := ExtractRegistry("testdata/krew")
	if err != nil {
		t.Fatal(err)
	}
	got, _ := json.Marshal(reg.Commands)
	want := `[{"name":"build","group":"build","flags":["debug","minify","output"]},` +
		`{"name":"chat","group":"agent","core":true,"flags":["debug","model"]},` +
		`{"name":"dashboard","group":"develop","hidden":true,"flags":["debug","minify","output"]},` +
		`{"name":"info","group":"inspect","flags":[]}]`
	if string(got) != want {
		t.Fatalf("registry\n got %s\nwant %s", got, want)
	}
}

// TestRecordedRegistryMatchesKrew compares the recorded registry with a
// sibling krew checkout when one is present (the CI docs job clones it).
func TestRecordedRegistryMatchesKrew(t *testing.T) {
	root, _ := repo(t)
	krew := filepath.Join(root, "..", "krew")
	if _, err := os.Stat(filepath.Join(krew, "core", "cli", "app.go")); err != nil {
		t.Skip("no sibling krew checkout; the CI docs job runs cmd/krewregistry -check")
	}
	live, err := ExtractRegistry(krew)
	if err != nil {
		t.Fatal(err)
	}
	rec, err := LoadRegistry(root)
	if err != nil {
		t.Fatal(err)
	}
	a, _ := json.Marshal(live)
	b, _ := json.Marshal(rec)
	if string(a) != string(b) {
		t.Fatalf("%s is stale against ../krew; regenerate: cd internal/devtools/conformance && go run ./cmd/krewregistry -krew ../../../../krew", RegistryFile)
	}
}
