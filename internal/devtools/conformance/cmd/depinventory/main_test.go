package main

import (
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"pkg.krewire.com/go/internal/devtools/conformance/archcheck"
)

func TestStripVariant(t *testing.T) {
	for in, want := range map[string]string{"a/b": "a/b", "a/b [a/b.test]": "a/b", "a/b_test [a/b.test]": "a/b_test"} {
		if got := stripVariant(in); got != want {
			t.Errorf("stripVariant(%q) = %q, want %q", in, got, want)
		}
	}
}

func TestToolDirectives(t *testing.T) {
	got := toolDirectives([]byte("module m\n\ntool example.com/x/cmd/gen\n\ntool (\n\texample.com/y // comment\n)\n"))
	want := []string{"tool example.com/x/cmd/gen", "tool example.com/y"}
	if !slices.Equal(got, want) {
		t.Fatalf("got %q", got)
	}
}

// TestClassify pins how the registry maps to inventory classifications:
// approved/proposed/rejected driver records, closure modules, and modules
// without a record.
func TestClassify(t *testing.T) {
	c, err := archcheck.LoadContract(filepath.Join("..", "..", "archcheck", "testdata", "policy", "contract.json"))
	if err != nil {
		t.Fatal(err)
	}
	cases := []struct {
		ext  External
		want string
	}{
		{External{Module: "github.com/example/officialdb", ProdIn: []string{"lib1"}}, ClassDriverApproved},
		{External{Module: "github.com/example/candidatedb", ProdIn: []string{"lib2"}}, ClassDriverProposed},
		{External{Module: "github.com/example/officialdb-deps", ProdIn: []string{"lib1"}}, ClassClosure},
		{External{Module: "gopkg.in/yaml.v3", ProdIn: []string{"lib1"}, DirectIn: []string{"lib1"}}, ClassProhibited},
		{External{Module: "github.com/stretchr/testify", TestOnlyIn: []string{"lib1"}, DirectIn: []string{"lib1"}}, ClassTestOnly},
		{External{Module: "github.com/kr/pretty", ManifestOnlyIn: []string{"lib1"}}, ClassManifestOnly},
	}
	for _, tc := range cases {
		e := tc.ext
		classify(c, &e)
		if e.Classification != tc.want || e.Disposition == "" {
			t.Errorf("%s: %q (%q), want %q", e.Module, e.Classification, e.Disposition, tc.want)
		}
	}
	e := External{Module: "github.com/example/officialdb-deps", DirectIn: []string{"lib1"}}
	classify(c, &e)
	if !strings.Contains(e.Disposition, "prohibited") {
		t.Errorf("direct import of a closure module not flagged: %q", e.Disposition)
	}
}
