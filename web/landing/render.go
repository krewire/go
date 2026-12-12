package landing

import (
	"bytes"
	"context"
	"fmt"
	"html/template"
	"net/url"
	"sort"
	"strconv"
	"strings"
	"unicode"

	"github.com/krewire/krewire/web/pixel"
	"github.com/krewire/ui/components"
	kiwdsl "github.com/krewire/ui/kiw"
	"github.com/krewire/ui/widget"
)

// LinkResolver turns a typed link into a URL for a tenant. It returns false
// when the target no longer exists; the renderer then falls back to the
// tenant home page ("/").
type LinkResolver interface {
	ResolveLink(ctx context.Context, tenant string, l Link) (href string, ok bool)
}

// LinkResolverFunc adapts a function to LinkResolver.
type LinkResolverFunc func(ctx context.Context, tenant string, l Link) (string, bool)

// ResolveLink calls f.
func (f LinkResolverFunc) ResolveLink(ctx context.Context, tenant string, l Link) (string, bool) {
	return f(ctx, tenant, l)
}

// PathLinks is the default LinkResolver: home is "/", a page is "/<slug>",
// a product "/products/<id>" and a category "/categories/<id>". It cannot
// tell whether a target exists; applications supply their own resolver.
type PathLinks struct{}

// ResolveLink implements LinkResolver.
func (PathLinks) ResolveLink(_ context.Context, _ string, l Link) (string, bool) {
	switch l.Kind {
	case LinkHome:
		return "/", true
	case LinkPage:
		return "/" + url.PathEscape(l.Target), true
	case LinkProduct:
		return "/products/" + url.PathEscape(l.Target), true
	case LinkCategory:
		return "/categories/" + url.PathEscape(l.Target), true
	}
	return "", false
}

// FallbackHref is where a link points when its target cannot be resolved.
const FallbackHref = "/"

// TemplateStore resolves the saved blocks used by "template" sections.
type TemplateStore interface {
	Template(ctx context.Context, tenant, id string) ([]Section, error)
}

// Options configures a Renderer.
type Options struct {
	// Registry defaults to DefaultRegistry.
	Registry *Registry
	// Links defaults to PathLinks.
	Links LinkResolver
	// Templates resolves "template" sections; without it they render
	// nothing.
	Templates TemplateStore
	// Preview renders a visible placeholder for unknown section types.
	// In production (false) they render nothing.
	Preview bool
	// OrderAction is where order forms post; it defaults to "/order".
	OrderAction string
	// Dedupe makes the success-page purchase event fire once per order
	// across reloads; without it only the browser guard dedupes.
	Dedupe pixel.Deduper
	// ConsentText is the copy of the consent banner.
	ConsentText pixel.BannerText
}

// Request is the per-render input besides the page.
type Request struct {
	Tenant string
	Viewer Viewer
	// Theme is the store default; the page's own theme overrides it.
	Theme Theme
	// Pixels are the store default pixel IDs and ConsentMode the store's
	// consent policy; Consent is the visitor's choice.
	Pixels      pixel.Set
	ConsentMode pixel.Mode
	Consent     pixel.Consent
	// Nonce is the per-response CSP nonce put on every inline script and
	// style; empty renders none (static export).
	Nonce string
	// Purchase marks the order success page.
	Purchase *pixel.Order
	// ConsentAction is where the consent banner posts (see
	// pixel.ConsentHandler); empty renders no banner. Path is the page path
	// the banner returns to.
	ConsentAction, Path string
}

// Result is a rendered page and its pixel plan. The plan marshalled to JSON
// is the page's pixel debug report.
type Result struct {
	HTML   []byte
	Pixels pixel.Plan
}

// Renderer renders pages with the krewire/ui landing components. It is safe
// for concurrent use.
type Renderer struct {
	opts    Options
	tpls    map[string]*template.Template
	styles  map[string]string
	scripts map[string]string
}

// NewRenderer parses the components of every registered section type.
func NewRenderer(o Options) (*Renderer, error) {
	if o.Registry == nil {
		o.Registry = DefaultRegistry()
	}
	if o.Links == nil {
		o.Links = PathLinks{}
	}
	if o.OrderAction == "" {
		o.OrderAction = "/order"
	}
	r := &Renderer{opts: o, tpls: map[string]*template.Template{}, styles: map[string]string{}, scripts: map[string]string{}}
	for _, typ := range o.Registry.Types() {
		t, _ := o.Registry.Lookup(typ)
		if _, done := r.tpls[t.Component]; done {
			continue
		}
		src, err := components.Get(t.Component)
		if err != nil {
			return nil, fmt.Errorf("landing: section type %q: %w", typ, err)
		}
		mod, err := kiwdsl.ParseKiw(string(src))
		if err != nil {
			return nil, fmt.Errorf("landing: %s: %w", t.Component, err)
		}
		tpl, err := template.New(t.Component).Parse(mod.Body)
		if err != nil {
			return nil, fmt.Errorf("landing: %s: %w", t.Component, err)
		}
		r.tpls[t.Component] = tpl
		r.styles[t.Component] = strings.Join(mod.Styles, "\n")
		var js []string
		for _, s := range mod.Scripts {
			if strings.TrimSpace(s) != "" {
				js = append(js, strings.TrimSpace(s))
			}
		}
		r.scripts[t.Component] = strings.Join(js, "\n")
	}
	return r, nil
}

// renderState is the state of one page render.
type renderState struct {
	ctx       context.Context
	req       Request
	used      map[string]bool
	templates map[string]bool
	page      pixel.Set
	elements  []pixel.Element
}

// Render validates p and renders it as a complete HTML document. The output
// depends only on the page, the request and the options: SSR and SSG call
// it alike, and it never looks at the user agent.
func (r *Renderer) Render(ctx context.Context, req Request, p Page) ([]byte, error) {
	res, err := r.RenderPage(ctx, req, p)
	return res.HTML, err
}

// RenderPage is Render that also returns the pixel plan, from which the SSR
// handler builds the response's Content-Security-Policy.
func (r *Renderer) RenderPage(ctx context.Context, req Request, p Page) (Result, error) {
	page, _ := r.opts.Registry.Validate(p)
	st := &renderState{ctx: ctx, req: req, used: map[string]bool{}, templates: map[string]bool{}, page: page.Pixels}
	body, err := r.list(st, page.Sections, "s")
	if err != nil {
		return Result{}, err
	}
	plan := pixel.NewPlan(pixel.Input{Mode: req.ConsentMode, Consent: req.Consent, Store: req.Pixels, Page: page.Pixels, Elements: st.elements, Purchase: req.Purchase})
	if req.Purchase != nil && plan.FiresOnLoad(pixel.Purchase) && r.opts.Dedupe != nil {
		first, err := r.opts.Dedupe.First(ctx, req.Tenant+"\x00"+req.Purchase.DedupeKey())
		if err != nil || !first {
			plan.Suppress(pixel.Purchase, "purchase already sent for this order")
		}
	}
	var banner template.HTML
	if plan.NeedsConsent && req.ConsentAction != "" {
		banner = pixel.Banner(req.ConsentAction, req.Path, r.opts.ConsentText)
	}
	names := make([]string, 0, len(st.used))
	for n := range st.used {
		names = append(names, n)
	}
	sort.Strings(names)
	css := []string{components.LandingCSS}
	if banner != "" {
		css = append(css, pixel.BannerCSS)
	}
	var scripts []template.JS
	for _, n := range names {
		if s := r.styles[n]; s != "" {
			css = append(css, s)
		}
		if s := r.scripts[n]; s != "" {
			// Trusted: compile-time component source, never author input.
			scripts = append(scripts, template.JS(s))
		}
	}
	theme := req.Theme
	if page.Theme.Width != "" {
		theme.Width = page.Theme.Width
	}
	if page.Theme.Font != "" {
		theme.Font = page.Theme.Font
	}
	main := "kiw-landing"
	if theme.Width != "" && theme.Width != "default" {
		main += " kiw-pw-" + theme.Width
	}
	if theme.Font != "" && theme.Font != "sans" {
		main += " kiw-font-" + theme.Font
	}
	lang := page.Lang
	if lang == "" {
		lang = "en"
	}
	var buf bytes.Buffer
	title, desc := page.Title, page.Description
	if page.SEO.Title != "" {
		title = page.SEO.Title
	}
	if page.SEO.Description != "" {
		desc = page.SEO.Description
	}
	err = documentTemplate.Execute(&buf, map[string]any{
		"Lang": lang, "Title": title, "Description": desc, "Slug": page.Slug, "SEO": page.SEO,
		"CSS":  template.CSS(strings.Join(css, "\n")), // trusted component styles
		"Main": main, "Body": body, "Scripts": scripts,
		"Nonce": nonceAttr(req.Nonce), "Pixels": plan.Script(req.Nonce), "Banner": banner,
	})
	if err != nil {
		return Result{}, err
	}
	return Result{HTML: buf.Bytes(), Pixels: plan}, nil
}

// nonceAttr is the nonce attribute of inline scripts and styles, or nothing.
func nonceAttr(n string) template.HTMLAttr {
	if n == "" || !pixel.ValidNonce(n) {
		return ""
	}
	return template.HTMLAttr(` nonce="` + n + `"`) // base64 alphabet only
}

var documentTemplate = template.Must(template.New("landing").Parse(`<!DOCTYPE html>
<html lang="{{.Lang}}">
<head>
<meta charset="utf-8">
<meta name="viewport" content="width=device-width, initial-scale=1">
<title>{{.Title}}</title>
{{if .Description}}<meta name="description" content="{{.Description}}">
{{end}}{{if .SEO.NoIndex}}<meta name="robots" content="noindex">
{{end}}{{with .SEO.Canonical}}<link rel="canonical" href="{{.}}">
{{end}}{{if or .SEO.Title .SEO.Description .SEO.OGImage}}<meta property="og:title" content="{{.Title}}">
{{if .Description}}<meta property="og:description" content="{{.Description}}">
{{end}}{{with .SEO.OGImage}}<meta property="og:image" content="{{.}}">
{{end}}{{end}}<style{{.Nonce}}>{{.CSS}}</style>
{{.Pixels}}</head>
<body>
<main class="{{.Main}}" data-kiw-page="{{.Slug}}">
{{.Body}}
</main>
{{with .Banner}}{{.}}
{{end}}{{range .Scripts}}<script{{$.Nonce}}>{{.}}</script>
{{end}}</body>
</html>
`))

var placeholderTemplate = template.Must(template.New("unknown").Parse(
	`<div class="kiw-sec kiw-sec-unknown" role="note" data-kiw-unknown-type="{{.}}"><div class="kiw-sec-inner"><p>Unknown section type “{{.}}” is not rendered.</p></div></div>`))

func (r *Renderer) list(st *renderState, secs []Section, prefix string) (template.HTML, error) {
	var b strings.Builder
	for i, s := range secs {
		h, err := r.section(st, s, prefix+"-"+strconv.Itoa(i))
		if err != nil {
			return "", err
		}
		if h != "" {
			b.WriteString(string(h))
			b.WriteByte('\n')
		}
	}
	return template.HTML(b.String()), nil // renderer-produced from escaped templates
}

func (r *Renderer) section(st *renderState, s Section, autoID string) (template.HTML, error) {
	if !s.Visibility.visible(st.req.Viewer) {
		return "", nil
	}
	t, ok := r.opts.Registry.Lookup(s.Type)
	if !ok {
		if !r.opts.Preview {
			return "", nil
		}
		var buf bytes.Buffer
		if err := placeholderTemplate.Execute(&buf, s.Type); err != nil {
			return "", err
		}
		return template.HTML(buf.String()), nil
	}
	id := s.ID
	if id == "" {
		id = autoID
	}
	data := map[string]any{"Id": id}
	if s.Visibility.Device == "desktop" || s.Visibility.Device == "mobile" {
		data["VisibleOn"] = s.Visibility.Device
	}
	for _, spec := range t.Props {
		if v, ok := s.Props[spec.Name]; ok {
			if cv, ok := r.convert(st, spec, v); ok {
				data[exportName(spec)] = cv
			}
		}
	}
	if t.Type == "order_form" {
		data["Action"] = r.opts.OrderAction
	}
	r.tracking(st, t, s, data, id)
	switch t.Children {
	case ChildrenBody:
		body, err := r.list(st, s.Children, id)
		if err != nil {
			return "", err
		}
		data["Body"] = body
	case ChildrenItems:
		var items []any
		visible := 0
		for _, c := range s.Children {
			if c.Visibility.visible(st.req.Viewer) {
				visible++
			}
		}
		for i, c := range s.Children {
			h, err := r.section(st, c, id+"-"+strconv.Itoa(i))
			if err != nil {
				return "", err
			}
			if h == "" {
				continue
			}
			label, _ := c.Props["label"].(string)
			if label == "" {
				label = fmt.Sprintf("%d of %d", len(items)+1, visible)
			}
			items = append(items, map[string]any{"Label": label, "Content": h})
		}
		if len(items) == 0 {
			return "", nil
		}
		data["Items"] = items
	}
	if t.Type == "template" {
		body, ok, err := r.template(st, s, id)
		if err != nil || !ok {
			return "", err
		}
		data["Body"] = body
	}
	var buf bytes.Buffer
	if err := r.tpls[t.Component].Execute(&buf, data); err != nil {
		return "", fmt.Errorf("landing: render %s: %w", t.Component, err)
	}
	st.used[t.Component] = true
	return template.HTML(buf.String()), nil
}

// template renders the saved block of a template section. A block that
// includes itself, directly or not, renders nothing the second time.
func (r *Renderer) template(st *renderState, s Section, id string) (template.HTML, bool, error) {
	tid, _ := s.Props["templateId"].(string)
	if r.opts.Templates == nil || tid == "" || st.templates[tid] {
		return "", false, nil
	}
	secs, err := r.opts.Templates.Template(st.ctx, st.req.Tenant, tid)
	if err != nil {
		return "", false, nil
	}
	clean, _ := r.opts.Registry.Validate(Page{SchemaVersion: SchemaVersion, Title: tid, Sections: secs})
	st.templates[tid] = true
	defer delete(st.templates, tid)
	body, err := r.list(st, clean.Sections, id)
	return body, err == nil && body != "", err
}

func (r *Renderer) convert(st *renderState, spec Prop, v any) (any, bool) {
	switch spec.Kind {
	case KindBool:
		b, ok := v.(bool)
		return b, ok && b
	case KindRich:
		s, _ := v.(string)
		return widget.SanitizeHTML(s), s != ""
	case KindURL:
		s, _ := v.(string)
		return s, SafeResourceURL(s)
	case KindLink:
		m, _ := v.(map[string]any)
		return r.href(st, m), m != nil
	case KindList:
		list, _ := v.([]any)
		out := make([]any, 0, len(list))
		for _, it := range list {
			obj, _ := it.(map[string]any)
			item := map[string]any{}
			for _, f := range spec.Item {
				if fv, ok := obj[f.Name]; ok {
					if cv, ok := r.convert(st, f, fv); ok {
						item[exportName(f)] = cv
					}
				}
			}
			out = append(out, item)
		}
		return out, len(out) > 0
	default:
		s, ok := v.(string)
		return s, ok && s != ""
	}
}

// href resolves a validated link object. Manual URLs are checked again and
// unresolvable targets fall back to FallbackHref.
func (r *Renderer) href(st *renderState, m map[string]any) string {
	l := Link{}
	l.Kind, _ = m["kind"].(string)
	l.Target, _ = m["target"].(string)
	l.URL, _ = m["url"].(string)
	href := ""
	if l.Kind == LinkURL {
		href = l.URL
	} else if h, ok := r.opts.Links.ResolveLink(st.ctx, st.req.Tenant, l); ok {
		href = h
	}
	if safe, ok := SafeURL(href); ok {
		return safe
	}
	return FallbackHref
}

// tracking resolves the pixel IDs of buttons and forms that fire an event
// (element, then page, then store) into their pixel props, which the ui
// components render as data-kiw-px-* attributes, and records the element
// for the pixel plan.
func (r *Renderer) tracking(st *renderState, t *SectionType, s Section, data map[string]any, id string) {
	apply := func(raw, out map[string]any, ref, trigger string) {
		ev, _ := raw["event"].(string)
		if ev == "" {
			return
		}
		str := func(k string) string { v, _ := raw[k].(string); return v }
		own := pixel.Set{Meta: str("pixelMeta"), TikTok: str("pixelTiktok"), GoogleAds: str("pixelGoogleAds")}
		delete(out, "PixelMeta")
		delete(out, "PixelTiktok")
		delete(out, "PixelGoogleAds")
		for _, c := range pixel.Resolve(st.req.Pixels, st.page, own) {
			out[map[pixel.Platform]string{pixel.Meta: "PixelMeta", pixel.TikTok: "PixelTiktok", pixel.GoogleAds: "PixelGoogleAds"}[c.Platform]] = c.ID
		}
		st.elements = append(st.elements, pixel.Element{Ref: ref, Trigger: trigger, Event: pixel.Event(ev), Pixels: own})
	}
	if _, ok := t.Prop("event"); ok {
		apply(s.Props, data, "#"+id, "submit")
	}
	for _, spec := range t.Props {
		if spec.Kind != KindList || !hasItemProp(spec, "event") {
			continue
		}
		raw, _ := s.Props[spec.Name].([]any)
		out, _ := data[exportName(spec)].([]any)
		for i := range out {
			ro, _ := raw[i].(map[string]any)
			oo, _ := out[i].(map[string]any)
			if ro != nil && oo != nil {
				apply(ro, oo, fmt.Sprintf("#%s/%s/%d", id, spec.Name, i), "click")
			}
		}
	}
}

func hasItemProp(p Prop, name string) bool {
	for _, f := range p.Item {
		if f.Name == name {
			return true
		}
	}
	return false
}

// exportName is the template field a prop renders into: As or Name, with an
// upper-case first letter (the spelling desugared .kiw templates read).
func exportName(p Prop) string {
	n := p.As
	if n == "" {
		n = p.Name
	}
	rs := []rune(n)
	rs[0] = unicode.ToUpper(rs[0])
	return string(rs)
}
