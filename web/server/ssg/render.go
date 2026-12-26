package ssg

import (
	"bytes"
	"fmt"
	"html/template"
	"sort"
	"strings"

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
	var ctx any
	var vars map[string]any
	for i := 0; i+1 < len(values); i += 2 {
		k, ok := values[i].(string)
		if !ok {
			continue
		}
		if k == "__ctx" {
			ctx = values[i+1]
		} else if k == "__vars" {
			if vm, ok := values[i+1].(map[string]any); ok {
				vars = vm
			}
		}
	}
	m := make(map[string]any, len(values))
	for i := 0; i < len(values); i += 2 {
		k, ok := values[i].(string)
		if !ok {
			return nil, fmt.Errorf("dict: key must be string, got %T", values[i])
		}
		if k == "__ctx" || k == "__vars" {
			continue
		}
		var val any = values[i+1]
		if src, ok := values[i+1].(string); ok {
			isHTMLSlot := k == "Body" || strings.Contains(src, "<")
			if isHTMLSlot || strings.Contains(src, "{{") {
				rendered, err := s.renderFragmentCtx(src, ctx, vars)
				if err != nil {
					if isHTMLSlot {
						val = template.HTML(src)
					} else {
						val = src
					}
				} else if isHTMLSlot {
					val = rendered
				} else {
					val = string(rendered)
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
	return s.renderFragmentCtx(src, nil, nil)
}

func (s *Site) renderFragmentCtx(src string, ctx any, vars map[string]any) (template.HTML, error) {
	if !strings.Contains(src, "{{") {
		return template.HTML(src), nil
	}
	if err := s.prepare(); err != nil {
		return "", err
	}
	fragFuncs := s.templateFns
	if len(vars) > 0 {
		fragFuncs = make(template.FuncMap, len(s.templateFns)+1)
		for k, v := range s.templateFns {
			fragFuncs[k] = v
		}
		fragFuncs["__var"] = func(name string) any { return vars[name] }
		var names []string
		for k := range vars {
			names = append(names, k)
		}
		sort.Strings(names)
		var hdr strings.Builder
		for _, k := range names {
			fmt.Fprintf(&hdr, "{{$%s := __var %q}}", k, k)
		}
		src = hdr.String() + src
	}
	frag, err := template.New("fragment").Funcs(fragFuncs).Parse(src)
	if err != nil {
		return "", fmt.Errorf("ssg: component body: %w", err)
	}
	var buf bytes.Buffer
	if err := frag.Execute(&buf, ctx); err != nil {
		return "", fmt.Errorf("ssg: component body: %w", err)
	}
	return template.HTML(buf.String()), nil
}
