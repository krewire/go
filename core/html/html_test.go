package html

import (
	"bytes"
	"errors"
	"fmt"
	"io"
	"strings"
	"testing"
)

func render(t *testing.T, n *Node) string {
	t.Helper()
	var b bytes.Buffer
	if err := Render(&b, n); err != nil {
		t.Fatalf("Render: %v", err)
	}
	return b.String()
}

// TestParseGolden checks Parse, ParseFragment and Render against outputs
// recorded from the reference HTML5 parser the package replaces
// (golang.org/x/net/html v0.62.0). Before it was retired, the package was
// differentially tested against that parser on the repository's HTML,
// templates and fixtures and on several hundred thousand random inputs.
func TestParseGolden(t *testing.T) {
	body := &Node{Type: ElementNode, Data: "body"}
	for _, tc := range parseGolden {
		doc, err := Parse(strings.NewReader(tc.in))
		if err != nil {
			t.Fatalf("Parse(%q): %v", tc.in, err)
		}
		if got := render(t, doc); got != tc.doc {
			t.Errorf("Parse(%q)\n got %q\nwant %q", tc.in, got, tc.doc)
		}
		nodes, err := ParseFragment(strings.NewReader(tc.in), body)
		if err != nil {
			t.Fatalf("ParseFragment(%q): %v", tc.in, err)
		}
		var b strings.Builder
		for _, n := range nodes {
			if n.Parent != nil || n.PrevSibling != nil || n.NextSibling != nil {
				t.Errorf("ParseFragment(%q): node %q not detached", tc.in, n.Data)
			}
			b.WriteString(render(t, n))
		}
		if got := b.String(); got != tc.frag {
			t.Errorf("ParseFragment(%q)\n got %q\nwant %q", tc.in, got, tc.frag)
		}
	}
}

func TestParseTooDeep(t *testing.T) {
	_, err := Parse(strings.NewReader(strings.Repeat("<div>", 600)))
	if err == nil || !strings.Contains(err.Error(), "512") {
		t.Fatalf("err = %v, want nesting limit error", err)
	}
	if _, err := Parse(strings.NewReader(strings.Repeat("<div>", 500))); err != nil {
		t.Fatalf("500 levels: %v", err)
	}
}

type errReader struct{}

func (errReader) Read([]byte) (int, error) { return 0, errors.New("boom") }

func TestParseReadError(t *testing.T) {
	if _, err := Parse(errReader{}); err == nil || err.Error() != "boom" {
		t.Fatalf("err = %v", err)
	}
	if _, err := ParseFragment(strings.NewReader("x"), &Node{Type: TextNode}); err == nil {
		t.Fatal("non-element context accepted")
	}
}

func tokens(in string) []string {
	z := NewTokenizer(strings.NewReader(in))
	var out []string
	for z.Next() != ErrorToken {
		tk := z.Token()
		s := fmt.Sprintf("%d:%s", tk.Type, tk.Data)
		for _, a := range tk.Attr {
			s += fmt.Sprintf(" %s=%q", a.Key, a.Val)
		}
		out = append(out, s)
	}
	if z.Err() != io.EOF {
		out = append(out, "err:"+z.Err().Error())
	}
	return out
}

func TestTokenizer(t *testing.T) {
	const (
		text  = "1:"
		start = "2:"
		end   = "3:"
		self  = "4:"
		cmt   = "5:"
		dt    = "6:"
	)
	for _, tc := range []struct {
		in   string
		want []string
	}{
		{"a<b>c</b>", []string{text + "a", start + "b", text + "c", end + "b"}},
		{`<A HREF="x" b=y c d='&amp;'>`, []string{start + `a href="x" b="y" c="" d="&"`}},
		{"<br/><img src=a/>", []string{self + "br", start + `img src="a/"`}},
		{"<x a=1 a=2 A=3>", []string{start + `x a="1"`}},
		{"<x\x00/=p<script>>", []string{start + "x\ufffd =p<script=\"\"", text + ">"}},
		{"<!-- c --><!---->x<!--a--!>", []string{cmt + " c ", cmt, text + "x", cmt + "a"}},
		{"<!--a--!", []string{cmt + "a"}},
		{"<?php x ?>", []string{cmt + "?php x ?"}},
		{"</>x</ y>", []string{cmt, text + "x", cmt + " y"}},
		{"<!DOCTYPE html>", []string{dt + "html"}},
		{"<a b", nil},
		{"x<y", []string{text + "x"}}, // a tag cut off by EOF is dropped
		{"x<", []string{text + "x<"}},
		{"<script>if (a<b) x()</script>", []string{start + "script", text + "if (a<b) x()", end + "script"}},
		{"<script><!--<script></script>y</script>z", []string{start + "script", text + "<!--<script></script>y", end + "script", text + "z"}},
		{"<script><!--</script>z", []string{start + "script", text + "<!--", end + "script", text + "z"}},
		{"<script>a</script", []string{start + "script", text + "a</script"}},
		{"<title>&amp;<b></title>", []string{start + "title", text + "&<b>", end + "title"}},
		{"<style>&amp;</style>", []string{start + "style", text + "&amp;", end + "style"}},
		{"<plaintext></plaintext>", []string{start + "plaintext", text + "</plaintext>"}},
		{"<p title='&notit; &not &copy=1 &amp=2'>&notit;", []string{start + `p title="&notit; ¬ &copy=1 &amp=2"`, text + "¬it;"}},
		{"&#0;&#x110000;&#128;&lt", []string{text + "\ufffd\ufffd\u20ac<"}},
	} {
		got := tokens(tc.in)
		if fmt.Sprint(got) != fmt.Sprint(tc.want) {
			t.Errorf("tokens(%q)\n got %q\nwant %q", tc.in, got, tc.want)
		}
	}
}

func TestTokenizerCDATA(t *testing.T) {
	z := NewTokenizer(strings.NewReader("<![CDATA[a&amp;<b]]>"))
	z.AllowCDATA(true)
	if z.Next() != TextToken || string(z.Text()) != "a&<b" {
		t.Fatalf("CDATA = %q", z.Text())
	}
	z = NewTokenizer(strings.NewReader("<![CDATA[x]]>"))
	if z.Next() != CommentToken || string(z.Text()) != "[CDATA[x]]" {
		t.Fatalf("CDATA outside foreign content = %q", z.Text())
	}
}

func TestEscape(t *testing.T) {
	if got := EscapeString(`<a href="x">'&'` + "\r"); got != "&lt;a href=&#34;x&#34;&gt;&#39;&amp;&#39;&#13;" {
		t.Errorf("EscapeString = %q", got)
	}
	if got := UnescapeString("&lt;&amp;&notin;&#65;"); got != "<&∉A" {
		t.Errorf("UnescapeString = %q", got)
	}
}

func TestNodeEditing(t *testing.T) {
	p := &Node{Type: ElementNode, Data: "p"}
	a, b, c := &Node{Type: TextNode, Data: "a"}, &Node{Type: TextNode, Data: "b"}, &Node{Type: TextNode, Data: "c"}
	p.AppendChild(c)
	p.InsertBefore(a, c)
	p.InsertBefore(b, c)
	if got := render(t, p); got != "<p>abc</p>" {
		t.Fatalf("got %q", got)
	}
	p.RemoveChild(b)
	if got := render(t, p); got != "<p>ac</p>" || b.Parent != nil || a.NextSibling != c || c.PrevSibling != a {
		t.Fatalf("after remove: %q", got)
	}
	raw := &Node{Type: RawNode, Data: "<b>&</b>"}
	p.AppendChild(raw)
	if got := render(t, p); got != "<p>ac<b>&</b></p>" {
		t.Fatalf("raw: %q", got)
	}
}

// TestRenderEscapesForeignRawText guards against mutation XSS: text of a
// raw-text element below a foreign element is escaped, because re-parsing
// would not treat it as raw text.
func TestRenderEscapesForeignRawText(t *testing.T) {
	svg := &Node{Type: ElementNode, Data: "svg", Namespace: "svg"}
	style := &Node{Type: ElementNode, Data: "style"}
	svg.AppendChild(style)
	style.AppendChild(&Node{Type: TextNode, Data: "</style><img src=x onerror=alert(1)>"})
	if got := render(t, svg); strings.Contains(got, "<img") {
		t.Fatalf("unescaped: %q", got)
	}
}
