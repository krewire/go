package node

import (
	"bytes"
	"context"
	"fmt"
	"html/template"
	"io"
	"sync"
)

// KiwRendererFunc represents a function capable of rendering a .kiw DSL component.
type KiwRendererFunc func(ctx context.Context, props map[string]any, children []Node, w io.Writer) error

// KiwFallbackResolver resolves any unregistered component names dynamically.
type KiwFallbackResolver func(ctx context.Context, name string, props map[string]any, children []Node, w io.Writer) error

var (
	kiwRegistryMu       sync.RWMutex
	kiwRegistry         = make(map[string]KiwRendererFunc)
	kiwFallbackResolver KiwFallbackResolver
)

// RegisterKiwComponent registers a .kiw component renderer under a given component name.
func RegisterKiwComponent(name string, fn KiwRendererFunc) {
	kiwRegistryMu.Lock()
	defer kiwRegistryMu.Unlock()
	kiwRegistry[name] = fn
}

// SetKiwFallbackResolver sets a dynamic resolver for component lookups (e.g. from a shared registry).
func SetKiwFallbackResolver(resolver KiwFallbackResolver) {
	kiwRegistryMu.Lock()
	defer kiwRegistryMu.Unlock()
	kiwFallbackResolver = resolver
}

// kiwComponentNode invokes a registered .kiw component template within a Go Node tree.
type kiwComponentNode struct {
	name     string
	props    map[string]any
	children []Node
}

// Dynamic embeds a component selected at runtime by name, falling back to
// fallbackName when name is empty.
func Dynamic(name, fallbackName string, props map[string]any, children ...Node) Node {
	if name == "" {
		name = fallbackName
	}
	return Kiw(name, props, children...)
}

// Kiw embeds a .kiw DSL component into a Go Node tree by component name.
// This implements the Go ↔ .kiw interoperability contract defined in ADR-K7P9L.
func Kiw(name string, props map[string]any, children ...Node) Node {
	filtered := make([]Node, 0, len(children))
	for _, c := range children {
		if c != nil {
			filtered = append(filtered, c)
		}
	}
	return &kiwComponentNode{
		name:     name,
		props:    props,
		children: filtered,
	}
}

func (k *kiwComponentNode) Render(ctx context.Context, w io.Writer) error {
	if ctx != nil && ctx.Err() != nil {
		return ctx.Err()
	}

	kiwRegistryMu.RLock()
	fn, found := kiwRegistry[k.name]
	kiwRegistryMu.RUnlock()

	if found && fn != nil {
		return fn(ctx, k.props, k.children, w)
	}

	kiwRegistryMu.RLock()
	fallbackResolver := kiwFallbackResolver
	kiwRegistryMu.RUnlock()

	if fallbackResolver != nil {
		if err := fallbackResolver(ctx, k.name, k.props, k.children, w); err == nil {
			return nil
		}
	}

	// Graceful fallback for unresolved .kiw components during development / SSG
	fallbackAttr := Attrs{
		"data-component": k.name,
		"class":          "component-unresolved",
	}
	for pk, pv := range k.props {
		fallbackAttr["data-prop-"+pk] = fmt.Sprintf("%v", pv)
	}
	fallback := Element("div", fallbackAttr, k.children...)
	return fallback.Render(ctx, w)
}

func (k *kiwComponentNode) RenderHTML(ctx context.Context) (template.HTML, error) {
	var buf bytes.Buffer
	if err := k.Render(ctx, &buf); err != nil {
		return "", err
	}
	return template.HTML(buf.String()), nil
}
