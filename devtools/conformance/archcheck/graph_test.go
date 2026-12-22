package archcheck

import (
	"encoding/json"
	"errors"
	"strings"
	"testing"
	"time"
)

// fixtureContract is a small contract covering every rule category. Tests
// mutate a decoded copy to build negative cases.
const fixtureContract = `{
  "schema": "krewire.architecture/v1",
  "version": "1.0.0",
  "layers": [
    {"id": 0, "name": "stdlib", "intra": "acyclic"},
    {"id": 1, "name": "kernel", "intra": "acyclic"},
    {"id": 2, "name": "libraries", "intra": "acyclic"},
    {"id": 3, "name": "tools", "intra": "acyclic"},
    {"id": 4, "name": "platforms", "intra": "isolated"}
  ],
  "units": [
    {"path": "example.com/core/base", "dir": "base", "layer": 1, "kind": "core", "source": "go.work"},
    {"path": "example.com/core/mid", "dir": "mid", "layer": 1, "kind": "core", "source": "go.work"},
    {"path": "example.com/core/lib1", "dir": "lib1", "layer": 2, "kind": "core", "source": "go.work"},
    {"path": "example.com/core/lib2", "dir": "lib2", "layer": 2, "kind": "core", "source": "go.work"},
    {"path": "example.com/adapter", "layer": 2, "kind": "adapter", "source": "documentation"},
    {"path": "example.com/tool", "layer": 3, "kind": "tool", "source": "documentation"},
    {"path": "example.com/p1", "layer": 4, "kind": "platform", "source": "documentation"},
    {"path": "example.com/p2", "layer": 4, "kind": "platform", "source": "documentation"}
  ],
  "rules": [
    {"id": "ARCH-L001", "title": "t", "severity": "error", "remediation": "r"},
    {"id": "ARCH-L002", "title": "t", "severity": "error", "remediation": "r"},
    {"id": "ARCH-L003", "title": "t", "severity": "error", "remediation": "r"},
    {"id": "ARCH-L004", "title": "t", "severity": "error", "remediation": "r"},
    {"id": "ARCH-L005", "title": "t", "severity": "error", "remediation": "r"},
    {"id": "ARCH-L006", "title": "t", "severity": "error", "remediation": "r"},
    {"id": "ARCH-P001", "title": "t", "severity": "error", "remediation": "r"},
    {"id": "ARCH-P002", "title": "t", "severity": "error", "remediation": "r"},
    {"id": "ARCH-C001", "title": "t", "severity": "error", "remediation": "r"},
    {"id": "ARCH-W001", "title": "t", "severity": "warning", "remediation": "r"},
    {"id": "ARCH-X001", "title": "t", "severity": "error", "remediation": "r"},
    {"id": "ARCH-X002", "title": "t", "severity": "error", "remediation": "r"}
  ],
  "forbiddenEdges": [
    {"from": "example.com/core/lib1", "to": "example.com/core/lib2/heavy", "rationale": "keep lib1 light"}
  ],
  "exceptions": []
}`

func fixture(t *testing.T) *Contract {
	t.Helper()
	c, err := ParseContract([]byte(fixtureContract))
	if err != nil {
		t.Fatal(err)
	}
	return c
}

var now = time.Date(2027, 1, 15, 12, 0, 0, 0, time.UTC)

func edge(from, imp, scope string) Edge {
	return Edge{From: from, Import: imp, Scope: scope, Pos: Position{File: "x.go", Line: 1, Col: 1}}
}

func blocking(fs []Finding) []string {
	var out []string
	for _, f := range fs {
		if f.Blocking() {
			out = append(out, f.Rule)
		}
	}
	return out
}

// TestEvaluateRuleCategories pairs a violating and a conforming graph for
// every rule category the graph validator owns.
func TestEvaluateRuleCategories(t *testing.T) {
	cases := []struct {
		name string
		bad  []Edge
		good []Edge
		rule string
	}{
		{"upward layer", []Edge{edge("example.com/core/lib1", "example.com/tool/cmd", EdgeProd)},
			[]Edge{edge("example.com/core/lib1", "example.com/core/base", EdgeProd)}, RuleDownward},
		{"foundation importing a library", []Edge{edge("example.com/core/base", "example.com/core/lib1", EdgeProd)},
			[]Edge{edge("example.com/core/base", "example.com/core/mid", EdgeProd)}, RuleDownward},
		{"isolated peers", []Edge{edge("example.com/p1", "example.com/p2/api", EdgeProd)},
			[]Edge{edge("example.com/p1", "example.com/core/lib1", EdgeProd)}, RulePeerIsolation},
		{"cycle", []Edge{edge("example.com/core/lib1", "example.com/core/lib2", EdgeProd), edge("example.com/core/lib2", "example.com/core/lib1", EdgeTest)},
			[]Edge{edge("example.com/core/lib1", "example.com/core/lib2", EdgeProd)}, RuleAcyclic},
		{"forbidden edge", []Edge{edge("example.com/core/lib1", "example.com/core/lib2/heavy/x", EdgeProd)},
			[]Edge{edge("example.com/core/lib1", "example.com/core/lib2/light", EdgeProd)}, RuleForbiddenEdge},
		{"foundation literal", []Edge{edge("example.com/core/base", "example.com/core/lib1", EdgeLiteral)},
			[]Edge{edge("example.com/core/base", "example.com/core/mid", EdgeLiteral)}, RuleFoundationLiteral},
		{"third-party", []Edge{edge("example.com/core/lib1", "gopkg.in/yaml.v3", EdgeProd)},
			[]Edge{edge("example.com/core/lib1", "net/http", EdgeProd)}, RulePortAdapter},
		{"adapter import", []Edge{edge("example.com/core/lib1", "example.com/adapter/redis", EdgeTest)},
			[]Edge{edge("example.com/adapter", "example.com/core/lib1", EdgeProd)}, RulePortAdapter},
	}
	c := fixture(t)
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got := blocking(c.Evaluate(&Graph{Edges: tc.bad}, EvalOptions{Now: now}))
			if len(got) == 0 || !contains(got, tc.rule) {
				t.Errorf("violation not caught: want %s, got %v", tc.rule, got)
			}
			if got := blocking(c.Evaluate(&Graph{Edges: tc.good}, EvalOptions{Now: now})); len(got) != 0 {
				t.Errorf("conforming graph flagged: %v", got)
			}
		})
	}
}

func contains(s []string, v string) bool {
	for _, x := range s {
		if x == v {
			return true
		}
	}
	return false
}

func TestExceptions(t *testing.T) {
	bad := &Graph{Edges: []Edge{edge("example.com/core/lib1", "gopkg.in/yaml.v3", EdgeProd)}}
	mk := func(scope, review string) *Contract {
		c := fixture(t)
		c.Exceptions = []Exception{{ID: "EXC-001", Rule: RulePortAdapter, From: "example.com/core/lib1", To: "gopkg.in/yaml.v3",
			Scope: scope, Owner: "o", Rationale: "r", ReviewBy: review, Tracking: "#1"}}
		if err := c.Validate(); err != nil {
			t.Fatal(err)
		}
		return c
	}
	t.Run("active exception is reported, not blocking", func(t *testing.T) {
		fs := mk(ScopeProd, "2027-03-31").Evaluate(bad, EvalOptions{Now: now})
		if len(fs) != 1 || fs[0].Severity != "excepted" || fs[0].Exception != "EXC-001" || fs[0].Owner != "o" {
			t.Fatalf("got %+v", fs)
		}
	})
	t.Run("scope mismatch does not apply", func(t *testing.T) {
		if got := blocking(mk(ScopeTest, "2027-03-31").Evaluate(bad, EvalOptions{Now: now})); !contains(got, RulePortAdapter) {
			t.Fatalf("test-scoped exception suppressed a prod edge: %v", got)
		}
	})
	t.Run("expired exception blocks", func(t *testing.T) {
		got := blocking(mk(ScopeProd, "2027-01-14").Evaluate(bad, EvalOptions{Now: now}))
		if !contains(got, RulePortAdapter) || !contains(got, RuleExceptionExpired) {
			t.Fatalf("got %v", got)
		}
	})
	t.Run("review date is inclusive", func(t *testing.T) {
		if got := blocking(mk(ScopeProd, "2027-01-15").Evaluate(bad, EvalOptions{Now: now})); len(got) != 0 {
			t.Fatalf("got %v", got)
		}
	})
	t.Run("stale exception blocks full scans only", func(t *testing.T) {
		c := mk(ScopeProd, "2027-03-31")
		if got := blocking(c.Evaluate(&Graph{}, EvalOptions{Now: now})); !contains(got, RuleExceptionStale) {
			t.Fatalf("got %v", got)
		}
		if got := blocking(c.Evaluate(&Graph{}, EvalOptions{Now: now, Partial: true})); len(got) != 0 {
			t.Fatalf("partial scan reported stale: %v", got)
		}
	})
}

func TestContractValidationRejects(t *testing.T) {
	mutate := func(f func(m map[string]any)) []byte {
		var m map[string]any
		if err := json.Unmarshal([]byte(fixtureContract), &m); err != nil {
			t.Fatal(err)
		}
		f(m)
		b, _ := json.Marshal(m)
		return b
	}
	exc := func(over map[string]any) func(map[string]any) {
		return func(m map[string]any) {
			e := map[string]any{"id": "EXC-001", "rule": "ARCH-P001", "from": "example.com/core/lib1", "to": "gopkg.in/yaml.v3",
				"scope": "prod", "owner": "o", "rationale": "r", "reviewBy": "2027-03-31", "tracking": "#1"}
			for k, v := range over {
				e[k] = v
			}
			m["exceptions"] = []any{e}
		}
	}
	drv := func(over map[string]any) func(map[string]any) {
		return func(m map[string]any) {
			d := map[string]any{"id": "DRV-001", "status": "proposed", "module": "github.com/example/db", "version": "v1.0.0",
				"packages": []any{"github.com/example/db"}, "importers": []any{"example.com/core/lib1/db"},
				"integrationTarget": "DB", "canonicalSource": "https://github.com/example/db", "owner": "vendor", "license": "MIT",
				"maintenanceReview": "m", "securityReview": "s", "closure": []any{"github.com/example/dep@v0.1.0"},
				"rationale": "r", "maintainer": "o", "reviewedOn": "2027-01-01", "reviewBy": "2027-03-31", "tracking": "#1"}
			for k, v := range over {
				d[k] = v
			}
			m["drivers"] = []any{d}
		}
	}
	if _, err := ParseContract(mutate(drv(nil))); err != nil {
		t.Fatalf("valid driver record rejected: %v", err)
	}
	cases := map[string][]byte{
		"unknown field": []byte(strings.Replace(fixtureContract, `"version"`, `"surprise": 1, "version"`, 1)),
		"wrong schema":  mutate(func(m map[string]any) { m["schema"] = "v0" }),
		"rule dropped":  mutate(func(m map[string]any) { m["rules"] = m["rules"].([]any)[1:] }),
		"unimplemented rule": mutate(func(m map[string]any) {
			m["rules"] = append(m["rules"].([]any), map[string]any{"id": "ARCH-Z999", "title": "t", "severity": "error", "remediation": "r"})
		}),
		"exception no owner":     mutate(exc(map[string]any{"owner": ""})),
		"exception wildcard":     mutate(exc(map[string]any{"to": "*"})),
		"exception bad date":     mutate(exc(map[string]any{"reviewBy": "someday"})),
		"exception bad scope":    mutate(exc(map[string]any{"scope": "everything"})),
		"exception unknown unit": mutate(exc(map[string]any{"from": "example.com/nope"})),
		"exception meta rule":    mutate(exc(map[string]any{"rule": "ARCH-X002"})),
		"unit unknown layer":     []byte(strings.Replace(fixtureContract, `"layer": 3`, `"layer": 9`, 1)),
		"obsolete ranked layer": []byte(strings.Replace(fixtureContract, `"intra": "acyclic"},
    {"id": 2`, `"intra": "ranked"},
    {"id": 2`, 1)),
		"driver unverified but approved": mutate(drv(map[string]any{"status": "approved", "owner": "unverified — needs maintainer decision"})),
		"driver package outside module":  mutate(drv(map[string]any{"packages": []any{"github.com/other/x"}})),
		"driver importer not governed":   mutate(drv(map[string]any{"importers": []any{"example.com/adapter/x"}})),
		"driver first-party module":      mutate(drv(map[string]any{"module": "example.com/core/lib2", "packages": []any{"example.com/core/lib2"}})),
		"driver floating version":        mutate(drv(map[string]any{"version": "latest"})),
		"driver bad closure":             mutate(drv(map[string]any{"closure": []any{"github.com/x/y"}})),
		"driver missing license":         mutate(drv(map[string]any{"license": ""})),
		"driver bad status":              mutate(drv(map[string]any{"status": "grandfathered"})),
	}
	for name, data := range cases {
		t.Run(name, func(t *testing.T) {
			if _, err := ParseContract(data); !errors.Is(err, ErrContract) {
				t.Fatalf("accepted: err=%v", err)
			}
		})
	}
}

func TestResolveUsesPathBoundaries(t *testing.T) {
	c := fixture(t)
	if u := c.Resolve("example.com/core/lib1x"); u != nil {
		t.Fatalf("prefix without boundary resolved to %s", u.Path)
	}
	if u := c.Resolve("example.com/core/lib1/sub"); u == nil || u.Path != "example.com/core/lib1" {
		t.Fatalf("got %v", u)
	}
}
