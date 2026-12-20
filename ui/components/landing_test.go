package components_test

// Contract tests for the landing-page section components (pack "landing",
// krewire/ui#13). Rendering tests live in the core module, which can import
// the .kiw renderer; these tests check the sources, the manifest and the
// schema with the standard library only.

import (
	"encoding/json"
	"os"
	"regexp"
	"sort"
	"strings"
	"testing"

	"pkg.krewire.com/go/ui/components"
)

// landingPack returns the components of the "landing" pack.
func landingPack(t *testing.T) []string {
	t.Helper()
	for _, p := range components.Packs() {
		if p.Name == "landing" {
			return p.Components
		}
	}
	t.Fatal(`pack "landing" is missing`)
	return nil
}

type propSchema struct {
	Type        string   `json:"type"`
	Description string   `json:"description"`
	Enum        []string `json:"enum"`
	Examples    []any    `json:"examples"`
	Items       *struct {
		Required   []string              `json:"required"`
		Properties map[string]propSchema `json:"properties"`
	} `json:"items"`
}

type sectionSchema struct {
	Description          string                `json:"description"`
	Type                 string                `json:"type"`
	AdditionalProperties *bool                 `json:"additionalProperties"`
	Required             []string              `json:"required"`
	Properties           map[string]propSchema `json:"properties"`
	Examples             []map[string]any      `json:"examples"`
}

func landingSchemas(t *testing.T) map[string]sectionSchema {
	t.Helper()
	raw, err := os.ReadFile("components.schema.json")
	if err != nil {
		t.Fatal(err)
	}
	var doc struct {
		Definitions struct {
			LandingSections struct {
				Definitions map[string]sectionSchema `json:"definitions"`
			} `json:"landingSections"`
		} `json:"definitions"`
	}
	if err := json.Unmarshal(raw, &doc); err != nil {
		t.Fatal(err)
	}
	return doc.Definitions.LandingSections.Definitions
}

var sectionScope = []string{
	// content sections
	"SectionText", "SectionButtons", "SectionQuote", "SectionOrderForm", "SectionSpacer",
	"SectionDivider", "SectionFeatureList", "SectionImageList", "SectionFAQ",
	"SectionTestimonials", "SectionTextImage", "SectionCurtain", "SectionNav",
	// containers
	"SectionFrame", "SectionGroup", "SectionColumns", "SectionTabs", "SectionCarousel", "SectionTemplate",
}

var commonSectionProps = []string{"id", "class", "spacing", "background", "width", "visibleOn"}

func TestLandingPackCoversScope(t *testing.T) {
	pack := landingPack(t)
	got := append([]string(nil), pack...)
	want := append([]string(nil), sectionScope...)
	sort.Strings(got)
	sort.Strings(want)
	if strings.Join(got, ",") != strings.Join(want, ",") {
		t.Fatalf("landing pack = %v, want %v", got, want)
	}
	for _, name := range pack {
		meta, ok := components.Registry[name]
		if !ok {
			t.Errorf("%s: not in the manifest", name)
			continue
		}
		if meta.Category != "Sections" {
			t.Errorf("%s: category %q, want Sections", name, meta.Category)
		}
		for _, p := range commonSectionProps {
			if !contains(meta.Props, p) {
				t.Errorf("%s: missing common prop %q", name, p)
			}
		}
	}
}

// TestLandingSchemaDescribesEveryProp is the AI-native contract: every prop the
// markup reads is described in components.schema.json with an example, and
// every component has an example props object that satisfies its own schema.
func TestLandingSchemaDescribesEveryProp(t *testing.T) {
	schemas := landingSchemas(t)
	for _, name := range landingPack(t) {
		sc, ok := schemas[name]
		if !ok {
			t.Errorf("%s: no definitions.landingSections entry in components.schema.json", name)
			continue
		}
		if sc.Description == "" || sc.Type != "object" || sc.AdditionalProperties == nil || *sc.AdditionalProperties {
			t.Errorf("%s: schema must be a described object with additionalProperties false", name)
		}
		meta := components.Registry[name]
		var schemaProps []string
		for p := range sc.Properties {
			schemaProps = append(schemaProps, p)
		}
		sort.Strings(schemaProps)
		if strings.Join(schemaProps, ",") != strings.Join(meta.Props, ",") {
			t.Errorf("%s: schema props %v != manifest props %v", name, schemaProps, meta.Props)
		}
		for p, ps := range sc.Properties {
			if ps.Description == "" {
				t.Errorf("%s.%s: no description", name, p)
			}
			if len(ps.Examples) == 0 {
				t.Errorf("%s.%s: no example", name, p)
			}
			if ps.Items != nil {
				for ip, ips := range ps.Items.Properties {
					if ips.Description == "" {
						t.Errorf("%s.%s[].%s: no description", name, p, ip)
					}
				}
			}
		}
		if len(sc.Examples) == 0 {
			t.Errorf("%s: no example props object", name)
		}
		for _, ex := range sc.Examples {
			validateExample(t, name, sc, ex)
		}
	}
}

func validateExample(t *testing.T, name string, sc sectionSchema, ex map[string]any) {
	t.Helper()
	for _, r := range sc.Required {
		if _, ok := ex[r]; !ok && r != "items" {
			t.Errorf("%s example: required prop %q missing", name, r)
		}
	}
	for k, v := range ex {
		ps, ok := sc.Properties[k]
		if !ok {
			t.Errorf("%s example: prop %q is not in the schema", name, k)
			continue
		}
		if len(ps.Enum) > 0 {
			s, _ := v.(string)
			if !contains(ps.Enum, s) {
				t.Errorf("%s example: %s=%v is not one of %v", name, k, v, ps.Enum)
			}
		}
		if list, ok := v.([]any); ok && ps.Items != nil {
			for _, it := range list {
				obj, _ := it.(map[string]any)
				for _, r := range ps.Items.Required {
					if _, ok := obj[r]; !ok {
						t.Errorf("%s example: %s[] item misses required %q", name, k, r)
					}
				}
				for ik := range obj {
					if _, ok := ps.Items.Properties[ik]; !ok {
						t.Errorf("%s example: %s[].%s is not in the schema", name, k, ik)
					}
				}
			}
		}
	}
}

// deviceDetection lists the runtime device checks a section script must not
// use: device visibility is CSS only, so server and client markup agree.
var deviceDetection = regexp.MustCompile(`(?i)userAgent|navigator\.platform|maxTouchPoints|ontouchstart|innerWidth|outerWidth|screen\.width|clientInformation|matchMedia\(\s*['"]\([^)]*(width|pointer|hover|orientation)`)

func TestLandingVisibilityIsPureCSS(t *testing.T) {
	css := components.LandingCSS
	for _, rule := range []string{
		"@media (max-width: 767.98px) {\n  .kiw-vis-desktop { display: none !important; }",
		"@media (min-width: 768px) {\n  .kiw-vis-mobile { display: none !important; }",
	} {
		if !strings.Contains(css, rule) {
			t.Errorf("LandingCSS lacks visibility rule %q", rule)
		}
	}
	if components.LandingBreakpoint != 768 {
		t.Errorf("LandingBreakpoint = %d, want 768 to match the media queries", components.LandingBreakpoint)
	}
	for _, name := range landingPack(t) {
		src := readComponent(t, name)
		if !strings.Contains(src, "{#if visibleOn} kiw-vis-{visibleOn}{/if}") {
			t.Errorf("%s: visibleOn is not applied as a CSS class", name)
		}
		for _, m := range scriptBlockRe.FindAllString(src, -1) {
			if loc := deviceDetection.FindString(m); loc != "" {
				t.Errorf("%s: script detects the device (%q)", name, loc)
			}
			if strings.Contains(m, "kiw-vis-") {
				t.Errorf("%s: script touches visibility classes", name)
			}
		}
	}
}

func TestLandingInteractiveSectionsKeyboardAndARIA(t *testing.T) {
	tabs := readComponent(t, "SectionTabs")
	for _, want := range []string{
		`role="tablist"`, `role="tab"`, `role="tabpanel"`, `aria-selected="{#if i == 0}true{:else}false{/if}"`,
		`aria-controls="{id}-panel-{i}"`, `aria-labelledby="{id}-tab-{i}"`, `href="#{id}-panel-{i}"`,
		`'ArrowRight'`, `'ArrowLeft'`, `'Home'`, `'End'`, `setAttribute('tabindex'`, `setAttribute('aria-selected'`,
		`.kiw-stabs > .kiw-stabs-panel:target`, `@media (scripting: none)`,
	} {
		if !strings.Contains(tabs, want) {
			t.Errorf("SectionTabs lacks %s", want)
		}
	}
	if markupHas(tabs, `tabindex="-1"`) {
		t.Error("SectionTabs must not render tabindex=-1: tabs stay reachable without JavaScript")
	}

	car := readComponent(t, "SectionCarousel")
	for _, want := range []string{
		`aria-roledescription="carousel"`, `aria-roledescription="slide"`, `role="group"`, `tabindex="0"`,
		`aria-controls="{id}-track"`, `aria-label="Previous slide"`, `aria-label="Next slide"`, `aria-current="true"`,
		`href="#{id}-slide-{i}"`, `'ArrowRight'`, `'ArrowLeft'`, `'Home'`, `'End'`,
		`prefers-reduced-motion: reduce`, `@media (prefers-reduced-motion: no-preference)`, `scroll-snap-type`,
	} {
		if !strings.Contains(car, want) {
			t.Errorf("SectionCarousel lacks %s", want)
		}
	}
	if regexp.MustCompile(`setInterval|setTimeout|autoplay\s*[:=]`).MatchString(car) {
		t.Error("SectionCarousel must not autoplay")
	}

	cur := readComponent(t, "SectionCurtain")
	for _, want := range []string{`<details class="kiw-scur"{#if open} open{/if}>`, `<summary class="kiw-scur-summary">`, `:focus-visible`} {
		if !strings.Contains(cur, want) {
			t.Errorf("SectionCurtain lacks %s", want)
		}
	}

	faq := readComponent(t, "SectionFAQ")
	for _, want := range []string{
		`<div class="kiw-sfaq-search" hidden>`, `<label class="kiw-sfaq-label" for="{id}-search">`,
		`type="search" id="{id}-search" aria-controls="{id}-list"`, `role="status" aria-live="polite"`,
		`<details class="kiw-sfaq-item"`, `<summary class="kiw-sfaq-question">`,
		`box.hidden = false`, `item.hidden = !match`, `addEventListener('input'`, `'Escape'`,
	} {
		if !strings.Contains(faq, want) {
			t.Errorf("SectionFAQ lacks %s", want)
		}
	}
}

// TestLandingNoRawHTMLSinks checks the sources: section scripts never write
// HTML, and no section ships an inline event handler. The rendering tests in
// the core module prove string props are escaped.
func TestLandingNoRawHTMLSinks(t *testing.T) {
	sinks := regexp.MustCompile(`innerHTML|outerHTML|insertAdjacentHTML|document\.write|eval\(|new Function`)
	handler := regexp.MustCompile(`(?i)\son[a-z]+\s*=`)
	for _, name := range landingPack(t) {
		src := readComponent(t, name)
		if m := sinks.FindString(src); m != "" {
			t.Errorf("%s: uses HTML sink %q", name, m)
		}
		if m := handler.FindString(markup(src)); m != "" {
			t.Errorf("%s: inline event handler %q", name, m)
		}
	}
}

func markupHas(src, s string) bool { return strings.Contains(markup(src), s) }
