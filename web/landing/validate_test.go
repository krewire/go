package landing

import (
	"encoding/json"
	"go/parser"
	"go/token"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"

	"github.com/krewire/krewire/web/pixel"
)

// sampleValue returns a valid value for a prop spec.
func sampleValue(p Prop) any {
	switch p.Kind {
	case KindBool:
		return true
	case KindEnum:
		return p.Enum[0]
	case KindURL:
		return "/img/sample.png"
	case KindLink:
		return map[string]any{"kind": "page", "target": "about"}
	case KindList:
		item := map[string]any{}
		for _, f := range p.Item {
			item[f.Name] = sampleValue(f)
		}
		return []any{item}
	default:
		switch p.Pixel {
		case pixel.Meta:
			return "123456789012345"
		case pixel.TikTok:
			return "C4ABCDEFGHIJ12345678"
		case pixel.GoogleAds:
			return "AW-123456789/AbC-D_efG"
		}
		v := "sample " + p.Name
		if p.Max > 0 && len(v) > p.Max {
			v = v[:p.Max]
		}
		return v
	}
}

func sampleSection(t *SectionType) Section {
	props := map[string]any{}
	for _, p := range t.Props {
		props[p.Name] = sampleValue(p)
	}
	if t.Heading {
		props["level"] = "2"
	}
	s := Section{Type: t.Type, Props: props}
	if t.Children != NoChildren {
		child := Section{Type: "text", Props: map[string]any{"text": "child"}}
		if t.ChildType != "" {
			child = Section{Type: t.ChildType, Children: []Section{child}}
		}
		s.Children = []Section{child}
	}
	return s
}

// TestValidateDropsPropsOutsideAllowList runs once per section type.
func TestValidateDropsPropsOutsideAllowList(t *testing.T) {
	reg := DefaultRegistry()
	for _, typ := range reg.Types() {
		t.Run(typ, func(t *testing.T) {
			st, _ := reg.Lookup(typ)
			sec := sampleSection(st)
			sec.Props["onclick"] = "alert(1)"
			sec.Props["style"] = "background:url(javascript:x)"
			sec.Props["html"] = "<script>x</script>"
			if items, ok := sec.Props["items"].([]any); ok {
				items[0].(map[string]any)["onmouseover"] = "x"
			}
			out, errs := reg.Validate(Page{SchemaVersion: SchemaVersion, Title: "t", Sections: []Section{sec}})
			got := out.Sections[0].Props
			for _, bad := range []string{"onclick", "style", "html"} {
				if _, ok := got[bad]; ok {
					t.Errorf("prop %q survived validation", bad)
				}
				if !hasRule(errs, "/sections/0/props/"+bad, "unknown_prop") {
					t.Errorf("no unknown_prop error for %q: %v", bad, errs)
				}
			}
			if items, ok := got["items"].([]any); ok {
				if _, ok := items[0].(map[string]any)["onmouseover"]; ok {
					t.Error("item prop outside the allow-list survived")
				}
			}
			for _, p := range st.Props {
				if _, ok := got[p.Name]; !ok {
					t.Errorf("allowed prop %q was dropped (%v)", p.Name, errs)
				}
			}
			for _, e := range errs {
				if e.Rule != "unknown_prop" {
					t.Errorf("unexpected error %v", e)
				}
			}
			if _, err := mustRenderer(t).Render(t.Context(), Request{}, out); err != nil {
				t.Errorf("sample %s does not render: %v", typ, err)
			}
		})
	}
}

func TestValidateStructure(t *testing.T) {
	deep := Section{Type: "text", Props: map[string]any{"text": "deepest"}}
	for i := 0; i < MaxDepth; i++ {
		deep = Section{Type: "group", Children: []Section{deep}}
	}
	page := Page{SchemaVersion: SchemaVersion, Title: "t", Sections: []Section{
		deep,
		{Type: "text", Children: []Section{{Type: "text"}}},
		{Type: "tabs", Children: []Section{{Type: "text"}, {Type: "group", Props: map[string]any{"label": "ok"}}}},
		{ID: "Bad ID", Type: "divider"},
		{ID: "dup", Type: "divider"},
		{ID: "dup", Type: "divider"},
		{Type: "divider", Visibility: Visibility{Device: "tv", Login: "admin"}},
		{Type: "text_image", Props: map[string]any{"image": "/a.png"}},
		{Type: "image_list", Props: map[string]any{"items": []any{map[string]any{"src": "/a.png"}, map[string]any{"src": "data:image/png;base64,AA", "alt": ""}}}},
		{Type: "text", Props: map[string]any{"heading": "Second h1", "level": "1"}},
		{Type: "text", Props: map[string]any{"heading": "Skip", "level": "4"}},
	}}
	page.Sections = append([]Section{{Type: "text", Props: map[string]any{"heading": "Title", "level": "1"}}}, page.Sections...)
	out, errs := Validate(page)
	for _, want := range []struct{ path, rule string }{
		{"/sections/1/children/0/children/0/children/0/children/0/children/0/children", "max_depth"},
		{"/sections/2/children", "children_not_allowed"},
		{"/sections/3/children/0/type", "child_type"},
		{"/sections/4/id", "invalid_id"},
		{"/sections/6/id", "duplicate_id"},
		{"/sections/7/visibility/device", "enum"},
		{"/sections/7/visibility/login", "enum"},
		{"/sections/8/props/alt", "alt_required"},
		{"/sections/9/props/items/0/alt", "required"},
		{"/sections/9/props/items/1/src", "unsafe_url"},
		{"/sections/10/props/heading", "heading_order"},
		{"/sections/11/props/heading", "heading_order"},
	} {
		if !hasRule(errs, want.path, want.rule) {
			t.Errorf("missing %s at %s in\n%v", want.rule, want.path, errs)
		}
	}
	if len(out.Sections[2].Children) != 0 || len(out.Sections[3].Children) != 1 {
		t.Error("misplaced children were not dropped")
	}
	if out.Sections[7].Visibility != (Visibility{}) {
		t.Error("invalid visibility was not reset")
	}
}

// TestContainersNestAndKeepOrder renders containers three levels deep.
func TestContainersNestAndKeepOrder(t *testing.T) {
	out := render(t, mustRenderer(t), Request{}, fixture(t))
	markers := []string{`data-kiw-component="SectionFrame"`, `data-kiw-component="SectionTabs"`, `data-kiw-component="SectionColumns"`, "Sourdough", "Sourdough loaf", "Best cake in town."}
	pos := 0
	for _, m := range markers {
		i := strings.Index(out[pos:], m)
		if i < 0 {
			t.Fatalf("%q missing or out of order", m)
		}
		pos += i
	}
	if !strings.Contains(out, `id="menu-tab-1"`) || !strings.Contains(out, `>Cakes</a>`) {
		t.Error("tab labels come from the child groups")
	}
}

func TestMigrateFromPreviousSchemaVersion(t *testing.T) {
	v1 := `{"schemaVersion": 1, "slug": "index", "title": "Old", "sections": [
	  {"type": "buttons", "props": {"visibleOn": "mobile", "items": [{"label": "Go", "href": "https://example.com"}]}},
	  {"type": "frame", "children": [{"type": "text", "props": {"membersOnly": true, "text": "secret"}}]},
	  {"type": "text_image", "props": {"heading": "Hi", "buttonLabel": "More", "buttonHref": "/more"}}
	]}`
	got, err := Decode([]byte(v1))
	if err != nil {
		t.Fatal(err)
	}
	want := Page{SchemaVersion: SchemaVersion, Slug: "index", Title: "Old", Sections: []Section{
		{Type: "buttons", Visibility: Visibility{Device: "mobile"}, Props: map[string]any{"items": []any{map[string]any{"label": "Go", "link": map[string]any{"kind": "url", "url": "https://example.com"}}}}},
		{Type: "frame", Children: []Section{{Type: "text", Visibility: Visibility{Login: "member"}, Props: map[string]any{"text": "secret"}}}},
		{Type: "text_image", Props: map[string]any{"heading": "Hi", "buttonLabel": "More", "link": map[string]any{"kind": "url", "url": "/more"}}},
	}}
	gj, _ := json.Marshal(got)
	wj, _ := json.Marshal(want)
	if string(gj) != string(wj) {
		t.Fatalf("migrated page\n got %s\nwant %s", gj, wj)
	}
	if _, errs := Validate(got); len(errs) != 0 {
		t.Errorf("migrated page does not validate: %v", errs)
	}
	r := mustRenderer(t)
	if render(t, r, Request{}, got) != render(t, r, Request{}, want) {
		t.Error("migrated page renders differently from its current-version equivalent")
	}
	out := render(t, r, Request{}, got)
	if !strings.Contains(out, `href="https://example.com"`) || !strings.Contains(out, "kiw-vis-mobile") || strings.Contains(out, "secret") {
		t.Error("migrated page does not render correctly")
	}
	noVersion, err := Decode([]byte(`{"title": "x", "sections": []}`))
	if err != nil || noVersion.SchemaVersion != SchemaVersion {
		t.Errorf("a page without schemaVersion is read as version 1: %v %v", noVersion, err)
	}
	if _, err := Decode([]byte(`{"schemaVersion": 99, "title": "x"}`)); err == nil {
		t.Error("a future schemaVersion must be refused")
	}
}

// TestPublishedSchema keeps page.schema.json equal to the registry and checks
// it describes every section type.
func TestPublishedSchema(t *testing.T) {
	gen := DefaultRegistry().JSONSchema()
	if *update {
		if err := os.WriteFile("page.schema.json", gen, 0o644); err != nil {
			t.Fatal(err)
		}
		PageSchema = gen
	}
	if string(PageSchema) != string(gen) {
		t.Fatal("page.schema.json is stale (run go test -update)")
	}
	var doc struct {
		ID   string                    `json:"$id"`
		Defs map[string]map[string]any `json:"$defs"`
	}
	if err := json.Unmarshal(PageSchema, &doc); err != nil {
		t.Fatal(err)
	}
	if doc.ID != SchemaID {
		t.Errorf("$id = %q", doc.ID)
	}
	for _, typ := range DefaultRegistry().Types() {
		if _, ok := doc.Defs["section."+typ]; !ok {
			t.Errorf("schema lacks section.%s", typ)
		}
	}
	// Every section component the registry uses exists in krewire/ui.
	if _, err := NewRenderer(Options{}); err != nil {
		t.Fatal(err)
	}
}

// TestImportsStayLayered: the package uses only the standard library, its
// own module and the krewire/ui modules, and never orm or cloud.
func TestImportsStayLayered(t *testing.T) {
	files, _ := filepath.Glob("*.go")
	allowed := map[string]bool{
		"github.com/krewire/krewire/web/pixel": true,
		"github.com/krewire/krewire/web/ssg":   true,
		"github.com/krewire/krewire/web/qr":    true,
		"github.com/krewire/ui/components":     true,
		"github.com/krewire/ui/kiw":            true,
		"github.com/krewire/ui/widget":         true,
	}
	for _, f := range files {
		if strings.HasSuffix(f, "_test.go") {
			continue
		}
		pf, err := parser.ParseFile(token.NewFileSet(), f, nil, parser.ImportsOnly)
		if err != nil {
			t.Fatal(err)
		}
		for _, imp := range pf.Imports {
			p, _ := strconv.Unquote(imp.Path.Value)
			if strings.Contains(strings.SplitN(p, "/", 2)[0], ".") && !allowed[p] {
				t.Errorf("%s imports %q", f, p)
			}
			if strings.Contains(p, "/orm") || strings.Contains(p, "/cloud") {
				t.Errorf("%s imports %q: web must not depend on orm or cloud", f, p)
			}
		}
	}
}
