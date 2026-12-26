package components

import (
	"bytes"
	"fmt"
	"html/template"
	"io/fs"
	"sort"
	"strings"

	"pkg.krewire.com/go/ui/kiw"
)

// Renderer compiles and renders the embedded Krewire UI .kiw component catalog
// inside standard html/template pages without requiring a full static-site engine.
type Renderer struct {
	set    *template.Template
	funcs  template.FuncMap
	styles map[string]string
}

// NewRenderer compiles all built-in .kiw components from FS and merges any
// caller-provided template functions into the resulting FuncMap.
func NewRenderer(extra template.FuncMap) (*Renderer, error) {
	r := &Renderer{
		styles: make(map[string]string, len(Registry)),
	}
	funcs := template.FuncMap{
		"safeHTML": func(v any) template.HTML { return template.HTML(fmt.Sprint(v)) },
		"raw":      func(v any) template.HTML { return template.HTML(fmt.Sprint(v)) },
		"not": func(v any) bool {
			switch x := v.(type) {
			case bool:
				return !x
			case string:
				return x == ""
			default:
				return v == nil
			}
		},
		"class":      ClassHelper,
		"dict":       r.componentDict,
		"component":  r.renderComponent,
		"asset":      func(p string) string { return p },
		"assetLinks": func(v string) template.HTML { return "" },
		"basePath":   func() string { return "/" },
		"baseURL":    func(p string) string { return p },
	}
	for k, fn := range extra {
		funcs[k] = fn
	}
	r.funcs = funcs
	r.set = template.New("").Funcs(funcs)

	names, err := fs.Glob(FS, "*.kiw")
	if err != nil {
		return nil, fmt.Errorf("components: glob catalog: %w", err)
	}
	sort.Strings(names)
	for _, filename := range names {
		raw, err := fs.ReadFile(FS, filename)
		if err != nil {
			return nil, fmt.Errorf("components: read %s: %w", filename, err)
		}
		mod, err := kiw.ParseKiw(string(raw))
		if err != nil {
			return nil, fmt.Errorf("components: parse %s: %w", filename, err)
		}
		name := strings.TrimSuffix(filename, ".kiw")
		if _, err := r.set.New(name).Parse(mod.Body); err != nil {
			return nil, fmt.Errorf("components: compile %s: %w", name, err)
		}
		if len(mod.Styles) > 0 {
			r.styles[name] = strings.Join(mod.Styles, "\n")
		}
	}
	return r, nil
}

// Funcs returns the template.FuncMap needed to render Krewire UI components
// from any html/template.Template.
func (r *Renderer) Funcs() template.FuncMap {
	out := make(template.FuncMap, len(r.funcs))
	for k, v := range r.funcs {
		out[k] = v
	}
	return out
}

// Parse parses a standalone .kiw template body with Krewire UI component support.
func (r *Renderer) Parse(name, body string) (*template.Template, error) {
	return template.New(name).Funcs(r.funcs).Parse(body)
}

// ParseLayoutPage parses a layout and page template pair with Krewire UI component support.
func (r *Renderer) ParseLayoutPage(name, layoutBody, pageBody string) (*template.Template, error) {
	t, err := template.New(name).Funcs(r.funcs).Parse(layoutBody)
	if err != nil {
		return nil, err
	}
	if _, err := t.New("content").Parse(pageBody); err != nil {
		return nil, err
	}
	return t, nil
}

// Style returns the embedded CSS for the named component, if any.
func (r *Renderer) Style(name string) string {
	return r.styles[strings.TrimSuffix(name, ".kiw")]
}

func (r *Renderer) renderComponent(name string, data ...any) (template.HTML, error) {
	name = strings.TrimSuffix(name, ".kiw")
	meta, ok := Registry[name]
	if !ok {
		return "", fmt.Errorf("components: undefined component %q", name)
	}
	var d any
	if len(data) > 0 {
		d = data[0]
	}
	if len(meta.Defaults) > 0 {
		if m, ok := d.(map[string]any); ok {
			for k, defVal := range meta.Defaults {
				if _, exists := m[k]; !exists {
					setPropAlias(m, k, defVal)
				}
			}
		} else if d == nil {
			m := make(map[string]any, len(meta.Defaults))
			for k, defVal := range meta.Defaults {
				setPropAlias(m, k, defVal)
			}
			d = m
		}
	}
	var buf bytes.Buffer
	if err := r.set.ExecuteTemplate(&buf, name, d); err != nil {
		return "", fmt.Errorf("components: render %q: %w", name, err)
	}
	return template.HTML(buf.String()), nil
}

func (r *Renderer) componentDict(values ...any) (map[string]any, error) {
	if len(values)%2 != 0 {
		return nil, fmt.Errorf("dict: expected even number of arguments, got %d", len(values))
	}
	var ctx any
	var vars map[string]any
	for i := 0; i < len(values); i += 2 {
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
		val := values[i+1]
		if src, ok := values[i+1].(string); ok {
			isHTMLSlot := k == "Body" || strings.Contains(src, "<")
			if isHTMLSlot || strings.Contains(src, "{{") {
				rendered, err := r.renderFragment(src, ctx, vars)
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
		setPropAlias(m, k, val)
	}
	return m, nil
}

func (r *Renderer) renderFragment(src string, ctx any, vars map[string]any) (template.HTML, error) {
	if !strings.Contains(src, "{{") {
		return template.HTML(src), nil
	}
	fragFuncs := r.funcs
	if len(vars) > 0 {
		fragFuncs = make(template.FuncMap, len(r.funcs)+1)
		for k, v := range r.funcs {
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
		return "", fmt.Errorf("components: fragment parse: %w", err)
	}
	var buf bytes.Buffer
	if err := frag.Execute(&buf, ctx); err != nil {
		return "", fmt.Errorf("components: fragment exec: %w", err)
	}
	return template.HTML(buf.String()), nil
}

func setPropAlias(m map[string]any, k string, val any) {
	for _, alias := range kiw.PropAliases(k) {
		m[alias] = val
	}
}

// ClassHelper composes HTML class strings from a base class, conditional modifiers,
// and optional trailing raw tokens into one space-joined string.
func ClassHelper(args ...any) string {
	if len(args) == 0 {
		return ""
	}
	var tokens []string
	addToken := func(s string) {
		if s = strings.TrimSpace(s); s != "" {
			tokens = append(tokens, s)
		}
	}
	baseStr := ""
	if args[0] != nil && args[0] != false {
		baseStr = strings.TrimSpace(fmt.Sprint(args[0]))
	}
	addToken(baseStr)
	defPrefix := ""
	if baseStr != "" {
		if strings.HasSuffix(baseStr, "-") {
			defPrefix = baseStr
		} else {
			defPrefix = baseStr + "-"
		}
	}
	rem := args[1:]
	i := 0
	usedExplicit := false
	for i < len(rem) {
		if i+2 < len(rem) {
			pfx, isStr := rem[i].(string)
			if (isStr && (strings.HasSuffix(pfx, "-") || strings.HasSuffix(pfx, "_") || strings.HasSuffix(pfx, ":"))) || (baseStr == "" && isStr) {
				usedExplicit = true
				valStr := sprintNonBool(rem[i+1])
				defStr := sprintNonBool(rem[i+2])
				if valStr != "" {
					addToken(pfx + valStr)
				} else if defStr != "" {
					addToken(pfx + defStr)
				}
				i += 3
				continue
			}
		}
		if usedExplicit {
			for _, part := range strings.Fields(sprintNonBool(rem[i])) {
				addToken(part)
			}
			i++
			continue
		}
		if i+1 < len(rem) && defPrefix != "" {
			valStr := sprintNonBool(rem[i])
			defStr := sprintNonBool(rem[i+1])
			if valStr != "" {
				addToken(defPrefix + valStr)
			} else if defStr != "" {
				addToken(defPrefix + defStr)
			}
			i += 2
			continue
		}
		for _, part := range strings.Fields(sprintNonBool(rem[i])) {
			addToken(part)
		}
		i++
	}
	return strings.Join(tokens, " ")
}

func sprintNonBool(v any) string {
	if v == nil || v == false {
		return ""
	}
	return strings.TrimSpace(fmt.Sprint(v))
}
