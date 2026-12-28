package ssg

import (
	"strings"
	"testing"
)

func TestMinifyCSS(t *testing.T) {
	for _, tc := range []struct{ in, want string }{
		{"/* c */  body {  color : red ;  }\n", "body{color : red}"},
		{"a , b > c { margin : 0 auto ; }", "a,b > c{margin : 0 auto}"},
		{"a :hover{x:y}", "a :hover{x:y}"}, // descendant + pseudo-class keeps its space
		{".w{width:calc(100% - 2 * 1rem)}", ".w{width:calc(100% - 2 * 1rem)}"},
		{`.q::before{content:"  /* not a comment */  ";}`, `.q::before{content:"  /* not a comment */  "}`},
		{".u{background:url( a b.png )}", ".u{background:url( a b.png )}"},
		{`.u{background:url("x).png")}`, `.u{background:url("x).png")}`},
		{"/*! keep licence */\n.a{b:c}", "/*! keep licence */ .a{b:c}"},
		{"@media (min-width: 600px) {\n  .a { b: c; }\n}\n", "@media (min-width: 600px){.a{b: c}}"},
		{"div/**/p{x:y}", "div p{x:y}"},
		{"a{b:c;;}", "a{b:c;}"},
	} {
		got, err := minifyCSS([]byte(tc.in))
		if err != nil {
			t.Errorf("minifyCSS(%q): %v", tc.in, err)
			continue
		}
		if string(got) != tc.want {
			t.Errorf("minifyCSS(%q)\n got %q\nwant %q", tc.in, got, tc.want)
		}
	}
	for _, bad := range []string{"a{/* open", `a{content:"open}`, "a{b:url(x}"} {
		if _, err := minifyCSS([]byte(bad)); err == nil {
			t.Errorf("minifyCSS(%q): want error", bad)
		}
	}
}

func TestMinifyJS(t *testing.T) {
	for _, tc := range []struct{ in, want string }{
		{"// lead\nvar  a = 1;   // trailing\n\n\n  var b = 2 /* inline */ + a;\n", "var a = 1;\nvar b = 2 + a;"},
		{"let s = 'a  // b', t = \"c /* d */\";", "let s = 'a  // b', t = \"c /* d */\";"},
		{"var r = /a\\/\\/b  c/g.test(x) // tail", "var r = /a\\/\\/b  c/g.test(x)"},
		{"x = a / b / c", "x = a / b / c"},
		{"if (ok) /x  y/.test(s)", "if (ok) /x  y/.test(s)"},
		{"f(a) / 2 / g", "f(a) / 2 / g"},
		{"i++ / 2 / j", "i++ / 2 / j"},
		{"return /[/]  x/.source", "return /[/]  x/.source"},
		{"const t = `a  ${ b  +  `c  ${d}  e` }  // f`;", "const t = `a  ${b + `c  ${d}  e`}  // f`;"},
		{"const o = `${ {a: 1}.a }`", "const o = `${{a: 1}.a}`"},
		{"a\n/**/\nb", "a\nb"},
		{"return/**/x", "return x"},
		{"/*! licence */\nf()", "/*! licence */\nf()"},
		{"a = b\n++c", "a = b\n++c"}, // ASI-sensitive line break survives
		{"function f(){}\n/re/.test(s)", "function f(){}\n/re/.test(s)"},
	} {
		got, err := minifyJS([]byte(tc.in))
		if err != nil {
			t.Errorf("minifyJS(%q): %v", tc.in, err)
			continue
		}
		if string(got) != tc.want {
			t.Errorf("minifyJS(%q)\n got %q\nwant %q", tc.in, got, tc.want)
		}
	}
	for _, bad := range []string{"/* open", "'open", "`open ${a}", "`a ${ b", "x = /open"} {
		if _, err := minifyJS([]byte(bad)); err == nil {
			t.Errorf("minifyJS(%q): want error", bad)
		}
	}
}

func TestRunPipeline_MinifyJS(t *testing.T) {
	res, err := RunPipeline(map[string]string{"assets/app.js": "// hi\nconst  a = 1;\n"},
		[]PipelineRule{{Glob: "assets/*.js", Use: []string{"minify-js"}}})
	if err != nil {
		t.Fatal(err)
	}
	if got := res.Assets["assets/app.js"]; got != "const a = 1;" {
		t.Fatalf("minified js = %q", got)
	}
	if _, err := RunPipeline(map[string]string{"assets/bad.js": "/* open"},
		[]PipelineRule{{Glob: "assets/*.js", Use: []string{"minify-js"}}}); err == nil || !strings.Contains(err.Error(), "minify-js") {
		t.Fatalf("broken js error = %v", err)
	}
}
