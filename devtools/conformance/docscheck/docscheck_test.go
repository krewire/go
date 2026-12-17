package docscheck

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestLinksSkipCode(t *testing.T) {
	src := "See [a](./a.md) and `[b](./b.md)`.\n```\n[c](./c.md)\n```\n[d]: ../d.md\n![img](img.png \"t\")\n"
	var got []string
	for _, l := range Links([]byte(src)) {
		got = append(got, l.Target)
	}
	if strings.Join(got, " ") != "./a.md ../d.md img.png" {
		t.Fatalf("links = %v", got)
	}
}

func TestResolve(t *testing.T) {
	cases := []struct {
		file, target, rel, frag string
		ok                      bool
	}{
		{"docs/a.md", "./b.md#x", "docs/b.md", "x", true},
		{"docs/a.md", "#top", "docs/a.md", "top", true},
		{"docs/a.md", "../README.md", "README.md", "", true},
		{"docs/a.md", "../../hub/x.md", "../hub/x.md", "", false},
	}
	for _, c := range cases {
		rel, frag, ok := Resolve(c.file, c.target)
		if rel != c.rel || frag != c.frag || ok != c.ok {
			t.Errorf("Resolve(%q,%q) = %q %q %v", c.file, c.target, rel, frag, ok)
		}
	}
}

func TestAnchors(t *testing.T) {
	a := Anchors([]byte("# Title\n## 1.1 Source (`x/y`) contract\n## Dup\n## Dup\n```\n# not a heading\n```\n<a id=\"custom\"></a>\n"))
	for _, want := range []string{"title", "11-source-xy-contract", "dup", "dup-1", "custom"} {
		if !a[want] {
			t.Errorf("missing anchor %q in %v", want, a)
		}
	}
	if a["not-a-heading"] {
		t.Error("heading inside a code fence produced an anchor")
	}
}

func TestExceptions(t *testing.T) {
	dir := t.TempDir()
	if err := os.MkdirAll(filepath.Join(dir, "docs/verification"), 0o755); err != nil {
		t.Fatal(err)
	}
	body := `{"exceptions":[
	 {"id":"a","check":"link","file":"x.md","match":"y","owner":"o","rationale":"r","review_by":"2026-01-01"},
	 {"id":"b","check":"link","file":"x.md","match":"z","owner":"","rationale":"r","review_by":"bad"}]}`
	if err := os.WriteFile(filepath.Join(dir, ExceptionsFile), []byte(body), 0o644); err != nil {
		t.Fatal(err)
	}
	ex, err := LoadExceptions(dir)
	if err != nil {
		t.Fatal(err)
	}
	if !ex.Allows("link", "x.md", "y") || ex.Allows("link", "x.md", "nope") {
		t.Fatal("Allows mismatch")
	}
	if u := ex.Unused("link"); len(u) != 1 || u[0] != "b" {
		t.Fatalf("unused = %v", u)
	}
	probs := strings.Join(ex.Validate(time.Date(2026, 6, 1, 0, 0, 0, 0, time.UTC)), "\n")
	for _, want := range []string{`"a" expired`, `"b": id, check`, `"b": review_by`} {
		if !strings.Contains(probs, want) {
			t.Errorf("Validate missing %q in:\n%s", want, probs)
		}
	}
}

func TestWorkUses(t *testing.T) {
	uses, err := WorkUses([]byte("go 1.22\nuse ./a\nuse (\n  \"./b\" // c\n  ../x/y\n)\n"))
	if err != nil || strings.Join(uses, " ") != "../x/y a b" {
		t.Fatalf("uses = %v, %v", uses, err)
	}
}

func TestParseSnippets(t *testing.T) {
	src := "<!-- docs:run id=a session=s requires=krew,go expect=\"x y\" -->\n```bash\necho x y\n```\n" +
		"````markdown\n<!-- docs:run id=ignored -->\n```bash\nfalse\n```\n````\n" +
		"<!-- docs:compile id=b imports=fmt -->\n```go\nfmt.Println()\n```\n<!-- docs:pseudocode -->\n```go\nx\n```\n"
	snips, err := ParseSnippets("f.md", src)
	if err != nil {
		t.Fatal(err)
	}
	if len(snips) != 3 || snips[0].ID != "a" || snips[0].Session != "s" || snips[0].Attrs["expect"] != "x y" ||
		strings.Join(snips[0].Requires(), ",") != "krew,go" || snips[1].Kind != "compile" || snips[2].Kind != "pseudocode" {
		t.Fatalf("snippets = %+v", snips)
	}
	if got := snips[1].GoSource(); !strings.Contains(got, "import (\n\t\"fmt\"\n)") || !strings.Contains(got, "func main() {\nfmt.Println()") {
		t.Fatalf("GoSource = %q", got)
	}
	for _, bad := range []string{"<!-- docs:run -->\n```\nx\n```\n", "<!-- docs:run id=x -->\ntext\n", "<!-- docs:bogus id=x -->\n```\n```\n"} {
		if _, err := ParseSnippets("f.md", bad); err == nil {
			t.Errorf("ParseSnippets(%q) = nil error", bad)
		}
	}
}
