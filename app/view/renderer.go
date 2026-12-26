package view

import (
	"context"
	"fmt"
	"strings"
	"sync"
)

// RefreshMode identifies whether a view transition triggers a full document
// render, partial fragment update, or streamed update.
type RefreshMode string

const (
	RefreshFull    RefreshMode = "full"
	RefreshPartial RefreshMode = "partial"
	RefreshStream  RefreshMode = "stream"
)

// ViewPhase identifies a stage within the frontend-agnostic view lifecycle.
type ViewPhase string

const (
	PhaseMount        ViewPhase = "mount"
	PhaseBoot         ViewPhase = "boot"
	PhaseHydrate      ViewPhase = "hydrate"
	PhaseBeforeUpdate ViewPhase = "before_update"
	PhaseOnUpdate     ViewPhase = "on_update"
	PhaseAfterUpdate  ViewPhase = "after_update"
)

// View describes a renderable presentation unit decoupled from any concrete
// template or frontend engine (.kiw, React, Vue, or headless JSON).
type View struct {
	Name     string            `json:"name"`
	Engine   string            `json:"engine,omitempty"`
	Layout   string            `json:"layout,omitempty"`
	Data     any               `json:"data,omitempty"`
	Props    map[string]any    `json:"props,omitempty"`
	Refresh  RefreshMode       `json:"refresh,omitempty"`
	Fragment string            `json:"fragment,omitempty"`
	Meta     map[string]string `json:"meta,omitempty"`
}

// NewView constructs a View defaulting to full-page refresh.
func NewView(name string, data any) View {
	return View{
		Name:    name,
		Data:    data,
		Refresh: RefreshFull,
	}
}

// RenderResult captures the output produced by a Renderer adapter.
type RenderResult struct {
	HTML        string            `json:"html,omitempty"`
	ContentType string            `json:"content_type,omitempty"`
	State       any               `json:"state,omitempty"`
	Headers     map[string]string `json:"headers,omitempty"`
	Refresh     RefreshMode       `json:"refresh,omitempty"`
	Fragment    string            `json:"fragment,omitempty"`
}

// ViewLifecycle defines server-side and client-hydration lifecycle hooks for
// interactive or stateful views.
type ViewLifecycle interface {
	Mount(ctx context.Context, view View) (View, error)
	Boot(ctx context.Context, view View) (RenderResult, error)
	Hydrate(ctx context.Context, view View) error
	BeforeUpdate(ctx context.Context, view View) (View, error)
	OnUpdate(ctx context.Context, view View) (RenderResult, error)
	AfterUpdate(ctx context.Context, view View) error
}

// BaseViewLifecycle provides default no-op implementations of ViewLifecycle.
type BaseViewLifecycle struct{}

func (BaseViewLifecycle) Mount(_ context.Context, view View) (View, error) { return view, nil }
func (BaseViewLifecycle) Boot(_ context.Context, view View) (RenderResult, error) {
	return RenderResult{Refresh: view.Refresh, Fragment: view.Fragment, State: view.Data}, nil
}
func (BaseViewLifecycle) Hydrate(context.Context, View) error                     { return nil }
func (BaseViewLifecycle) BeforeUpdate(_ context.Context, view View) (View, error) { return view, nil }
func (BaseViewLifecycle) OnUpdate(_ context.Context, view View) (RenderResult, error) {
	return RenderResult{Refresh: RefreshPartial, Fragment: view.Fragment, State: view.Data}, nil
}
func (BaseViewLifecycle) AfterUpdate(context.Context, View) error { return nil }

// Renderer defines the frontend-agnostic contract for view rendering adapters
// (.kiw, React, Vue, or headless JSON/props adapters).
type Renderer interface {
	Name() string
	Supports(engine string) bool
	Render(ctx context.Context, view View) (RenderResult, error)
}

// RendererFunc adapts a render function into a named Renderer.
type RendererFunc struct {
	EngineName string
	Fn         func(ctx context.Context, view View) (RenderResult, error)
}

func (r RendererFunc) Name() string {
	if r.EngineName != "" {
		return r.EngineName
	}
	return "custom"
}

func (r RendererFunc) Supports(engine string) bool {
	return strings.EqualFold(strings.TrimSpace(engine), r.Name())
}

func (r RendererFunc) Render(ctx context.Context, view View) (RenderResult, error) {
	if r.Fn == nil {
		return RenderResult{}, fmt.Errorf("ui: renderer %q has nil function", r.Name())
	}
	return r.Fn(ctx, view)
}

// KiwRenderer adapts *ViewEngine to the unified Renderer interface.
type KiwRenderer struct {
	Engine *ViewEngine
}

func (k KiwRenderer) Name() string { return "kiw" }

func (k KiwRenderer) Supports(engine string) bool {
	e := strings.ToLower(strings.TrimSpace(engine))
	return e == "" || e == "kiw"
}

func (k KiwRenderer) Render(_ context.Context, view View) (RenderResult, error) {
	if k.Engine == nil {
		return RenderResult{}, fmt.Errorf("ui: kiw view engine is not configured")
	}
	data := view.Data
	if data == nil && len(view.Props) > 0 {
		data = view.Props
	}
	html, err := k.Engine.Render(view.Name, data)
	if err != nil {
		return RenderResult{}, err
	}
	refresh := view.Refresh
	if refresh == "" {
		refresh = RefreshFull
	}
	return RenderResult{
		HTML:        html,
		ContentType: "text/html; charset=utf-8",
		State:       data,
		Refresh:     refresh,
		Fragment:    view.Fragment,
	}, nil
}

// RendererRegistry manages frontend-agnostic view renderers and executes
// ViewLifecycle hooks when views implement ViewLifecycle or hooks are attached.
type RendererRegistry struct {
	mu          sync.RWMutex
	defaultName string
	renderers   map[string]Renderer
}

// NewRendererRegistry constructs an empty RendererRegistry.
func NewRendererRegistry() *RendererRegistry {
	return &RendererRegistry{
		defaultName: "kiw",
		renderers:   make(map[string]Renderer),
	}
}

// Register adds a Renderer adapter under its normalized Name() and optionally
// sets it as the default when it is the first registered renderer.
func (reg *RendererRegistry) Register(r Renderer) {
	if reg == nil || r == nil {
		return
	}
	name := strings.ToLower(strings.TrimSpace(r.Name()))
	if name == "" {
		return
	}
	reg.mu.Lock()
	defer reg.mu.Unlock()
	if reg.renderers == nil {
		reg.renderers = make(map[string]Renderer)
	}
	reg.renderers[name] = r
}

// SetDefault selects the default renderer engine name (e.g. "kiw", "react", "vue").
func (reg *RendererRegistry) SetDefault(engine string) {
	if reg == nil {
		return
	}
	reg.mu.Lock()
	defer reg.mu.Unlock()
	reg.defaultName = strings.ToLower(strings.TrimSpace(engine))
}

// Resolve returns the matching Renderer for engine, falling back to the default.
func (reg *RendererRegistry) Resolve(engine string) (Renderer, bool) {
	if reg == nil {
		return nil, false
	}
	reg.mu.RLock()
	defer reg.mu.RUnlock()
	key := strings.ToLower(strings.TrimSpace(engine))
	if key == "" {
		key = reg.defaultName
	}
	if r, ok := reg.renderers[key]; ok {
		return r, true
	}
	for _, r := range reg.renderers {
		if r.Supports(key) {
			return r, true
		}
	}
	if r, ok := reg.renderers[reg.defaultName]; ok && engine == "" {
		return r, true
	}
	return nil, false
}

// Render dispatches view through the resolved Renderer adapter, inferring the
// engine from view.Name's file extension when view.Engine is omitted.
func (reg *RendererRegistry) Render(ctx context.Context, view View) (RenderResult, error) {
	engine := view.Engine
	if strings.TrimSpace(engine) == "" {
		engine = DetectEngine(view.Name)
	}
	r, ok := reg.Resolve(engine)
	if !ok {
		return RenderResult{}, fmt.Errorf("ui: no renderer registered for engine %q", engine)
	}
	return r.Render(ctx, view)
}

var (
	_ Renderer      = RendererFunc{}
	_ Renderer      = KiwRenderer{}
	_ ViewLifecycle = BaseViewLifecycle{}
)
