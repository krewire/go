package archcheck

import (
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"
)

// ruleWording pins the distinct diagnostic of each graph rule, so an upward
// dependency, a cycle, and a third-party dependency can never be confused.
var ruleWording = map[string]string{
	RuleDownward:          "upward dependency: ",
	RulePeerIsolation:     "peer isolation: ",
	RuleAcyclic:           "module cycle: ",
	RuleForbiddenEdge:     "forbidden edge: ",
	RuleFoundationLiteral: "foundation-literal: ",
	RulePackageAcyclic:    "package cycle: ",
	RulePortAdapter:       "third-party dependency: ",
	RuleManifest:          "manifest: ",
}

var policyNow = time.Date(2027, 6, 1, 12, 0, 0, 0, time.UTC)

// TestPolicyFixtures runs every testdata/policy/*.txtar case: the case's
// files are laid over base.txtar, the workspace is scanned against
// testdata/policy/contract.json, and the blocking findings must equal the
// case's "want:" lines exactly ("RULE importer -> imported"; "want: none"
// for a clean case). Together the cases cover every allowed and forbidden
// dependency kind of krewire/krewire#2 and #5.
func TestPolicyFixtures(t *testing.T) {
	c, err := LoadContract(filepath.Join("testdata", "policy", "contract.json"))
	if err != nil {
		t.Fatal(err)
	}
	base := readArchive(t, filepath.Join("testdata", "policy", "base.txtar"))
	cases, _ := filepath.Glob(filepath.Join("testdata", "policy", "*.txtar"))
	var ran int
	for _, file := range cases {
		name := strings.TrimSuffix(filepath.Base(file), ".txtar")
		if name == "base" {
			continue
		}
		ran++
		t.Run(name, func(t *testing.T) {
			a := readArchive(t, file)
			var want []string
			for _, line := range strings.Split(a.comment, "\n") {
				if v, ok := strings.CutPrefix(line, "want: "); ok && v != "none" {
					want = append(want, v)
				}
				if line == "needs: goroot" && gorootSrc() == "" {
					t.Skip("GOROOT not found; dotless paths fall back to the first-element rule")
				}
			}
			if !strings.Contains(a.comment, "want: ") {
				t.Fatal("case declares no want: line")
			}
			root := t.TempDir()
			for n, body := range base.files {
				writeFile(t, filepath.Join(root, filepath.FromSlash(n)), body)
			}
			for n, body := range a.files {
				writeFile(t, filepath.Join(root, filepath.FromSlash(n)), body)
			}
			rep, err := c.Scan(root, Options{Eval: EvalOptions{Now: policyNow}})
			if err != nil {
				t.Fatal(err)
			}
			var got []string
			for _, f := range rep.Findings {
				if !f.Blocking() {
					continue
				}
				got = append(got, fmt.Sprintf("%s %s -> %s", f.Rule, f.Importer, f.Target))
				if w, ok := ruleWording[f.Rule]; ok && !strings.HasPrefix(f.Message, w) {
					t.Errorf("%s message %q does not start with %q", f.Rule, f.Message, w)
				}
				if f.Importer == "" || f.Target == "" || f.Pos.File == "" {
					t.Errorf("diagnostic lacks importer, target, or position: %+v", f)
				}
			}
			slices.Sort(got)
			slices.Sort(want)
			if !slices.Equal(got, want) {
				var b strings.Builder
				_ = rep.WriteText(&b)
				t.Fatalf("blocking findings\n got: %q\nwant: %q\n%s", got, want, b.String())
			}
			if wantExit := map[bool]int{true: ExitClean, false: ExitViolation}[len(want) == 0]; rep.ExitCode() != wantExit {
				t.Fatalf("exit %d, want %d", rep.ExitCode(), wantExit)
			}
		})
	}
	if ran < 20 {
		t.Fatalf("only %d policy fixtures found", ran)
	}
}

// TestDriverRecordLifecycle: an approved driver stops permitting imports once
// its review date passes (and the record itself is reported), and an
// approved record nothing imports is stale.
func TestDriverRecordLifecycle(t *testing.T) {
	c, err := LoadContract(filepath.Join("testdata", "policy", "contract.json"))
	if err != nil {
		t.Fatal(err)
	}
	g := &Graph{Edges: []Edge{{From: "example.com/core/lib1", Pkg: "example.com/core/lib1/dbadapter",
		Import: "github.com/example/officialdb", Scope: EdgeProd, Pos: Position{File: "lib1/dbadapter/adapter.go", Line: 1}}}}
	if got := blocking(c.Evaluate(g, EvalOptions{Now: policyNow})); len(got) != 0 {
		t.Fatalf("approved driver in its adapter: %v", got)
	}
	expired := blocking(c.Evaluate(g, EvalOptions{Now: time.Date(2028, 1, 1, 0, 0, 0, 0, time.UTC)}))
	if !contains(expired, RulePortAdapter) || !contains(expired, RuleExceptionExpired) {
		t.Fatalf("expired driver record: %v", expired)
	}
	if stale := blocking(c.Evaluate(&Graph{}, EvalOptions{Now: policyNow})); !contains(stale, RuleExceptionStale) {
		t.Fatalf("unused approved driver not reported stale: %v", stale)
	}
	if partial := blocking(c.Evaluate(&Graph{}, EvalOptions{Now: policyNow, Partial: true})); len(partial) != 0 {
		t.Fatalf("partial scan reported a stale driver: %v", partial)
	}
}

func TestIsStdlib(t *testing.T) {
	for p, want := range map[string]bool{
		"fmt": true, "net/http": true, "C": true, "unsafe": true, "embed": true,
		"golang.org/x/net/html": false, "gopkg.in/yaml.v3": false, "pkg.krewire.com/go/core": false, "": false,
	} {
		if got := IsStdlib(p); got != want {
			t.Errorf("IsStdlib(%q) = %v, want %v", p, got, want)
		}
	}
	if gorootSrc() != "" && IsStdlib("notstd/thing") {
		t.Error("a dotless path missing from GOROOT was treated as standard library")
	}
}

func TestParseRequires(t *testing.T) {
	src := "module m\n\ngo 1.27\n\nrequire a.com/x v1.0.0\n\nrequire (\n\tb.com/y v0.1.0 // indirect\n\t\"c.com/z\" v2.0.0+incompatible\n)\n\ntool d.com/t\n\nreplace a.com/x => ../x\n"
	got := ParseRequires([]byte(src))
	want := []Require{{"a.com/x", "v1.0.0", false, 5}, {"b.com/y", "v0.1.0", true, 8}, {"c.com/z", "v2.0.0+incompatible", false, 9}}
	if !slices.Equal(got, want) {
		t.Fatalf("got %+v", got)
	}
}

func TestPolicyFixtureContractIsRealistic(t *testing.T) {
	// The real contract must parse with the same code; guard against the
	// fixture drifting from the production schema.
	if _, err := os.Stat(filepath.Join("..", "architecture.json")); err != nil {
		t.Skip("production contract not present")
	}
	if _, err := LoadContract(filepath.Join("..", "architecture.json")); err != nil {
		t.Fatal(err)
	}
}
