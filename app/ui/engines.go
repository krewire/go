package ui

import (
	"context"
	"encoding/json"
	"fmt"
	"html"
	"io/fs"
	"path/filepath"
	"strings"
	"sync"

	"pkg.krewire.com/go/ui/node"
	"pkg.krewire.com/go/web/markdown"
)

// SupportedViewEngines lists canonical view engine identifiers recognized by
// DetectEngine and RegisterDefaultEngines.
var SupportedViewEngines = []string{
	"kiw",
	"go",
	"md",
	"vue",
	"jsx",
	"tsx",
	"astro",
	"svelte",
}

// DetectEngine infers a canonical view engine identifier from a template or
// component filename extension (e.g. "home.tsx" -> "tsx", "about.markdown" -> "md").
func DetectEngine(name string) string {
	ext := strings.ToLower(strings.TrimPrefix(filepath.Ext(strings.TrimSpace(name)), "."))
	switch ext {
	case "kiw":
		return "kiw"
	case "go":
		return "go"
	case "md", "markdown":
		return "md"
	case "vue":
		return "vue"
	case "jsx":
		return "jsx"
	case "tsx":
		return "tsx"
	case "astro":
		return "astro"
	case "svelte":
		return "svelte"
	default:
		return ""
	}
}

// GoComponentBuilder constructs a declarative Flutter-style Go UI node tree
// from view data/props.
type GoComponentBuilder func(data any) node.Node

// GoUIRenderer renders declarative Flutter-style Go UI views (.go) built on
// pkg.krewire.com/go/ui/node.
type GoUIRenderer struct {
	mu       sync.RWMutex
	builders map[string]GoComponentBuilder
}

// NewGoUIRenderer constructs a GoUIRenderer registry for .go UI components.
func NewGoUIRenderer() *GoUIRenderer {
	return &GoUIRenderer{builders: make(map[string]GoComponentBuilder)}
}

// Register binds a named Flutter-style Go UI component builder.
func (g *GoUIRenderer) Register(name string, builder GoComponentBuilder) {
	if g == nil || builder == nil {
		return
	}
	key := normalizeGoViewKey(name)
	if key == "" {
		return
	}
	g.mu.Lock()
	defer g.mu.Unlock()
	if g.builders == nil {
		g.builders = make(map[string]GoComponentBuilder)
	}
	g.builders[key] = builder
}

func (g *GoUIRenderer) Name() string { return "go" }

func (g *GoUIRenderer) Supports(engine string) bool {
	e := strings.ToLower(strings.TrimSpace(engine))
	return e == "go" || e == "gonode" || e == "flutter"
}

func (g *GoUIRenderer) Render(ctx context.Context, view View) (RenderResult, error) {
	data := view.Data
	if data == nil && len(view.Props) > 0 {
		data = view.Props
	}

	var root node.Node
	switch v := data.(type) {
	case node.Node:
		root = v
	case func() node.Node:
		root = v()
	case GoComponentBuilder:
		root = v(view.Props)
	default:
		if g != nil {
			key := normalizeGoViewKey(view.Name)
			g.mu.RLock()
			builder := g.builders[key]
			g.mu.RUnlock()
			if builder != nil {
				root = builder(data)
			}
		}
	}
	if root == nil {
		return RenderResult{}, fmt.Errorf("ui: go view %q has no registered component or node.Node payload", view.Name)
	}
	markup, err := RenderNode(ctx, root)
	if err != nil {
		return RenderResult{}, err
	}
	return RenderResult{
		HTML:        markup,
		ContentType: "text/html; charset=utf-8",
		State:       view.Props,
		Refresh:     defaultRefresh(view.Refresh),
		Fragment:    view.Fragment,
	}, nil
}

func normalizeGoViewKey(name string) string {
	key := strings.TrimPrefix(strings.TrimSpace(name), "/")
	return strings.TrimSuffix(key, ".go")
}

// MarkdownRenderer renders Markdown views (.md / .markdown) safely into HTML
// via pkg.krewire.com/go/web/markdown.
type MarkdownRenderer struct {
	FS fs.FS
}

func (m MarkdownRenderer) Name() string { return "md" }

func (m MarkdownRenderer) Supports(engine string) bool {
	e := strings.ToLower(strings.TrimSpace(engine))
	return e == "md" || e == "markdown"
}

func (m MarkdownRenderer) Render(_ context.Context, view View) (RenderResult, error) {
	var src []byte
	switch d := view.Data.(type) {
	case string:
		src = []byte(d)
	case []byte:
		src = d
	default:
		if m.FS == nil {
			return RenderResult{}, fmt.Errorf("ui: markdown view %q requires filesystem or inline string/[]byte data", view.Name)
		}
		path := strings.TrimPrefix(strings.TrimSpace(view.Name), "/")
		raw, err := fs.ReadFile(m.FS, path)
		if err != nil && filepath.Ext(path) == "" {
			raw, err = fs.ReadFile(m.FS, path+".md")
		}
		if err != nil {
			return RenderResult{}, fmt.Errorf("ui: read markdown view %q: %w", view.Name, err)
		}
		src = raw
	}

	rendered, err := markdown.RenderSafe(src)
	if err != nil {
		return RenderResult{}, fmt.Errorf("ui: render markdown view %q: %w", view.Name, err)
	}
	return RenderResult{
		HTML:        rendered,
		ContentType: "text/html; charset=utf-8",
		State:       view.Props,
		Refresh:     defaultRefresh(view.Refresh),
		Fragment:    view.Fragment,
	}, nil
}

// IslandRenderer provides a pluggable adapter for frontend component engines
// (.vue, .jsx, .tsx, .astro, .svelte). When SSR is supplied it invokes the
// external server-side renderer; otherwise it emits a safe progressive island
// hydration envelope with JSON-serialized props.
type IslandRenderer struct {
	EngineName string
	SSR        func(ctx context.Context, view View) (RenderResult, error)
}

func (r IslandRenderer) Name() string {
	return strings.ToLower(strings.TrimSpace(r.EngineName))
}

func (r IslandRenderer) Supports(engine string) bool {
	return strings.EqualFold(strings.TrimSpace(engine), r.Name())
}

func (r IslandRenderer) Render(ctx context.Context, view View) (RenderResult, error) {
	if r.SSR != nil {
		return r.SSR(ctx, view)
	}
	payload := any(view.Props)
	if len(view.Props) == 0 && view.Data != nil {
		payload = view.Data
	}
	rawJSON := "{}"
	if payload != nil {
		b, err := json.Marshal(payload)
		if err != nil {
			return RenderResult{}, fmt.Errorf("ui: marshal %s props for %q: %w", r.Name(), view.Name, err)
		}
		rawJSON = string(b)
	}
	refresh := defaultRefresh(view.Refresh)
	fragAttr := ""
	if view.Fragment != "" {
		fragAttr = ` data-fragment="` + html.EscapeString(view.Fragment) + `"`
	}
	markup := fmt.Sprintf(
		`<krewire-island data-engine="%s" data-component="%s" data-refresh="%s"%s data-props="%s"></krewire-island>`,
		html.EscapeString(r.Name()),
		html.EscapeString(view.Name),
		html.EscapeString(string(refresh)),
		fragAttr,
		html.EscapeString(rawJSON),
	)
	return RenderResult{
		HTML:        markup,
		ContentType: "text/html; charset=utf-8",
		State:       payload,
		Refresh:     refresh,
		Fragment:    view.Fragment,
	}, nil
}

// RegisterDefaultEngines registers built-in adapters for .kiw, .go, .md, .vue,
// .jsx, .tsx, .astro, and .svelte onto reg.
func RegisterDefaultEngines(reg *RendererRegistry, fsys fs.FS) {
	if reg == nil {
		return
	}
	if fsys != nil {
		reg.Register(KiwRenderer{Engine: NewViewEngine(fsys)})
	}
	reg.Register(NewGoUIRenderer())
	reg.Register(MarkdownRenderer{FS: fsys})
	for _, eng := range []string{"vue", "jsx", "tsx", "astro", "svelte"} {
		reg.Register(IslandRenderer{EngineName: eng})
	}
}

func defaultRefresh(mode RefreshMode) RefreshMode {
	if mode == "" {
		return RefreshFull
	}
	return mode
}

var (
	_ Renderer = (*GoUIRenderer)(nil)
	_ Renderer = MarkdownRenderer{}
	_ Renderer = IslandRenderer{}
)
