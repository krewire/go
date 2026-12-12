package landing

import (
	"fmt"
	"regexp"
	"sort"
	"strings"

	"github.com/krewire/krewire/web/pixel"
)

var (
	idRe     = regexp.MustCompile(`^[a-z][a-z0-9-]{0,63}$`)
	targetRe = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9._-]{0,127}$`)
)

// Default maximum lengths by kind when Prop.Max is zero.
var defaultMax = map[Kind]int{KindString: 500, KindText: 5000, KindRich: 50000, KindURL: 2048, KindList: 50}

var (
	deviceValues = []string{"", "all", "desktop", "mobile"}
	loginValues  = []string{"", "any", "member", "guest"}
	widthValues  = []string{"", "narrow", "default", "wide", "full"}
	fontValues   = []string{"", "sans", "serif", "mono", "display"}
	linkKinds    = []string{LinkHome, LinkPage, LinkProduct, LinkCategory, LinkURL}
)

// Validate returns a copy of p that holds only what the registry allows,
// together with the problems it found. Props outside a type's allow-list,
// values of the wrong kind, unsafe URLs, misplaced children and sections past
// the depth limit are dropped. Unknown section types are kept without their
// props and children, so a preview can show a placeholder. Heading-order
// problems are reported but change nothing.
func (r *Registry) Validate(p Page) (Page, Errors) {
	v := &validator{reg: r, ids: map[string]bool{}}
	out := p
	if p.SchemaVersion != SchemaVersion {
		v.add("/schemaVersion", "schema_version", fmt.Sprintf("schemaVersion %d is not %d; Decode migrates older pages", p.SchemaVersion, SchemaVersion))
		out.SchemaVersion = SchemaVersion
	}
	if strings.TrimSpace(p.Title) == "" {
		v.add("/title", "required", "page title is required")
	}
	if !oneOf(p.Theme.Width, widthValues) {
		v.add("/theme/width", "enum", "width must be one of narrow, default, wide, full")
		out.Theme.Width = ""
	}
	if !oneOf(p.Theme.Font, fontValues) {
		v.add("/theme/font", "enum", "font must be one of sans, serif, mono, display")
		out.Theme.Font = ""
	}
	out.SEO = v.seo(p.SEO)
	out.Pixels = v.pixels(p.Pixels, "/pixels")
	if p.Global != "" && !targetRe.MatchString(p.Global) {
		v.add("/global", "invalid_id", "global must match "+targetRe.String()+"; removed")
		out.Global = ""
	}
	out.Sections = v.sections(p.Sections, "/sections", 1, nil)
	v.headingOrder()
	return out, v.errs
}

// Validate checks p against the default registry.
func Validate(p Page) (Page, Errors) { return DefaultRegistry().Validate(p) }

type headingRef struct {
	path  string
	level int
}

type validator struct {
	reg      *Registry
	errs     Errors
	count    int
	ids      map[string]bool
	headings []headingRef
}

func (v *validator) add(path, rule, msg string) {
	v.errs = append(v.errs, Error{Path: path, Rule: rule, Message: msg})
}

func (v *validator) sections(in []Section, path string, depth int, parent *SectionType) []Section {
	if len(in) == 0 {
		return nil
	}
	if depth > MaxDepth {
		v.add(path, "max_depth", fmt.Sprintf("sections nest deeper than %d levels; dropped", MaxDepth))
		return nil
	}
	if parent != nil && len(in) > MaxChildren {
		v.add(path, "max_children", fmt.Sprintf("a container holds at most %d sections; the rest were dropped", MaxChildren))
		in = in[:MaxChildren]
	}
	out := make([]Section, 0, len(in))
	for i, s := range in {
		sp := fmt.Sprintf("%s/%d", path, i)
		v.count++
		if v.count > MaxSections {
			v.add(sp, "max_sections", fmt.Sprintf("a page holds at most %d sections; the rest were dropped", MaxSections))
			break
		}
		if ns, ok := v.section(s, sp, depth, parent); ok {
			out = append(out, ns)
		}
	}
	return out
}

func (v *validator) section(s Section, path string, depth int, parent *SectionType) (Section, bool) {
	out := Section{Type: s.Type, Visibility: s.Visibility}
	if parent != nil && parent.ChildType != "" && s.Type != parent.ChildType {
		v.add(path+"/type", "child_type", fmt.Sprintf("%s accepts only %s sections as children; dropped", parent.Type, parent.ChildType))
		return Section{}, false
	}
	if s.ID != "" {
		switch {
		case !idRe.MatchString(s.ID):
			v.add(path+"/id", "invalid_id", "id must match ^[a-z][a-z0-9-]{0,63}$; removed")
		case v.ids[s.ID]:
			v.add(path+"/id", "duplicate_id", fmt.Sprintf("id %q is already used; removed", s.ID))
		default:
			v.ids[s.ID] = true
			out.ID = s.ID
		}
	}
	if !oneOf(s.Visibility.Device, deviceValues) {
		v.add(path+"/visibility/device", "enum", "device must be all, desktop or mobile; reset to all")
		out.Visibility.Device = ""
	}
	if !oneOf(s.Visibility.Login, loginValues) {
		v.add(path+"/visibility/login", "enum", "login must be any, member or guest; reset to any")
		out.Visibility.Login = ""
	}
	t, ok := v.reg.Lookup(s.Type)
	if !ok {
		v.add(path+"/type", "unknown_type", fmt.Sprintf("unknown section type %q; its props and children are not kept", s.Type))
		return out, true
	}
	out.Props = v.object(t.Props, s.Props, path+"/props")
	if t.Heading {
		if h, _ := out.Props["heading"].(string); strings.TrimSpace(h) != "" {
			lv := 2
			if l, ok := out.Props["level"].(string); ok {
				lv = int(l[0] - '0')
			}
			v.headings = append(v.headings, headingRef{path: path + "/props/heading", level: lv})
		}
	}
	if img, _ := out.Props["image"].(string); img != "" {
		if _, ok := out.Props["alt"]; !ok {
			v.add(path+"/props/alt", "alt_required", "an image needs alt text (an empty string marks it decorative)")
		}
	}
	if len(s.Children) > 0 && t.Children == NoChildren {
		v.add(path+"/children", "children_not_allowed", fmt.Sprintf("%s is not a container; children dropped", t.Type))
	} else {
		out.Children = v.sections(s.Children, path+"/children", depth+1, t)
	}
	return out, true
}

// object validates a props object against its allow-list.
func (v *validator) object(specs []Prop, in map[string]any, path string) map[string]any {
	out := map[string]any{}
	keys := make([]string, 0, len(in))
	for k := range in {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	for _, k := range keys {
		spec, ok := findProp(specs, k)
		if !ok {
			v.add(path+"/"+k, "unknown_prop", fmt.Sprintf("prop %q is not allowed here; dropped", k))
			continue
		}
		if val, ok := v.value(spec, in[k], path+"/"+k); ok {
			out[k] = val
		}
	}
	for _, spec := range specs {
		if _, ok := out[spec.Name]; spec.Required && !ok {
			v.add(path+"/"+spec.Name, "required", fmt.Sprintf("prop %q is required", spec.Name))
		}
	}
	return out
}

func (v *validator) value(spec Prop, val any, path string) (any, bool) {
	max := spec.Max
	if max == 0 {
		max = defaultMax[spec.Kind]
	}
	switch spec.Kind {
	case KindBool:
		b, ok := val.(bool)
		if !ok {
			v.add(path, "type", "must be a boolean")
		}
		return b, ok
	case KindLink:
		return v.link(val, path)
	case KindList:
		list, ok := val.([]any)
		if !ok {
			v.add(path, "type", "must be an array of objects")
			return nil, false
		}
		if len(list) > max {
			v.add(path, "max_items", fmt.Sprintf("at most %d items; the rest were dropped", max))
			list = list[:max]
		}
		out := make([]any, 0, len(list))
		for i, it := range list {
			ip := fmt.Sprintf("%s/%d", path, i)
			obj, ok := it.(map[string]any)
			if !ok {
				v.add(ip, "type", "item must be an object; dropped")
				continue
			}
			clean := v.object(spec.Item, obj, ip)
			if missingRequired(spec.Item, clean) {
				v.add(ip, "required", "item misses a required field; dropped")
				continue
			}
			out = append(out, clean)
		}
		return out, len(out) > 0
	}
	s, ok := val.(string)
	if !ok {
		v.add(path, "type", "must be a string")
		return nil, false
	}
	if max > 0 && len(s) > max {
		v.add(path, "max_length", fmt.Sprintf("longer than %d bytes; dropped", max))
		return nil, false
	}
	switch spec.Kind {
	case KindEnum:
		if !oneOf(s, spec.Enum) {
			v.add(path, "enum", fmt.Sprintf("must be one of %s", strings.Join(spec.Enum, ", ")))
			return nil, false
		}
	case KindURL:
		if !SafeResourceURL(s) {
			v.add(path, "unsafe_url", "only relative, http and https URLs are allowed; dropped")
			return nil, false
		}
	}
	if spec.Pixel != "" {
		if err := pixel.ValidateID(spec.Pixel, s); err != nil {
			v.add(path, "invalid_pixel_id", err.Error()+"; dropped")
			return nil, false
		}
	}
	return s, true
}

func (v *validator) link(val any, path string) (any, bool) {
	obj, ok := val.(map[string]any)
	if !ok {
		v.add(path, "type", `must be a link object {"kind": ..., "target"|"url": ...}`)
		return nil, false
	}
	out := map[string]any{}
	for k := range obj {
		if k != "kind" && k != "target" && k != "url" {
			v.add(path+"/"+k, "unknown_prop", fmt.Sprintf("link field %q is not allowed; dropped", k))
		}
	}
	kind, _ := obj["kind"].(string)
	if !oneOf(kind, linkKinds) {
		v.add(path+"/kind", "invalid_link", "kind must be home, page, product, category or url; link dropped")
		return nil, false
	}
	out["kind"] = kind
	switch kind {
	case LinkURL:
		u, _ := obj["url"].(string)
		if _, ok := SafeURL(u); !ok {
			v.add(path+"/url", "unsafe_url", "manual links allow relative, http, https, mailto and tel URLs only; link dropped")
			return nil, false
		}
		out["url"] = u
	case LinkHome:
	default:
		t, _ := obj["target"].(string)
		if !targetRe.MatchString(t) {
			v.add(path+"/target", "invalid_link", "target must be a slug or id; link dropped")
			return nil, false
		}
		out["target"] = t
	}
	return out, true
}

// headingOrder reports a second h1 and skipped heading levels, in document
// order.
func (v *validator) headingOrder() {
	prev, h1 := 1, 0
	for _, h := range v.headings {
		if h.level == 1 {
			h1++
			if h1 > 1 {
				v.add(h.path, "heading_order", "a page has at most one level 1 heading")
			}
		}
		if h.level > prev+1 {
			v.add(h.path, "heading_order", fmt.Sprintf("heading level %d skips level %d", h.level, prev+1))
		}
		prev = h.level
	}
}

func findProp(specs []Prop, name string) (Prop, bool) {
	for _, p := range specs {
		if p.Name == name {
			return p, true
		}
	}
	return Prop{}, false
}

func missingRequired(specs []Prop, obj map[string]any) bool {
	for _, p := range specs {
		if _, ok := obj[p.Name]; p.Required && !ok {
			return true
		}
	}
	return false
}

// Maximum lengths of the SEO fields.
const (
	maxSEOTitle       = 200
	maxSEODescription = 500
)

func (v *validator) seo(in SEO) SEO {
	out := in
	if len([]rune(in.Title)) > maxSEOTitle {
		v.add("/seo/title", "max_length", fmt.Sprintf("SEO title is longer than %d characters; removed", maxSEOTitle))
		out.Title = ""
	}
	if len([]rune(in.Description)) > maxSEODescription {
		v.add("/seo/description", "max_length", fmt.Sprintf("SEO description is longer than %d characters; removed", maxSEODescription))
		out.Description = ""
	}
	for _, f := range []struct {
		name string
		val  *string
	}{{"canonical", &out.Canonical}, {"ogImage", &out.OGImage}} {
		if *f.val == "" {
			continue
		}
		if len(*f.val) > defaultMax[KindURL] || !SafeResourceURL(*f.val) {
			v.add("/seo/"+f.name, "unsafe_url", "URL must be relative, http or https; removed")
			*f.val = ""
		}
	}
	return out
}

// pixels drops pixel IDs that do not match their platform's format.
func (v *validator) pixels(in pixel.Set, path string) pixel.Set {
	out := in
	for _, fe := range in.Validate() {
		v.add(path+"/"+fe.Field, "invalid_pixel_id", fe.Message+"; removed")
		switch fe.Field {
		case "meta":
			out.Meta = ""
		case "tiktok":
			out.TikTok = ""
		case "googleAds":
			out.GoogleAds = ""
		}
	}
	return out
}

func oneOf(s string, list []string) bool {
	for _, x := range list {
		if s == x {
			return true
		}
	}
	return false
}

// SafeURL reports whether raw may be used as a manual link: a relative URL,
// a fragment, or an http, https, mailto or tel URL. javascript:, data:,
// vbscript: and every other scheme are refused, including obfuscated forms
// with embedded whitespace or control characters. It returns the trimmed URL.
func SafeURL(raw string) (string, bool) {
	return checkURL(raw, map[string]bool{"http": true, "https": true, "mailto": true, "tel": true})
}

// SafeResourceURL reports whether raw may be used as an image source:
// relative, http or https.
func SafeResourceURL(raw string) bool {
	_, ok := checkURL(raw, map[string]bool{"http": true, "https": true})
	return ok
}

func checkURL(raw string, schemes map[string]bool) (string, bool) {
	s := strings.TrimSpace(raw)
	if s == "" {
		return "", false
	}
	for _, r := range s {
		if r < 0x20 || r == 0x7f || r == '\\' {
			return "", false
		}
	}
	compact := strings.Map(func(r rune) rune {
		if r == ' ' || r == ' ' {
			return -1
		}
		return r
	}, s)
	colon := strings.IndexByte(compact, ':')
	if colon < 0 || strings.ContainsAny(compact[:colon], "/?#") {
		return s, true
	}
	return s, schemes[strings.ToLower(compact[:colon])]
}
