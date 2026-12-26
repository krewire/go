package components_test

import (
	"bytes"
	"html/template"
	"strings"
	"testing"

	"pkg.krewire.com/go/ui/components"
	"pkg.krewire.com/go/ui/kiw"
)

func TestRenderer_StaticNestedAndDynamic(t *testing.T) {
	r, err := components.NewRenderer(template.FuncMap{
		"upper": strings.ToUpper,
	})
	if err != nil {
		t.Fatalf("NewRenderer: %v", err)
	}

	type item struct {
		ID   string
		Name string
		Role string
	}
	data := struct {
		Title string
		Items []item
	}{
		Title: "Team",
		Items: []item{{ID: "u1", Name: "Ada", Role: "admin"}},
	}

	src := `<Card Class="p-6">
  <h2>{{upper .Title}}</h2>
  <ThemeSwitch />
  <LangSwitch code="EN" />
  <Brand name="Acme" badge="Beta" />
  {{range .Items}}
    <Stat href="/users/{{.ID}}" label="{{.Name}}" value="{{.Role}}" />
    <Badge Variant="primary" title="User role">{{.Role}}</Badge>
    <Button Variant="outline" Size="sm" Href="/users/{{.ID}}" title="Open {{.Name}}">View {{.Name}}</Button>
  {{end}}
</Card>`

	mod, err := kiw.ParseKiw(src)
	if err != nil {
		t.Fatalf("ParseKiw: %v", err)
	}
	tmpl, err := r.Parse("page", mod.Body)
	if err != nil {
		t.Fatalf("Parse: %v\nbody:\n%s", err, mod.Body)
	}
	var buf bytes.Buffer
	if err := tmpl.Execute(&buf, data); err != nil {
		t.Fatalf("Execute: %v", err)
	}
	out := buf.String()

	for _, want := range []string{
		`data-component="Card"`,
		`<h2>TEAM</h2>`,
		`data-component="ThemeSwitch"`,
		`data-component="LangSwitch"`,
		`data-component="Brand"`,
		`>Acme</span>`,
		`data-component="Stat"`,
		`href="/users/u1"`,
		`data-component="Badge"`,
		`badge-primary`,
		`title="User role"`,
		`>admin</span>`,
		`data-component="Button"`,
		`btn-outline btn-sm`,
		`title="Open Ada"`,
		`View Ada`,
		`</a>`,
	} {
		if !strings.Contains(out, want) {
			t.Errorf("rendered HTML missing %q\ngot:\n%s", want, out)
		}
	}
}

func TestRenderer_LoopVarAndRootInsideNestedComponents(t *testing.T) {
	r, err := components.NewRenderer(nil)
	if err != nil {
		t.Fatalf("NewRenderer: %v", err)
	}
	type project struct {
		Name string
		Slug string
		Kind string
	}
	data := map[string]any{
		"BaseDomain": "krewire.app",
		"Projects":   []project{{Name: "Orders API", Slug: "orders", Kind: "service"}},
	}
	src := `<for item in={Projects}>
  <Card Class="p-4">
    <strong>{item.Name}</strong>
    <Badge Variant="neutral">{item.Kind}</Badge>
    <Button Variant="primary" Size="sm" Href="https://{{$item.Slug}}.{{$.BaseDomain}}" Rel="noopener">Open</Button>
  </Card>
</for>`
	mod, err := kiw.ParseKiw(src)
	if err != nil {
		t.Fatalf("ParseKiw: %v", err)
	}
	tmpl, err := r.Parse("projects", mod.Body)
	if err != nil {
		t.Fatalf("Parse: %v\nbody:\n%s", err, mod.Body)
	}
	var buf bytes.Buffer
	if err := tmpl.Execute(&buf, data); err != nil {
		t.Fatalf("Execute: %v", err)
	}
	out := buf.String()
	for _, want := range []string{
		`Orders API`,
		`>service</span>`,
		`href="https://orders.krewire.app"`,
		`rel="noopener"`,
	} {
		if !strings.Contains(out, want) {
			t.Errorf("missing %q in:\n%s", want, out)
		}
	}
}

func TestRenderer_UndefinedComponent(t *testing.T) {
	r, err := components.NewRenderer(nil)
	if err != nil {
		t.Fatalf("NewRenderer: %v", err)
	}
	tmpl, err := r.Parse("bad", `{{component "DoesNotExist"}}`)
	if err != nil {
		t.Fatalf("Parse: %v", err)
	}
	var buf bytes.Buffer
	if err := tmpl.Execute(&buf, nil); err == nil {
		t.Fatal("expected error for undefined component")
	}
}
