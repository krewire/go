package yaml

import (
	"errors"
	"fmt"
	"io"
	"math"
	"reflect"
	"strings"
	"testing"
	"time"
)

func TestUnmarshalAny(t *testing.T) {
	date := time.Date(2024, 1, 2, 0, 0, 0, 0, time.UTC)
	tests := []struct {
		in   string
		want any
	}{
		{"", nil},
		{"# only a comment\n", nil},
		{"~", nil},
		{"null", nil},
		{"a", "a"},
		{"hello world", "hello world"},
		{"true", true},
		{"False", false},
		{"yes", "yes"}, // YAML 1.1 booleans are strings in any
		{"42", 42},
		{"-17", -17},
		{"0x1F", 31},
		{"0o17", 15},
		{"0777", 511},
		{"0b101", 5},
		{"1_000", 1000},
		{"9223372036854775808", uint64(9223372036854775808)},
		{"1.5", 1.5},
		{"-1.5e3", -1500.0},
		{".5", 0.5},
		{"1e3", 1000.0},
		{"12:30", "12:30"},
		{"2024-01-02", date},
		{"2001-12-14t21:59:43.10-05:00", time.Date(2001, 12, 14, 21, 59, 43, 100000000, time.FixedZone("", -5*3600))},
		{"'it''s'", "it's"},
		{`"tab\there\u00e9\U0001F600\x41\\"`, "tab\there\u00e9\U0001F600A\\"},
		{"\"folded\n  line\n\n  break\"", "folded line\nbreak"},
		{"'single\n\n  break'", "single\nbreak"},
		{"plain\n  continued\n  lines", "plain continued lines"},
		{"a: 1\nb: [x, 'y', \"z\"]\nc: {d: e}\n", map[string]any{"a": 1, "b": []any{"x", "y", "z"}, "c": map[string]any{"d": "e"}}},
		{"- a\n- - b\n  - c\n- d: e\n  f: g\n", []any{"a", []any{"b", "c"}, map[string]any{"d": "e", "f": "g"}}},
		{"k:\n- a\n- b\nl: 1\n", map[string]any{"k": []any{"a", "b"}, "l": 1}},
		{"k: v # comment\n# another\nl: 'x # not a comment'\n", map[string]any{"k": "v", "l": "x # not a comment"}},
		{"key with spaces: v\n\"quoted key\": w\n", map[string]any{"key with spaces": "v", "quoted key": "w"}},
		{"a:\nb: ~\n", map[string]any{"a": nil, "b": nil}},
		{"1: a\ntrue: b\n", map[any]any{1: "a", true: "b"}},
		{"{a: 1, b, c: [], d: {}}", map[string]any{"a": 1, "b": nil, "c": []any{}, "d": map[string]any{}}},
		{"[a: 1, b]", []any{map[string]any{"a": 1}, "b"}},
		{"[1, 2,]", []any{1, 2}},
		{"t: |\n  line one\n  line two\n", map[string]any{"t": "line one\nline two\n"}},
		{"t: |-\n  text\n\n", map[string]any{"t": "text"}},
		{"t: |+\n  text\n\n", map[string]any{"t": "text\n\n"}},
		{"t: >\n  folded\n  text\n\n  para\n   kept\n  end\n", map[string]any{"t": "folded text\npara\n kept\nend\n"}},
		{"t: |2\n    indented\n  base\n", map[string]any{"t": "  indented\nbase\n"}},
		{"t: |\n  no final newline", map[string]any{"t": "no final newline"}},
		{"? long key\n: value\n? |-\n  multi\n  line\n: 2\n", map[string]any{"long key": "value", "multi\nline": 2}},
		{"first\n---\nsecond\n", "first"},
		{"--- inline\n", "inline"},
		{"a: 1\n...\n", map[string]any{"a": 1}},
		{"\ufeffa: 1\r\nb: 2\r\n", map[string]any{"a": 1, "b": 2}},
		{"k:\t1\n", map[string]any{"k": 1}},
	}
	for _, tt := range tests {
		var got any
		if err := Unmarshal([]byte(tt.in), &got); err != nil {
			t.Errorf("Unmarshal(%q): %v", tt.in, err)
			continue
		}
		if !reflect.DeepEqual(got, tt.want) {
			t.Errorf("Unmarshal(%q) = %#v, want %#v", tt.in, got, tt.want)
		}
	}
}

func TestUnmarshalSpecialFloats(t *testing.T) {
	var v []float64
	if err := Unmarshal([]byte("[.inf, -.Inf, .NaN]"), &v); err != nil {
		t.Fatal(err)
	}
	if !math.IsInf(v[0], 1) || !math.IsInf(v[1], -1) || !math.IsNaN(v[2]) {
		t.Errorf("got %v", v)
	}
}

func TestUnmarshalEmptyKeepsValue(t *testing.T) {
	v := map[string]int{"keep": 1}
	if err := Unmarshal([]byte("# nothing\n"), &v); err != nil || v["keep"] != 1 {
		t.Errorf("got %v, %v", v, err)
	}
}

func TestNodePositions(t *testing.T) {
	src := "# head\nname: krewire\nlist:\n  - 'one'\n  - {two: 2}\ntext: |\n  x\nempty:\n"
	var doc Node
	if err := Unmarshal([]byte(src), &doc); err != nil {
		t.Fatal(err)
	}
	var b strings.Builder
	var walk func(n *Node, depth int)
	walk = func(n *Node, depth int) {
		fmt.Fprintf(&b, "%s%d %s %d %d:%d %q\n", strings.Repeat("  ", depth), n.Kind, n.ShortTag(), n.Style, n.Line, n.Column, n.Value)
		for _, c := range n.Content {
			walk(c, depth+1)
		}
	}
	walk(&doc, 0)
	want := `1  0 2:1 ""
  4 !!map 0 2:1 ""
    8 !!str 0 2:1 "name"
    8 !!str 0 2:7 "krewire"
    8 !!str 0 3:1 "list"
    2 !!seq 0 4:3 ""
      8 !!str 4 4:5 "one"
      4 !!map 32 5:5 ""
        8 !!str 0 5:6 "two"
        8 !!int 0 5:11 "2"
    8 !!str 0 6:1 "text"
    8 !!str 8 6:7 "x\n"
    8 !!str 0 8:1 "empty"
    8 !!null 0 8:7 ""
`
	if b.String() != want {
		t.Errorf("node tree:\n%s\nwant:\n%s", b.String(), want)
	}
}

type textValue struct{ s string }

func (v *textValue) UnmarshalText(b []byte) error {
	if string(b) == "bad" {
		return errors.New("bad text")
	}
	v.s = "text:" + string(b)
	return nil
}

type nodeValue struct {
	line int
	kind Kind
}

func (v *nodeValue) UnmarshalYAML(n *Node) error {
	v.line, v.kind = n.Line, n.Kind
	return nil
}

type inner struct {
	Host string `yaml:"host"`
	Port int    `yaml:"port,omitempty"`
}

type config struct {
	inner    `yaml:",inline"`
	Name     string            `yaml:"name"`
	Count    int               `yaml:"count"`
	Ratio    float64           `yaml:"ratio"`
	On       bool              `yaml:"on"`
	Tags     []string          `yaml:"tags"`
	Env      map[string]string `yaml:"env"`
	Ptr      *inner            `yaml:"ptr"`
	Wait     time.Duration     `yaml:"wait"`
	When     time.Time         `yaml:"when"`
	Text     textValue         `yaml:"text"`
	Node     nodeValue         `yaml:"node"`
	Pair     [2]int            `yaml:"pair"`
	Any      any               `yaml:"any"`
	Untagged string
	Skip     string         `yaml:"-"`
	Extra    map[string]any `yaml:",inline"`
}

func TestUnmarshalStruct(t *testing.T) {
	src := `host: example.com
port: 8080
name: demo
count: 3
ratio: 0.25
on: yes
tags: [a, b]
env:
  KEY: value
ptr:
  host: inner
wait: 1m30s
when: 2024-01-02T03:04:05Z
text: hello
node:
  - x
pair: [1, 2]
any: {k: [1, two]}
untagged: u
skip: ignored
other: 7
`
	var c config
	if err := Unmarshal([]byte(src), &c); err != nil {
		t.Fatal(err)
	}
	want := config{
		inner: inner{Host: "example.com", Port: 8080},
		Name:  "demo", Count: 3, Ratio: 0.25, On: true,
		Tags:     []string{"a", "b"},
		Env:      map[string]string{"KEY": "value"},
		Ptr:      &inner{Host: "inner"},
		Wait:     90 * time.Second,
		When:     time.Date(2024, 1, 2, 3, 4, 5, 0, time.UTC),
		Text:     textValue{"text:hello"},
		Node:     nodeValue{line: 16, kind: SequenceNode},
		Pair:     [2]int{1, 2},
		Any:      map[string]any{"k": []any{1, "two"}},
		Untagged: "u",
		Extra:    map[string]any{"skip": "ignored", "other": 7},
	}
	if !reflect.DeepEqual(c, want) {
		t.Errorf("got  %+v\nwant %+v", c, want)
	}
}

func TestTypeErrors(t *testing.T) {
	var c struct {
		A int    `yaml:"a"`
		B string `yaml:"b"`
		C []int  `yaml:"c"`
	}
	err := Unmarshal([]byte("a: x\nb: ok\nc: [1, y, 3]\n"), &c)
	var te *TypeError
	if !errors.As(err, &te) {
		t.Fatalf("err = %v, want *TypeError", err)
	}
	want := "yaml: unmarshal errors:\n  line 1: cannot unmarshal !!str `x` into int\n  line 3: cannot unmarshal !!str `y` into int"
	if err.Error() != want {
		t.Errorf("err = %q\nwant %q", err, want)
	}
	if c.B != "ok" || !reflect.DeepEqual(c.C, []int{1, 3}) {
		t.Errorf("values that decoded were not kept: %+v", c)
	}

	err = Unmarshal([]byte("a: 1\na: 2\n"), &map[string]int{})
	if err == nil || err.Error() != "yaml: unmarshal errors:\n  line 2: mapping key \"a\" already defined at line 1" {
		t.Errorf("duplicate key: %v", err)
	}

	var tv struct {
		T textValue `yaml:"t"`
	}
	if err := Unmarshal([]byte("t: bad\n"), &tv); err == nil || !strings.Contains(err.Error(), "bad text") {
		t.Errorf("TextUnmarshaler error: %v", err)
	}
}

func TestUnmarshalNeedsPointer(t *testing.T) {
	var m map[string]int
	if err := Unmarshal([]byte("a: 1"), m); err == nil {
		t.Error("Unmarshal into a non-pointer succeeded")
	}
}

func TestDecoderStream(t *testing.T) {
	d := NewDecoder(strings.NewReader("a: 1\n---\nb: 2\n...\n---\n- c\n"))
	var got []any
	for {
		var v any
		err := d.Decode(&v)
		if err == io.EOF {
			break
		}
		if err != nil {
			t.Fatal(err)
		}
		got = append(got, v)
	}
	want := []any{map[string]any{"a": 1}, map[string]any{"b": 2}, []any{"c"}}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("got %#v, want %#v", got, want)
	}

	d = NewDecoder(strings.NewReader(""))
	var v any
	if err := d.Decode(&v); err != io.EOF {
		t.Errorf("empty stream: err = %v, want io.EOF", err)
	}
}

func TestDecoderKnownFields(t *testing.T) {
	var c struct {
		Name string `yaml:"name"`
	}
	d := NewDecoder(strings.NewReader("name: x\nnmae: y\n"))
	d.KnownFields(true)
	err := d.Decode(&c)
	want := "yaml: unmarshal errors:\n  line 2: field nmae not found in type struct { Name string \"yaml:\\\"name\\\"\" }"
	if err == nil || err.Error() != want {
		t.Errorf("err = %v\nwant %s", err, want)
	}
}

func TestSyntaxErrors(t *testing.T) {
	tests := []struct{ in, want string }{
		{"a: [1, 2\n", "yaml: line 2: did not find expected ',' or ']'"},
		{"a: 'open\n", "yaml: line 2: found unexpected end of stream while scanning a quoted scalar"},
		{"a: b: c\n", "yaml: line 1: mapping values are not allowed in this context"},
		{"a: 1\n b: 2\n", "yaml: line 2: mapping values are not allowed in this context"},
		{"- a\nb: c\n", "yaml: line 2: did not find expected '-' indicator"},
		{"a:\n  - b\n c: d\n", "yaml: line 3: did not find expected key"},
		{"\ta: 1\n", "yaml: line 1: found character that cannot start any token"},
		{"- \tx\n", "yaml: line 1: found character that cannot start any token"},
		{"a: \"\\q\"\n", "yaml: line 1: found unknown escape character while parsing a quoted scalar"},
		{"t: |0\n x\n", "yaml: line 1: found an indentation indicator equal to 0 while scanning a block scalar"},
		{"a: @x\n", "yaml: line 1: found character that cannot start any token"},
		{"a\nb: c\n", "yaml: line 2: could not find expected ':'"},
		{"a: 1\n---\nb: [\n", ""}, // later documents are not read by Unmarshal...
		{"a: 1\n--- x\nb: 2\n", "yaml: line 3: mapping values are not allowed in this context"}, // ...beyond libyaml's lookahead
		{"x: \xff\n", "yaml: line 1: invalid UTF-8 encoding"},
		{"x: \x01\n", "yaml: line 1: control characters are not allowed"},
		{"...\n", "yaml: line 1: did not find expected node content"},
	}
	for _, tt := range tests {
		var v any
		err := Unmarshal([]byte(tt.in), &v)
		got := ""
		if err != nil {
			got = err.Error()
		}
		if got != tt.want {
			t.Errorf("Unmarshal(%q) error = %q, want %q", tt.in, got, tt.want)
		}
	}
}

func TestUnsupportedFeatures(t *testing.T) {
	tests := []struct{ in, want string }{
		{"a: &x 1\n", "yaml: line 1: anchors are not supported by pkg.krewire.com/go/core/yaml"},
		{"a: *x\n", "yaml: line 1: aliases are not supported by pkg.krewire.com/go/core/yaml"},
		{"a: !!str 1\n", "yaml: line 1: tags are not supported by pkg.krewire.com/go/core/yaml"},
		{"<<: {a: 1}\n", "yaml: line 1: merge keys (<<) are not supported by pkg.krewire.com/go/core/yaml"},
		{"%YAML 1.2\n---\na: 1\n", "yaml: line 1: directives are not supported by pkg.krewire.com/go/core/yaml"},
		{"{? a: b}\n", "yaml: line 1: explicit keys (?) in flow collections are not supported by pkg.krewire.com/go/core/yaml"},
		{": v\n", "yaml: line 1: empty mapping keys are not supported by pkg.krewire.com/go/core/yaml"},
		{"[a]: b\n", "yaml: line 1: flow collections used as mapping keys are not supported by pkg.krewire.com/go/core/yaml"},
		{"a: \"x\u2028y\"\n", "yaml: line 1: line break character U+2028 is not supported by pkg.krewire.com/go/core/yaml"},
	}
	for _, tt := range tests {
		var v any
		err := Unmarshal([]byte(tt.in), &v)
		if err == nil || err.Error() != tt.want {
			t.Errorf("Unmarshal(%q) error = %v, want %q", tt.in, err, tt.want)
		}
	}
}

type marshalSelf struct{ v any }

func (m marshalSelf) MarshalYAML() (any, error) { return m.v, nil }

type textOut struct{}

func (textOut) MarshalText() ([]byte, error) { return []byte("as text"), nil }

func TestMarshal(t *testing.T) {
	s := "p"
	tests := []struct {
		in   any
		want string
	}{
		{nil, "null\n"},
		{"plain", "plain\n"},
		{"", "\"\"\n"},
		{"true", "\"true\"\n"},
		{"yes", "\"yes\"\n"},
		{"123", "\"123\"\n"},
		{"1:20", "\"1:20\"\n"},
		{"null", "\"null\"\n"},
		{" lead", "' lead'\n"},
		{"trail ", "'trail '\n"},
		{"a: b", "'a: b'\n"},
		{"# x", "'# x'\n"},
		{"it's", "it's\n"},
		{"tab\there", "\"tab\\there\"\n"},
		{"emoji \U0001F600", "\"emoji \\U0001F600\"\n"},
		{"é日本", "é日本\n"},
		{"two\nlines", "|-\n    two\n    lines\n"},
		{"two\nlines\n", "|\n    two\n    lines\n"},
		{"two\n\n", "|+\n    two\n\n"},
		{" indented\nline", "|4-\n     indented\n    line\n"},
		{"trailing \nspace", "\"trailing \\nspace\"\n"},
		{42, "42\n"},
		{-1.5, "-1.5\n"},
		{1e21, "1e+21\n"},
		{math.Inf(-1), "-.inf\n"},
		{true, "true\n"},
		{uint8(7), "7\n"},
		{time.Date(2024, 1, 2, 3, 4, 5, 0, time.UTC), "2024-01-02T03:04:05Z\n"},
		{90 * time.Second, "1m30s\n"},
		{[]any{}, "[]\n"},
		{map[string]any{}, "{}\n"},
		{[]string{"a", "b"}, "- a\n- b\n"},
		{map[string]any{"b": 1, "a": []any{"x", map[string]any{"k": "v", "j": nil}}},
			"a:\n    - x\n    - j: null\n      k: v\nb: 1\n"},
		{[]any{[]any{"a", "b"}, map[string]any{"c": []any{"d"}}}, "- - a\n  - b\n- c:\n    - d\n"},
		{map[string]any{"k10": 1, "k2": 2, "K": 3, "a01": 4, "a1": 5, "_x": 6, "1": 7},
			"_x: 6\n\"1\": 7\nK: 3\na1: 5\na01: 4\nk2: 2\nk10: 1\n"},
		{map[any]any{2: "b", 1: "a", "x": "c", true: "d"}, "true: d\n1: a\n2: b\nx: c\n"},
		{map[string]string{strings.Repeat("k", 129): "v"}, "? " + strings.Repeat("k", 129) + "\n: v\n"},
		{map[string]int{"multi\nline": 1}, "? |-\n    multi\n    line\n: 1\n"},
		{&s, "p\n"},
		{marshalSelf{[]int{1}}, "- 1\n"},
		{textOut{}, "as text\n"},
		{struct {
			A     string `yaml:"a,omitempty"`
			B     int    `yaml:"b"`
			C     *int   `yaml:"c,omitempty"`
			inner `yaml:",inline"`
			M     map[string]int `yaml:",inline"`
		}{B: 2, inner: inner{Host: "h"}, M: map[string]int{"z": 9}}, "b: 2\nhost: h\nz: 9\n"},
	}
	for _, tt := range tests {
		out, err := Marshal(tt.in)
		if err != nil {
			t.Errorf("Marshal(%#v): %v", tt.in, err)
			continue
		}
		if string(out) != tt.want {
			t.Errorf("Marshal(%#v)\n got %q\nwant %q", tt.in, out, tt.want)
		}
	}
}

func TestMarshalErrors(t *testing.T) {
	if _, err := Marshal("\xff"); err == nil {
		t.Error("Marshal of invalid UTF-8 succeeded")
	}
	if _, err := Marshal(struct {
		A []int `yaml:"a,flow"`
	}{}); err == nil || !strings.Contains(err.Error(), "flow") {
		t.Errorf("Marshal with ,flow: %v", err)
	}
	if _, err := Marshal(make(chan int)); err == nil {
		t.Error("Marshal of a channel succeeded")
	}
}

// TestRoundTrip checks that what Marshal writes reads back unchanged, as
// config.Vars relies on when it saves and loads a file.
func TestRoundTrip(t *testing.T) {
	in := map[string]any{
		"server":                   map[string]any{"host": "0.0.0.0", "port": "8080"},
		"quoted":                   map[string]any{"bool": "true", "num": "012", "empty": "", "space": " x ", "hash": "a #b", "colon": "a: b"},
		"multi":                    "line one\nline two\n",
		"keep":                     "a\n\n",
		"list":                     []any{"x", "- y", "[z]"},
		strings.Repeat("long", 40): "value",
		"multi\nkey":               "v",
		"unicode":                  "é \U0001F600 \x7f",
	}
	out, err := Marshal(in)
	if err != nil {
		t.Fatal(err)
	}
	var back map[string]any
	if err := Unmarshal(out, &back); err != nil {
		t.Fatalf("%v in:\n%s", err, out)
	}
	if !reflect.DeepEqual(back, in) {
		t.Errorf("round trip changed the value:\n%s\n got %#v", out, back)
	}
}
