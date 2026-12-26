package view

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"html"
	"io/fs"
	"path/filepath"
	"strings"
	"sync"

	"github.com/krewire/ui/tui"
	"github.com/krewire/ui/tui/core/prompt"
	tueterm "github.com/krewire/ui/tui/term"
	"github.com/krewire/ui/web/node"
	"pkg.krewire.com/go/web/markdown"
)

// SupportedViewEngines lists canonical view engine identifiers recognized by
// DetectEngine and RegisterDefaultEngines.
var SupportedViewEngines = []string{
	"kiw",
	"go",
	"md",
	"tui",
	"vue",
	"jsx",
	"tsx",
	"astro",
	"svelte",
	"blade",
	"livewire",
}

// DetectEngine infers a canonical view engine identifier from a template or
// component filename extension (e.g. "home.tsx" -> "tsx", "page.blade.php" -> "blade").
func DetectEngine(name string) string {
	trimmed := strings.ToLower(strings.TrimSpace(name))
	switch {
	case strings.HasSuffix(trimmed, ".livewire.blade.php"), strings.HasSuffix(trimmed, ".livewire.php"):
		return "livewire"
	case strings.HasSuffix(trimmed, ".blade.php"):
		return "blade"
	}
	ext := strings.ToLower(strings.TrimPrefix(filepath.Ext(trimmed), "."))
	switch ext {
	case "kiw":
		return "kiw"
	case "go":
		return "go"
	case "md", "markdown":
		return "md"
	case "tui", "term":
		return "tui"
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
	case "blade":
		return "blade"
	case "livewire":
		return "livewire"
	default:
		return ""
	}
}

// GoComponentBuilder constructs a declarative Flutter-style Go UI node tree
// from view data/props.
type GoComponentBuilder func(data any) node.Node

// GoUIRenderer renders declarative Flutter-style Go UI views (.go) built on
// github.com/krewire/ui/web/node.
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

// BladeRenderer renders Laravel Blade templates (.blade.php). When SSR is set
// it delegates rendering to the external PHP/SSR adapter; otherwise it emits a
// safe progressive hydration envelope.
type BladeRenderer struct {
	SSR SSRFunc
}

// NewBladeRenderer constructs a BladeRenderer with an optional SSR bridge.
func NewBladeRenderer(ssr SSRFunc) BladeRenderer {
	return BladeRenderer{SSR: ssr}
}

func (r BladeRenderer) Name() string { return "blade" }

func (r BladeRenderer) Supports(engine string) bool {
	e := strings.ToLower(strings.TrimSpace(engine))
	return e == "blade" || e == "blade.php"
}

func (r BladeRenderer) Render(ctx context.Context, view View) (RenderResult, error) {
	return IslandRenderer{EngineName: "blade", SSR: r.SSR}.Render(ctx, view)
}

// LivewireRenderer renders Laravel Livewire components (.livewire.php /
// .livewire.blade.php). When SSR is set it delegates to the external PHP/Livewire
// SSR adapter; otherwise it emits a Livewire-compatible wire:id/wire:snapshot envelope.
type LivewireRenderer struct {
	SSR SSRFunc
}

// NewLivewireRenderer constructs a LivewireRenderer with an optional SSR bridge.
func NewLivewireRenderer(ssr SSRFunc) LivewireRenderer {
	return LivewireRenderer{SSR: ssr}
}

func (r LivewireRenderer) Name() string { return "livewire" }

func (r LivewireRenderer) Supports(engine string) bool {
	e := strings.ToLower(strings.TrimSpace(engine))
	return e == "livewire" || e == "livewire.php" || e == "livewire.blade.php"
}

func (r LivewireRenderer) Render(ctx context.Context, view View) (RenderResult, error) {
	if r.SSR != nil {
		return r.SSR(ctx, view)
	}
	payload := any(view.Props)
	if len(view.Props) == 0 && view.Data != nil {
		payload = view.Data
	}
	if payload == nil {
		payload = map[string]any{}
	}
	snapshot := map[string]any{
		"data": payload,
		"memo": map[string]any{
			"name": view.Name,
			"path": view.Fragment,
		},
	}
	rawSnapshot, err := json.Marshal(snapshot)
	if err != nil {
		return RenderResult{}, fmt.Errorf("ui: marshal livewire snapshot for %q: %w", view.Name, err)
	}
	refresh := defaultRefresh(view.Refresh)
	wireID := strings.TrimSpace(view.Meta["wire_id"])
	if wireID == "" {
		wireID = strings.TrimSpace(view.Fragment)
	}
	if wireID == "" {
		wireID = normalizeLivewireID(view.Name)
	}
	markup := fmt.Sprintf(
		`<div wire:id="%s" wire:snapshot="%s" data-engine="livewire" data-component="%s" data-refresh="%s"></div>`,
		html.EscapeString(wireID),
		html.EscapeString(string(rawSnapshot)),
		html.EscapeString(view.Name),
		html.EscapeString(string(refresh)),
	)
	return RenderResult{
		HTML:        markup,
		ContentType: "text/html; charset=utf-8",
		State:       snapshot,
		Refresh:     refresh,
		Fragment:    view.Fragment,
	}, nil
}

func normalizeLivewireID(name string) string {
	s := strings.ToLower(strings.TrimSpace(name))
	s = strings.TrimSuffix(s, ".livewire.blade.php")
	s = strings.TrimSuffix(s, ".livewire.php")
	s = strings.TrimSuffix(s, ".blade.php")
	replacer := strings.NewReplacer("/", "-", ".", "-", "_", "-", " ", "-")
	return strings.Trim(replacer.Replace(s), "-")
}

// TUIRenderer renders terminal UI views (.tui / "tui" / "term") into plain or
// ANSI-formatted text via a pluggable builder or string/[]byte payload.
type TUIRenderer struct {
	mu       sync.RWMutex
	builders map[string]func(data any) (string, error)
}

// NewTUIRenderer constructs a TUIRenderer registry for terminal views.
func NewTUIRenderer() *TUIRenderer {
	return &TUIRenderer{builders: make(map[string]func(data any) (string, error))}
}

// Register binds a named TUI view builder.
func (t *TUIRenderer) Register(name string, fn func(data any) (string, error)) {
	if t == nil || fn == nil {
		return
	}
	key := normalizeTUIViewKey(name)
	if key == "" {
		return
	}
	t.mu.Lock()
	defer t.mu.Unlock()
	if t.builders == nil {
		t.builders = make(map[string]func(data any) (string, error))
	}
	t.builders[key] = fn
}

func (t *TUIRenderer) Name() string { return "tui" }

func (t *TUIRenderer) Supports(engine string) bool {
	e := strings.ToLower(strings.TrimSpace(engine))
	return e == "tui" || e == "term"
}

func (t *TUIRenderer) Render(_ context.Context, view View) (RenderResult, error) {
	data := view.Data
	if data == nil && len(view.Props) > 0 {
		data = view.Props
	}
	if t != nil {
		key := normalizeTUIViewKey(view.Name)
		t.mu.RLock()
		fn := t.builders[key]
		t.mu.RUnlock()
		if fn != nil {
			out, err := fn(data)
			if err != nil {
				return RenderResult{}, err
			}
			return RenderResult{
				HTML:        out,
				ContentType: "text/plain; charset=utf-8",
				State:       data,
				Refresh:     defaultRefresh(view.Refresh),
				Fragment:    view.Fragment,
			}, nil
		}
	}
	switch v := data.(type) {
	case string:
		return RenderResult{HTML: v, ContentType: "text/plain; charset=utf-8", State: data, Refresh: defaultRefresh(view.Refresh), Fragment: view.Fragment}, nil
	case []byte:
		return RenderResult{HTML: string(v), ContentType: "text/plain; charset=utf-8", State: data, Refresh: defaultRefresh(view.Refresh), Fragment: view.Fragment}, nil
	case tui.Result:
		out, err := tui.RenderJSON(v)
		if err != nil {
			return RenderResult{}, err
		}
		return RenderResult{HTML: string(out) + "\n", ContentType: "application/json; charset=utf-8", State: data, Refresh: defaultRefresh(view.Refresh), Fragment: view.Fragment}, nil
	case []prompt.Card:
		var buf bytes.Buffer
		p := &prompt.IO{Out: &buf, Term: tueterm.NewTerminal()}
		p.Cards(v)
		return RenderResult{HTML: buf.String(), ContentType: "text/plain; charset=utf-8", State: data, Refresh: defaultRefresh(view.Refresh), Fragment: view.Fragment}, nil
	case func(p *prompt.IO):
		var buf bytes.Buffer
		p := &prompt.IO{Out: &buf, Term: tueterm.NewTerminal()}
		v(p)
		return RenderResult{HTML: buf.String(), ContentType: "text/plain; charset=utf-8", State: data, Refresh: defaultRefresh(view.Refresh), Fragment: view.Fragment}, nil
	default:
		if data != nil {
			b, err := tui.RenderJSON(data)
			if err != nil {
				return RenderResult{}, err
			}
			return RenderResult{HTML: string(b) + "\n", ContentType: "text/plain; charset=utf-8", State: data, Refresh: defaultRefresh(view.Refresh), Fragment: view.Fragment}, nil
		}
	}
	return RenderResult{}, fmt.Errorf("ui: tui view %q has no registered builder or data payload", view.Name)
}

func normalizeTUIViewKey(name string) string {
	key := strings.TrimPrefix(strings.TrimSpace(name), "/")
	key = strings.TrimSuffix(key, ".tui")
	return strings.TrimSuffix(key, ".term")
}

// RegisterDefaultEngines registers built-in adapters for .kiw, .go, .md, .tui, .vue,
// .jsx, .tsx, .astro, .svelte, .blade.php, and Livewire onto reg.
func RegisterDefaultEngines(reg *RendererRegistry, fsys fs.FS) {
	if reg == nil {
		return
	}
	if fsys != nil {
		reg.Register(KiwRenderer{Engine: NewViewEngine(fsys)})
	}
	reg.Register(NewGoUIRenderer())
	reg.Register(MarkdownRenderer{FS: fsys})
	reg.Register(NewTUIRenderer())
	for _, eng := range []string{"vue", "jsx", "tsx", "astro", "svelte"} {
		reg.Register(IslandRenderer{EngineName: eng})
	}
	reg.Register(BladeRenderer{})
	reg.Register(LivewireRenderer{})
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
	_ Renderer = (*TUIRenderer)(nil)
	_ Renderer = IslandRenderer{}
	_ Renderer = BladeRenderer{}
	_ Renderer = LivewireRenderer{}
)
