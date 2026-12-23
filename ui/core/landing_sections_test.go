package ui_test

// Rendering tests for the landing-page section components (krewire/ui#13).
// Each component is desugared by the .kiw parser and executed with
// html/template, the same path a server renderer uses.

import (
	"bytes"
	"encoding/json"
	"html/template"
	"os"
	"regexp"
	"strings"
	"testing"
	"unicode"

	"pkg.krewire.com/go/ui/components"
	"pkg.krewire.com/go/ui/kiw"
	"pkg.krewire.com/go/ui/widget"
)

func landingComponents(t *testing.T) []string {
	t.Helper()
	for _, p := range components.Packs() {
		if p.Name == "landing" {
			return p.Components
		}
	}
	t.Fatal(`pack "landing" is missing`)
	return nil
}

var landingTemplates = map[string]*template.Template{}

func renderSection(t *testing.T, name string, props map[string]any) string {
	t.Helper()
	tpl, ok := landingTemplates[name]
	if !ok {
		src, err := components.Get(name)
		if err != nil {
			t.Fatal(err)
		}
		mod, err := kiw.ParseKiw(string(src))
		if err != nil {
			t.Fatalf("%s: %v", name, err)
		}
		tpl, err = template.New(name).Parse(mod.Body)
		if err != nil {
			t.Fatalf("%s: %v\n%s", name, err, mod.Body)
		}
		landingTemplates[name] = tpl
	}
	var buf bytes.Buffer
	if err := tpl.Execute(&buf, exported(props)); err != nil {
		t.Fatalf("%s: %v", name, err)
	}
	return buf.String()
}

// exported converts lowerCamel prop keys to the field spelling the desugared
// template reads (visibleOn -> VisibleOn), recursively.
func exported(v any) any {
	switch x := v.(type) {
	case map[string]any:
		out := make(map[string]any, len(x))
		for k, val := range x {
			r := []rune(k)
			r[0] = unicode.ToUpper(r[0])
			out[string(r)] = exported(val)
		}
		return out
	case []any:
		out := make([]any, len(x))
		for i, val := range x {
			out[i] = exported(val)
		}
		return out
	case []map[string]any:
		out := make([]any, len(x))
		for i, val := range x {
			out[i] = exported(val)
		}
		return out
	default:
		return v
	}
}

func landingExamples(t *testing.T) map[string][]map[string]any {
	t.Helper()
	raw, err := os.ReadFile("../components/components.schema.json")
	if err != nil {
		t.Fatal(err)
	}
	var doc struct {
		Definitions struct {
			LandingSections struct {
				Definitions map[string]struct {
					Examples []map[string]any `json:"examples"`
				} `json:"definitions"`
			} `json:"landingSections"`
		} `json:"definitions"`
	}
	if err := json.Unmarshal(raw, &doc); err != nil {
		t.Fatal(err)
	}
	out := map[string][]map[string]any{}
	for k, v := range doc.Definitions.LandingSections.Definitions {
		out[k] = v.Examples
	}
	return out
}

// withSlots fills the container slots of an example with rendered children,
// as the section renderer does.
func withSlots(t *testing.T, name string, props map[string]any) map[string]any {
	child := func(text string) template.HTML {
		return template.HTML(renderSection(t, "SectionText", map[string]any{"text": text}))
	}
	switch name {
	case "SectionFrame", "SectionGroup", "SectionTemplate", "SectionCurtain":
		props["body"] = child("slot " + name)
	case "SectionColumns":
		props["items"] = []any{map[string]any{"content": child("column one")}, map[string]any{"content": child("column two")}}
	case "SectionTabs":
		props["items"] = []any{map[string]any{"label": "Monthly", "content": child("panel one")}, map[string]any{"label": "Yearly", "content": child("panel two")}}
	case "SectionCarousel":
		props["items"] = []any{map[string]any{"label": "1 of 2", "content": child("slide one")}, map[string]any{"label": "2 of 2", "content": child("slide two")}}
	}
	if _, ok := props["id"]; !ok {
		props["id"] = "s-" + strings.ToLower(strings.TrimPrefix(name, "Section"))
	}
	return props
}

var hiddenAttrRe = regexp.MustCompile(`<[a-z]+ class="([^"]*)"[^>]*\shidden[\s>]`)

// TestLandingSectionsRenderWithoutJavaScript is the progressive-enhancement
// test: every section renders on the server from its schema example, its
// markup carries no script, and everything a visitor needs is in the HTML.
// Only controls that need a script to work start hidden.
func TestLandingSectionsRenderWithoutJavaScript(t *testing.T) {
	examples := landingExamples(t)
	enhancementOnly := map[string]bool{"kui-sfaq-search": true, "kui-sfaq-empty": true, "kui-scar-btn kui-scar-prev": true, "kui-scar-btn kui-scar-next": true}
	for _, name := range landingComponents(t) {
		t.Run(name, func(t *testing.T) {
			if len(examples[name]) == 0 {
				t.Fatal("no schema example")
			}
			for _, ex := range examples[name] {
				out := renderSection(t, name, withSlots(t, name, ex))
				if !strings.Contains(out, `data-kui-component="`+name+`"`) {
					t.Errorf("missing data-kui-component: %s", out)
				}
				if strings.Contains(out, "<script") {
					t.Error("section markup must not contain a script")
				}
				for _, m := range hiddenAttrRe.FindAllStringSubmatch(out, -1) {
					if !enhancementOnly[m[1]] {
						t.Errorf("element %q starts hidden; content must be reachable without JavaScript", m[1])
					}
				}
			}
		})
	}

	faq := renderSection(t, "SectionFAQ", withSlots(t, "SectionFAQ", examples["SectionFAQ"][0]))
	for _, want := range []string{"Do you deliver?", "Yes, every day before noon.", "Can I pay on delivery?", "Yes, cash or QRIS."} {
		if !strings.Contains(faq, want) {
			t.Errorf("FAQ without JavaScript must list every item; %q missing", want)
		}
	}
	tabs := renderSection(t, "SectionTabs", withSlots(t, "SectionTabs", map[string]any{}))
	for _, want := range []string{"panel one", "panel two", `href="#s-tabs-panel-1"`} {
		if !strings.Contains(tabs, want) {
			t.Errorf("tabs without JavaScript must render every panel and link it; %q missing", want)
		}
	}
	car := renderSection(t, "SectionCarousel", withSlots(t, "SectionCarousel", map[string]any{}))
	for _, want := range []string{"slide one", "slide two", `href="#s-carousel-slide-1"`} {
		if !strings.Contains(car, want) {
			t.Errorf("carousel without JavaScript must render every slide; %q missing", want)
		}
	}
	order := renderSection(t, "SectionOrderForm", withSlots(t, "SectionOrderForm", examples["SectionOrderForm"][0]))
	for _, want := range []string{`<form class="kui-sorder-form" method="post" action="/order">`, `type="submit"`, `name="phone"`, `type="tel"`} {
		if !strings.Contains(order, want) {
			t.Errorf("order form must post without JavaScript; %q missing", want)
		}
	}
}

// TestLandingVisibleOnIsDeterministicCSS: visibleOn only adds a class, and
// rendering is a pure function of the props, so the server and a client
// rendering the same data produce byte-identical markup.
func TestLandingVisibleOnIsDeterministicCSS(t *testing.T) {
	for _, name := range landingComponents(t) {
		base := withSlots(t, name, map[string]any{"heading": "Hello", "visibleOn": "all"})
		all := renderSection(t, name, base)
		for _, device := range []string{"desktop", "mobile"} {
			base["visibleOn"] = device
			first := renderSection(t, name, base)
			second := renderSection(t, name, base)
			if first != second {
				t.Errorf("%s: rendering is not deterministic", name)
			}
			if !strings.Contains(first, "kui-vis-"+device) {
				t.Errorf("%s: visibleOn=%s does not add kui-vis-%s", name, device, device)
			}
			if strings.Replace(first, "kui-vis-"+device, "kui-vis-all", 1) != all {
				t.Errorf("%s: visibleOn=%s changes more than one class", name, device)
			}
		}
	}
}

// TestLandingContainersNestInOrder nests containers four levels deep and
// checks every level renders, in order.
func TestLandingContainersNestInOrder(t *testing.T) {
	text := func(s string) template.HTML {
		return template.HTML(renderSection(t, "SectionText", map[string]any{"text": s}))
	}
	frame := renderSection(t, "SectionFrame", map[string]any{"heading": "L4 frame", "level": "3", "body": text("L5 text")})
	tabs := renderSection(t, "SectionTabs", map[string]any{"id": "inner-tabs", "items": []any{
		map[string]any{"label": "First", "content": template.HTML(frame)},
		map[string]any{"label": "Second", "content": text("L4 second tab")},
	}})
	carousel := renderSection(t, "SectionCarousel", map[string]any{"id": "inner-car", "items": []any{
		map[string]any{"label": "1 of 1", "content": text("L3 slide")},
	}})
	cols := renderSection(t, "SectionColumns", map[string]any{"cols": "2", "items": []any{
		map[string]any{"content": template.HTML(tabs)},
		map[string]any{"content": template.HTML(carousel)},
	}})
	group := renderSection(t, "SectionGroup", map[string]any{"body": template.HTML(cols)})
	page := renderSection(t, "SectionFrame", map[string]any{"heading": "L0", "body": template.HTML(group)})

	markers := []string{`SectionFrame`, `SectionGroup`, `SectionColumns`, `SectionTabs`, "L4 frame", "L5 text", "L4 second tab", `SectionCarousel`, "L3 slide"}
	pos := -1
	for _, m := range markers {
		i := strings.Index(page[pos+1:], m)
		if i < 0 {
			t.Fatalf("marker %q missing or out of order", m)
		}
		pos += 1 + i
	}
	if strings.Count(page, `<h3 class="kui-sec-heading">L4 frame</h3>`) != 1 {
		t.Error("nested heading level was not honoured")
	}
}

// TestLandingEscapesEverythingButTheSafePath renders every section with
// hostile values in every string prop. Nothing may come through as markup or
// as an executable URL; only HTML from widget.SanitizeHTML (krewire/ui#9) and
// renderer-produced slots are emitted unescaped.
func TestLandingEscapesEverythingButTheSafePath(t *testing.T) {
	const evil = `<script>alert(1)</script><img src=x onerror=alert(2)>`
	const evilURL = "javascript:alert(3)"
	examples := landingExamples(t)
	for _, name := range landingComponents(t) {
		ex := examples[name][0]
		props := poison(ex, evil, evilURL).(map[string]any)
		props["id"] = "safe-id"
		out := renderSection(t, name, props)
		for _, bad := range []string{"<script>alert", "<img src=x", "javascript:"} {
			if strings.Contains(out, bad) {
				t.Errorf("%s: hostile input rendered as markup (%q)", name, bad)
			}
		}
	}

	clean := widget.SanitizeHTML(`<p>Hello <strong>there</strong></p><script>alert(1)</script><a href="javascript:alert(1)">x</a><img src="data:text/html,x" onerror="alert(1)">`)
	out := renderSection(t, "SectionText", map[string]any{"text": clean})
	if !strings.Contains(out, "<p>Hello <strong>there</strong></p>") {
		t.Errorf("sanitized HTML should render as markup: %s", out)
	}
	for _, bad := range []string{"<script", "javascript:", "data:text/html", "onerror"} {
		if strings.Contains(out, bad) {
			t.Errorf("sanitizer let %q through: %s", bad, out)
		}
	}
}

// poison replaces every string in v with a hostile value: URL-like props get
// an executable URL, everything else an HTML payload.
func poison(v any, evil, evilURL string) any {
	urlKeys := map[string]bool{"href": true, "src": true, "action": true, "image": true, "avatar": true, "buttonHref": true}
	switch x := v.(type) {
	case map[string]any:
		out := map[string]any{}
		for k, val := range x {
			if s, ok := val.(string); ok && urlKeys[k] && s != "" {
				out[k] = evilURL
				continue
			}
			out[k] = poison(val, evil, evilURL)
		}
		return out
	case []any:
		out := make([]any, len(x))
		for i, val := range x {
			out[i] = poison(val, evil, evilURL)
		}
		return out
	case string:
		return evil
	default:
		return v
	}
}

func TestLandingARIAWiring(t *testing.T) {
	ids := regexp.MustCompile(`\sid="([^"]+)"`)
	refs := regexp.MustCompile(`aria-(?:controls|labelledby)="([^"]+)"|href="#([^"]+)"`)
	for _, name := range []string{"SectionTabs", "SectionCarousel", "SectionFAQ"} {
		out := renderSection(t, name, withSlots(t, name, landingExamples(t)[name][0]))
		seen := map[string]int{}
		for _, m := range ids.FindAllStringSubmatch(out, -1) {
			seen[m[1]]++
		}
		for id, n := range seen {
			if n > 1 {
				t.Errorf("%s: id %q is used %d times", name, id, n)
			}
		}
		for _, m := range refs.FindAllStringSubmatch(out, -1) {
			ref := m[1] + m[2]
			if seen[ref] == 0 {
				t.Errorf("%s: reference to missing id %q", name, ref)
			}
		}
	}
	tabs := renderSection(t, "SectionTabs", withSlots(t, "SectionTabs", map[string]any{}))
	if strings.Count(tabs, `aria-selected="true"`) != 1 || strings.Count(tabs, `aria-selected="false"`) != 1 {
		t.Errorf("exactly the first tab starts selected: %s", tabs)
	}
}

// TestSectionEventAttributes covers the tracking attributes of buttons and
// forms (krewire/krewire#845): rendered only when set, escaped, never script.
func TestSectionEventAttributes(t *testing.T) {
	btn := renderSection(t, "SectionButtons", map[string]any{"items": []any{
		map[string]any{"label": "Buy", "href": "/buy", "event": "begin_checkout", "pixelMeta": "123456789012345", "pixelGoogleAds": "AW-1/x\"y"},
		map[string]any{"label": "Plain", "href": "/plain"},
	}})
	for _, want := range []string{`data-kui-event="begin_checkout"`, `data-kui-px-meta="123456789012345"`, `data-kui-px-google-ads="AW-1/x&#34;y"`} {
		if !strings.Contains(btn, want) {
			t.Errorf("buttons lack %s:\n%s", want, btn)
		}
	}
	if strings.Count(btn, "data-kui-event") != 1 || strings.Contains(btn, "data-kui-px-tiktok") || strings.Contains(btn, "<script") {
		t.Errorf("unexpected tracking markup:\n%s", btn)
	}
	form := renderSection(t, "SectionOrderForm", map[string]any{"action": "/order", "event": "lead", "pixelTiktok": "C4ABCDEFGHIJ12345678"})
	if !strings.Contains(form, `action="/order" data-kui-event="lead" data-kui-px-tiktok="C4ABCDEFGHIJ12345678">`) {
		t.Errorf("form attributes:\n%s", form)
	}
}
