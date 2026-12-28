package yaml

import (
	"bufio"
	"compress/gzip"
	"fmt"
	"os"
	"strconv"
	"strings"
	"testing"
	"time"
)

// testdata/differential.golden.gz records what gopkg.in/yaml.v3 v3.0.1
// returned for 1,900 documents and 1,400 strings: the YAML files of the
// public Krewire repositories (go, ui, krew, krewire.com), the Markdown
// frontmatter and Go string literals of go and krew, generated documents
// that mix every supported construct, and random mutations of all of
// these. A development-only harness that ran both libraries wrote it;
// inputs where the two disagree in the ways the package documentation
// lists, or that use unsupported features, were left out.
//
// Each "=== doc" record has the input ("in"), the decoded any value as
// printed by %#v or "error" ("any"), the node tree ("node"), the error of
// decoding into Golden ("terr", omitted when empty) and, for the
// repository inputs, the Marshal output of that Golden ("typed"). Each
// "=== marshal" record has a string and the Marshal output for it alone
// ("str") or nested in a map and sequence ("nested").

type GoldenInner struct {
	Name    string            `yaml:"name,omitempty"`
	Port    int               `yaml:"port,omitempty"`
	Enabled bool              `yaml:"enabled,omitempty"`
	Tags    []string          `yaml:"tags,omitempty"`
	Env     map[string]string `yaml:"env,omitempty"`
}

type GoldenMeta struct {
	Title string `yaml:"title,omitempty"`
	Draft bool   `yaml:"draft,omitempty"`
}

type Golden struct {
	GoldenMeta `yaml:",inline"`
	A          string         `yaml:"a,omitempty"`
	B          int            `yaml:"b,omitempty"`
	C          float64        `yaml:"c,omitempty"`
	D          bool           `yaml:"d,omitempty"`
	E          []string       `yaml:"e,omitempty"`
	F          map[string]any `yaml:"f,omitempty"`
	G          *GoldenInner   `yaml:"g,omitempty"`
	H          time.Duration  `yaml:"h,omitempty"`
	I          *time.Time     `yaml:"i,omitempty"`
	J          []GoldenInner  `yaml:"j,omitempty"`
	K          uint8          `yaml:"k,omitempty"`
	L          *string        `yaml:"l,omitempty"`
	M          any            `yaml:"m,omitempty"`
	Date       time.Time      `yaml:"date,omitempty"`
	Tags       []string       `yaml:"tags,omitempty"`
	Name       string         `yaml:",omitempty"`
	Port       int            `yaml:",omitempty"`
	Version    string         `yaml:"version,omitempty"`
	Rest       map[string]any `yaml:",inline"`
}

type goldenRecord struct {
	kind   string
	fields map[string]string
}

func readGolden(t *testing.T) []goldenRecord {
	t.Helper()
	f, err := os.Open("testdata/differential.golden.gz")
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	zr, err := gzip.NewReader(f)
	if err != nil {
		t.Fatal(err)
	}
	var recs []goldenRecord
	sc := bufio.NewScanner(zr)
	sc.Buffer(nil, 1<<24)
	for sc.Scan() {
		line := sc.Text()
		switch {
		case line == "" || strings.HasPrefix(line, "#"):
		case strings.HasPrefix(line, "=== "):
			recs = append(recs, goldenRecord{kind: line[4:], fields: map[string]string{}})
		default:
			name, quoted, ok := strings.Cut(line, " ")
			value, err := strconv.Unquote(quoted)
			if !ok || err != nil || len(recs) == 0 {
				t.Fatalf("bad golden line %q", line)
			}
			recs[len(recs)-1].fields[name] = value
		}
	}
	if err := sc.Err(); err != nil {
		t.Fatal(err)
	}
	return recs
}

func dumpNode(n *Node, b *strings.Builder) {
	fmt.Fprintf(b, "%d %s %d %d:%d %q\n", n.Kind, n.Tag, n.Style, n.Line, n.Column, n.Value)
	for _, c := range n.Content {
		dumpNode(c, b)
	}
}

func TestDifferentialGolden(t *testing.T) {
	recs := readGolden(t)
	if len(recs) < 3000 {
		t.Fatalf("golden file has %d records, want at least 3000", len(recs))
	}
	failures := 0
	fail := func(format string, args ...any) {
		failures++
		if failures <= 20 {
			t.Errorf(format, args...)
		}
	}
	for _, r := range recs {
		in := r.fields["in"]
		switch r.kind {
		case "doc":
			var v any
			err := Unmarshal([]byte(in), &v)
			if want := r.fields["any"]; want == "error" {
				if err == nil {
					fail("Unmarshal(%q) = %#v, want an error", in, v)
				}
				continue
			} else if err != nil {
				fail("Unmarshal(%q): %v", in, err)
				continue
			} else if got := fmt.Sprintf("%#v", v); got != want {
				fail("Unmarshal(%q)\n got %s\nwant %s", in, got, want)
			}
			var n Node
			if err := Unmarshal([]byte(in), &n); err != nil {
				fail("Unmarshal(%q, *Node): %v", in, err)
				continue
			}
			var b strings.Builder
			dumpNode(&n, &b)
			if got := b.String(); got != r.fields["node"] {
				fail("node tree of %q\n got %s\nwant %s", in, got, r.fields["node"])
			}
			var g Golden
			err = Unmarshal([]byte(in), &g)
			gotErr := ""
			if err != nil {
				gotErr = err.Error()
			}
			// The harness declared Golden in package main.
			if want := strings.ReplaceAll(r.fields["terr"], "main.Golden", "yaml.Golden"); gotErr != want {
				fail("Unmarshal(%q, *Golden) error\n got %q\nwant %q", in, gotErr, want)
			}
			want, ok := r.fields["typed"]
			if !ok {
				continue
			}
			out, err := Marshal(g)
			if err != nil {
				fail("Marshal(Golden from %q): %v", in, err)
				continue
			}
			if string(out) != want {
				fail("Golden decoded from %q marshals to\n%s\nwant\n%s", in, out, want)
			}
		case "marshal str", "marshal nested":
			var v any = in
			if r.kind == "marshal nested" {
				v = map[string]any{in: []any{in, map[string]any{"k": in}}}
			}
			out, err := Marshal(v)
			got := string(out)
			if err != nil {
				got = "error"
			}
			if got != r.fields["out"] {
				fail("Marshal(%#v)\n got %q\nwant %q", v, got, r.fields["out"])
			}
		default:
			t.Fatalf("unknown golden record kind %q", r.kind)
		}
	}
	if failures > 20 {
		t.Errorf("... %d failures in all", failures)
	}
}
