package kiw

import (
	"html/template"
	"strings"
	"testing"
)

func TestDesugar_NestedFor(t *testing.T) {
	src := `<table><for row in={rows}><tr><for cell in={row}><td>{cell}</td></for></tr></for></table>`
	got, _ := DesugarTemplate(src)
	want := `<table>{{range $row := .Rows}}<tr>{{range $cell := $row}}<td>{{$cell}}</td>{{end}}</tr>{{end}}</table>`
	if got != want {
		t.Fatalf("desugar:\n got %s\nwant %s", got, want)
	}
	tpl := template.Must(template.New("t").Parse(got))
	var b strings.Builder
	if err := tpl.Execute(&b, map[string]any{"Rows": [][]string{{"a", "b"}, {"c"}}}); err != nil {
		t.Fatal(err)
	}
	if b.String() != `<table><tr><td>a</td><td>b</td></tr><tr><td>c</td></tr></table>` {
		t.Errorf("render = %s", b.String())
	}
}

func TestDesugar_NestedForOuterScope(t *testing.T) {
	src := `<for g, i in={groups}><for item in={g.items}>{item.label}{label}{i}</for></for>`
	got, _ := DesugarTemplate(src)
	want := `{{range $i, $g := .Groups}}{{range $item := $g.Items}}{{$item.Label}}{{$.Label}}{{$i}}{{end}}{{end}}`
	if got != want {
		t.Fatalf("desugar:\n got %s\nwant %s", got, want)
	}
}

func TestDesugar_UnclosedForLeftAlone(t *testing.T) {
	src := `<for item in={items}><li>{item}</li>`
	got, _ := DesugarTemplate(src)
	if !strings.Contains(got, "<for item in=") {
		t.Errorf("unclosed block should be left for Lint to report, got %s", got)
	}
}
