package ssg

import (
	"bytes"
	"fmt"
	"html/template"
	"sort"
	"strings"

	"pkg.krewire.com/go/core/env"
	"pkg.krewire.com/go/runtime/wasm/mount"
	kiwdsl "pkg.krewire.com/go/ui/kiw"
)

func (s *Site) resolveComponentName(name string) (string, *Component, bool) {
	target := name
	if s.aliases != nil {
		if aliased, ok := s.aliases[target]; ok {
			target = aliased
		}
	}
	if c, ok := s.comps[target]; ok {
		return target, c, true
	}

	// Try normalized alternatives: Card.Header -> Card_Header, Card/Header, Card:Header, ui:Button -> ui_Button or Button
	candidates := []string{
		strings.ReplaceAll(target, ".", "_"),
		strings.ReplaceAll(target, ".", "/"),
		strings.ReplaceAll(target, ".", ":"),
		strings.ReplaceAll(target, ".", ""),
		strings.ReplaceAll(target, ":", "_"),
		strings.ReplaceAll(target, ":", "/"),
		strings.ReplaceAll(target, ":", "."),
		strings.ReplaceAll(target, "/", "."),
		strings.ReplaceAll(target, "/", ":"),
		strings.ReplaceAll(target, "/", "_"),
	}
	if idx := strings.Index(target, ":"); idx >= 0 {
		candidates = append(candidates, target[idx+1:])
	}
	if idx := strings.Index(target, "/"); idx >= 0 {
		candidates = append(candidates, target[idx+1:])
	}
	for _, cand := range candidates {
		if s.aliases != nil {
			if aliased, ok := s.aliases[cand]; ok {
				cand = aliased
			}
		}
		if c, ok := s.comps[cand]; ok {
			return cand, c, true
		}
	}
	return name, nil, false
}

// renderComponent renders a component with data, marks it used, and injects
// its scope attribute onto the rendered root element.
func (s *Site) renderComponent(name string, data ...any) (template.HTML, error) {
	if err := s.prepare(); err != nil {
		return "", err
	}
	var d any
	if len(data) > 0 {
		d = data[0]
	}
	if resolvedName, c, ok := s.resolveComponentName(name); ok {
		s.markUsed(resolvedName)

		// Inject declared component default props if missing
		if len(c.Defaults) > 0 {
			if m, ok := d.(map[string]any); ok {
				for k, defVal := range c.Defaults {
					if _, exists := m[k]; !exists {
						setProp(m, k, defVal)
					}
				}
			} else if d == nil {
				m := make(map[string]any, len(c.Defaults))
				for k, defVal := range c.Defaults {
					setProp(m, k, defVal)
				}
				d = m
			}
		}

		var buf bytes.Buffer
		if err := s.set.ExecuteTemplate(&buf, resolvedName, d); err != nil {
			return "", explain(c.Source, resolvedName, c.Raw, s.templateFns, err)
		}
		return scopeFragment(resolvedName, buf.String(), s.prefix)
	}
	if s.reg != nil {
		if out, err := s.reg.Render(name, componentProps(d)); err == nil {
			return out, nil
		} else if !strings.HasPrefix(err.Error(), "ui: undefined component") {
			return "", err
		}
	}
	return "", fmt.Errorf("ssg: undefined component %q", name)
}

// componentProps strips framework-injected site-wide control keys from a data
// value before it reaches a typed registry component. Templates need the full
// site data (Title, Theme, Collections, …), but typed components decode props
// strictly, so framework keys must not bubble through as unknown fields.
func componentProps(data any) any {
	m, ok := data.(map[string]any)
	if !ok {
		return data
	}
	out := make(map[string]any, len(m))
	for k, v := range m {
		switch k {
		case "Title", "Description", "Theme", "IncludeDrafts", "IncludeFuture", "Collections":
			continue
		default:
			out[k] = v
		}
	}
	return out
}

// renderPage renders a page's root component inside its layout.
func (s *Site) renderPage(p *Page) (string, error) {
	root, err := s.renderComponent(p.Root, p.Data)
	if err != nil {
		return "", err
	}
	if s.emitProps && p.Props != nil {
		root, err = injectDataProps(root, p.Props)
		if err != nil {
			return "", err
		}
	}
	_, ok := s.layouts[p.Layout]
	if !ok {
		return "", fmt.Errorf("ssg: undefined layout %q", p.Layout)
	}
	s.markUsed(p.Layout)
	version := ""
	if m, ok := p.Data.(map[string]any); ok {
		if v, ok := m["Version"].(string); ok {
			version = v
		}
	}
	// Derive a clean cache-busting token: strip the leading "v" if present
	// so URLs get ?v=0.1.0 instead of ?v=v0.1.0. VersionToken owns that rule so
	// the template helper and automatic injection cannot spell it differently.
	assetVersion := VersionToken(version)
	var buf bytes.Buffer
	layout := s.layouts[p.Layout]
	if err := s.set.ExecuteTemplate(&buf, p.Layout, LayoutData{
		Title:        p.Title,
		Content:      root,
		Data:         p.Data,
		Version:      version,
		AssetVersion: assetVersion,
		BasePath:     s.templateBasePath(),
	}); err != nil {
		return "", explain(layout.Source, p.Layout, layout.Raw, s.templateFns, err)
	}
	// Inject the layout scope attribute onto the document root so layout
	// styles can be scoped under [data-layout="name"] (or [data-<prefix>layout="name"]).
	scoped, err := scopeDocument(p.Layout, buf.String(), s.prefix)
	if err != nil {
		return "", err
	}
	body := string(scoped)
	// Auto-inject CSS/JS after layout scoping and before page scripts are
	// appended, so injected tags sit inside <head>/<body> and page-scoped
	// scripts keep landing last.
	body, err = s.injectAssets(body, assetVersion)
	if err != nil {
		return "", err
	}
	var allScripts []string
	if l, ok := s.layouts[p.Layout]; ok && len(l.Scripts) > 0 {
		for _, script := range l.Scripts {
			allScripts = append(allScripts, s.prefixBaseURL(script))
		}
	}
	if len(p.Scripts) > 0 {
		for _, script := range p.Scripts {
			allScripts = append(allScripts, s.prefixBaseURL(script))
		}
	}
	if len(allScripts) > 0 {
		body = injectScripts(body, allScripts)
	}
	hasWasmMount := false
	hasFrameworkMount := false
	if strings.Contains(body, mount.AttrMount) {
		if mounts, err := mount.Scan(body); err == nil && len(mounts) > 0 {
			for _, m := range mounts {
				if m.Framework == "" || m.Framework == "wasm" || m.Framework == "go" {
					hasWasmMount = true
				} else {
					hasFrameworkMount = true
				}
			}
		} else {
			hasWasmMount = true
		}
	}

	if s.wasm.Enabled || hasWasmMount {
		body = s.injectWasmLoader(body)
	}
	if s.islands.Enabled || hasFrameworkMount {
		s.hasIslandsEmitted = true
		body = s.injectIslandsLoader(body)
	}
	return body, nil
}

// markUsed records that a component or layout was referenced.
func (s *Site) markUsed(name string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.used[name] = true
}

// collectedCSS concatenates the scoped styles of every component and layout
// referenced during the last build, in deterministic order.
func (s *Site) collectedCSS() string {
	var out strings.Builder
	names := make([]string, 0, len(s.used))
	for name := range s.used {
		names = append(names, name)
	}
	sort.Strings(names)
	for _, name := range names {
		if c, ok := s.comps[name]; ok && strings.TrimSpace(c.Style) != "" {
			out.WriteString("/* " + name + " */\n")
			out.WriteString(scopeCSS(`[data-`+s.prefix+`component="`+name+`"]`, c.Style, true))
			out.WriteString("\n")
			continue
		}
		if l, ok := s.layouts[name]; ok && strings.TrimSpace(l.Style) != "" {
			out.WriteString("/* " + name + " */\n")
			out.WriteString(scopeCSS(`[data-`+s.prefix+`layout="`+name+`"]`, l.Style, false))
			out.WriteString("\n")
		}
	}
	return out.String()
}

// asset resolves a logical asset path to its fingerprinted URL from the
// build manifest, falling back to a plain /assets/ path (KWF-DR5YU).
// Leading "/" and "assets/" prefixes are normalized before manifest lookup.
// When ASSET_URL or ASSETS_URL is set, it prefixes the asset path; otherwise
// the resolved URL is prefixed with the site's base path.
func (s *Site) asset(name string) string {
	trimmed := strings.TrimSpace(name)
	if trimmed == "" || hasUnsafeScheme(trimmed) {
		return ""
	}
	lower := strings.ToLower(trimmed)
	if strings.HasPrefix(lower, "http://") || strings.HasPrefix(lower, "https://") {
		return trimmed
	}
	norm := strings.TrimPrefix(strings.TrimPrefix(trimmed, "/"), "assets/")
	resolved := ""
	if u, ok := s.manifest[norm]; ok {
		resolved = u
	} else if u, ok := s.manifest[trimmed]; ok {
		resolved = u
	} else {
		resolved = assetURL(norm)
	}
	if base := env.AssetURL(); base != "" {
		rel := strings.TrimPrefix(strings.TrimPrefix(resolved, "/"), "assets/")
		return strings.TrimRight(base, "/") + "/" + rel
	}
	return s.prefixBaseURL(resolved)
}

// assetLinks generates <link rel="stylesheet"> and <script src> HTML tags for
// all CSS and JS assets in resolved plan order, so the helper and automatic
// injection can never disagree about cascade order.
//
// The version argument is appended as a cache-busting query string (?v=<ver>).
// Usage in a layout: {{assetLinks .AssetVersion}}
func (s *Site) assetLinks(version string) template.HTML {
	versionSuffix := VersionQuery(version)
	cssURLs, jsURLs := s.InjectedAssets()
	var sb strings.Builder
	for _, url := range cssURLs {
		sb.WriteString(`<link rel="stylesheet" href="` + url + versionSuffix + `">` + "\n  ")
	}
	for _, url := range jsURLs {
		sb.WriteString(`<script src="` + url + versionSuffix + `"></script>` + "\n  ")
	}
	return template.HTML(strings.TrimRight(sb.String(), "\n  "))
}

// templateBasePath exposes the site's URL base to templates so hand-written
// links resolve against one source of truth instead of hardcoding a
// sub-path per layout. Root sites get "/", mounted sites "/guide/".
func (s *Site) templateBasePath() string {
	if s == nil || s.BasePath == "" {
		return "/"
	}
	return s.BasePath
}

// templateBaseURL prefixes one root-absolute path with the site's base for
// use inside templates: {{baseURL "/assets/app.js"}},
// {{baseURL "/#section"}}. Anything else passes through untouched.
func (s *Site) templateBaseURL(path string) string {
	return s.prefixBaseURL(path)
}

// dict builds a map from alternating key-value pairs for template calls like
// {{component "Card" (dict "Title" "Go" "Desc" "...")}} — frontmatter-free.
func dict(values ...any) (map[string]any, error) {
	if len(values)%2 != 0 {
		return nil, fmt.Errorf("dict: odd number of arguments")
	}
	m := make(map[string]any, len(values))
	for i := 0; i < len(values); i += 2 {
		k, ok := values[i].(string)
		if !ok {
			return nil, fmt.Errorf("dict: key must be string, got %T", values[i])
		}
		var val any = values[i+1]
		if k == "Body" {
			if s, ok := values[i+1].(string); ok {
				val = template.HTML(s)
			}
		}
		setProp(m, k, val)
	}
	return m, nil
}

// setProp stores a component prop under its name and every alias of the
// lenient casing convention (kiw.PropAliases): variant/Variant,
// aria-label/ariaLabel/AriaLabel, id/ID. An alias never overwrites a prop
// that was passed explicitly.
func setProp(m map[string]any, k string, val any) {
	m[k] = val
	for _, alias := range kiwdsl.PropAliases(k)[1:] {
		if _, exists := m[alias]; !exists {
			m[alias] = val
		}
	}
}

// prepare parses component and layout templates into one template set.
func (s *Site) prepare() error {
	if s.set != nil {
		return nil
	}
	funcs := template.FuncMap{}
	for name, fn := range s.funcs {
		funcs[name] = fn
	}
	funcs["safeHTML"] = func(s any) template.HTML {
		return template.HTML(fmt.Sprint(s))
	}
	funcs["raw"] = func(s any) template.HTML {
		return template.HTML(fmt.Sprint(s))
	}
	funcs["component"] = s.renderComponent
	funcs["mount"] = s.renderMount
	funcs["mountSvelte"] = s.renderMountSvelte
	funcs["mountVue"] = s.renderMountVue
	funcs["dict"] = dict
	funcs["asset"] = s.asset
	// assetLinks emits <link> and <script> tags for every asset that matches
	// the well-known CSS/JS patterns (style.css, tailwind.css, ui.css, app.js …).
	// An optional version suffix is appended as a cache-busting query string.
	// Templates use it as: {{assetLinks .Version}} or {{assetLinks ""}}
	funcs["assetLinks"] = s.assetLinks
	// basePath returns the site's URL base ("/" for root sites, "/guide/"
	// for a site mounted under a sub-path), so hand-written template links
	// can resolve against one source of truth: {{basePath}}assets/app.js,
	// {{basePath}}#section, and so on.
	funcs["basePath"] = s.templateBasePath
	// baseURL prefixes a root-absolute path with the site's base, leaving
	// external, anchor, and relative URLs untouched.
	funcs["baseURL"] = s.templateBaseURL
	// not is a convenience boolean negation helper for template conditionals.
	funcs["not"] = func(v any) bool {
		switch x := v.(type) {
		case bool:
			return !x
		case string:
			return x == ""
		default:
			return v == nil
		}
	}
	// A component body may itself contain component calls — the DSL desugars
	// them to {{component "X" ...}}, but the body travels as a string literal
	// inside the parent's (dict ...), so html/template would emit that text
	// verbatim instead of running it. Resolve such bodies here instead.
	funcs["dict"] = s.componentDict
	// class collapses conditional class composition: base + modifiers + trailing tokens (KWL-DSL-CLASS)
	funcs["class"] = ClassHelper
	set := template.New("").Funcs(funcs)
	compNames := make([]string, 0, len(s.comps))
	for name := range s.comps {
		compNames = append(compNames, name)
	}
	sort.Strings(compNames)
	for _, name := range compNames {
		c := s.comps[name]
		if _, err := set.New(name).Parse(c.Body); err != nil {
			return fmt.Errorf("ssg: component %q: %w", name, explain(c.Source, name, c.Raw, funcs, err))
		}
	}
	layoutNames := make([]string, 0, len(s.layouts))
	for name := range s.layouts {
		layoutNames = append(layoutNames, name)
	}
	sort.Strings(layoutNames)
	for _, name := range layoutNames {
		l := s.layouts[name]
		if _, err := set.New(name).Parse(l.Body); err != nil {
			return fmt.Errorf("ssg: layout %q: %w", name, explain(l.Source, name, l.Raw, funcs, err))
		}
	}
	s.set = set
	s.templateFns = funcs
	return nil
}

// explain locates a template error in the .kiw source it was desugared from
// (kiw.Explain). Templates registered without source are returned unchanged.
func explain(file, name, raw string, funcs template.FuncMap, err error) error {
	if raw == "" {
		return err
	}
	return kiwdsl.Explain(file, name, raw, funcs, err)
}

// componentDict is the template `dict` used for component props. It behaves
// exactly like dict except for the Body key, which is resolved as a template
// fragment rather than passed through as text.
//
// The DSL desugars a nested child (<BreadcrumbItem />) inside a parent's body
// to the literal text `{{component "BreadcrumbItem" (dict ...)}}`. Because
// that text arrives as a *string argument* to (dict ...), html/template would
// print it into the page verbatim and the child would silently never render —
// exactly what a real build showed. Parsing the body and executing it here
// makes nesting work, and is a no-op for a body with no actions in it.
func (s *Site) componentDict(values ...any) (map[string]any, error) {
	m := make(map[string]any, len(values))
	for i := 0; i < len(values); i += 2 {
		k, ok := values[i].(string)
		if !ok {
			return nil, fmt.Errorf("dict: key must be string, got %T", values[i])
		}
		var val any = values[i+1]
		if src, ok := values[i+1].(string); ok {
			if k == "Body" || strings.Contains(src, "<") || strings.Contains(src, "{{") {
				rendered, err := s.renderFragment(src)
				if err != nil {
					val = template.HTML(src)
				} else {
					val = rendered
				}
			}
		}
		setProp(m, k, val)
	}
	return m, nil
}

// renderFragment executes a component body as a template fragment, so nested
// component calls inside it are resolved instead of printed.
//
// The fragment is built as its own template rather than added to the site's set:
// adding to the set would redefine the shared root template while it is being
// executed. It reuses the site's func map, so `component` and friends resolve.
func (s *Site) renderFragment(src string) (template.HTML, error) {
	if !strings.Contains(src, "{{") {
		return template.HTML(src), nil
	}
	if err := s.prepare(); err != nil {
		return "", err
	}
	frag, err := template.New("fragment").Funcs(s.templateFns).Parse(src)
	if err != nil {
		return "", fmt.Errorf("ssg: component body: %w", err)
	}
	var buf bytes.Buffer
	if err := frag.Execute(&buf, nil); err != nil {
		return "", fmt.Errorf("ssg: component body: %w", err)
	}
	return template.HTML(buf.String()), nil
}
