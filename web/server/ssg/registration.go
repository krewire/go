package ssg

import (
	"html/template"
	"sort"

	"github.com/krewire/ui/web/core"
)

// Funcs registers template functions available to components and layouts.
func (s *Site) Funcs(f template.FuncMap) *Site {
	if s.funcs == nil {
		s.funcs = template.FuncMap{}
	}
	for name, fn := range f {
		s.funcs[name] = fn
	}
	return s
}

// Func registers a single template function available to components and layouts.
func (s *Site) Func(name string, fn any) *Site {
	if s.funcs == nil {
		s.funcs = template.FuncMap{}
	}
	s.funcs[name] = fn
	return s
}

// Component registers a component by name.
func (s *Site) Component(c Component) *Site {
	s.comps[c.Name] = &c
	return s
}

// Layout registers a layout by name.
func (s *Site) Layout(l Layout) *Site {
	s.layouts[l.Name] = &l
	return s
}

// Page registers an output page and records its named route for route().
func (s *Site) Page(p Page) *Site {
	s.pages = append(s.pages, &p)
	if p.Name != "" {
		s.NamedRoute(p.Name, p.Path)
	} else if def := defaultRouteName(p.Path); def != "" {
		if s.namedRoutes == nil {
			s.namedRoutes = map[string]string{}
		}
		if _, exists := s.namedRoutes[def]; !exists {
			s.NamedRoute(def, p.Path)
		}
	}
	return s
}

// Asset registers a static file by its output path, e.g. "favicon.ico" or
// "assets/theme.css". Ordering follows the site's asset plan; use AssetWith
// to pin a specific layer.
func (s *Site) Asset(name, body string) *Site {
	s.assets[name] = body
	s.recordAsset(name, defaultMeta(name))
	return s
}

// AssetWith registers a static file and pins its load position, e.g.
// AssetWith("assets/print.css", body, WithLayer(LayerTheme)).
func (s *Site) AssetWith(name, body string, opts ...assetOption) *Site {
	s.assets[name] = body
	s.recordAsset(name, s.assetOptions(defaultMeta(name), opts))
	return s
}

// assetOptions applies registration options to base metadata.
func (s *Site) assetOptions(m assetMeta, opts []assetOption) assetMeta {
	for _, o := range opts {
		o(&m)
	}
	return m
}

// Assets returns the names of all registered assets in sorted order.
func (s *Site) Assets() []string {
	names := make([]string, 0, len(s.assets))
	for name := range s.assets {
		names = append(names, name)
	}
	sort.Strings(names)
	return names
}

// AssetBody returns the content of a registered asset.
func (s *Site) AssetBody(name string) (string, bool) {
	body, ok := s.assets[name]
	return body, ok
}

// Registry sets the component registry used to resolve component names that
// don't correspond to template bodies. Resolution order: registered Go-native
// components first, then template components defined on the site.
func (s *Site) Registry(reg *ui.Registry) *Site {
	s.reg = reg
	return s
}

// GetRegistry returns the current component registry, creating a default one if nil.
func (s *Site) GetRegistry() *ui.Registry {
	if s.reg == nil {
		s.reg = ui.Default()
	}
	return s.reg
}

// BridgeComponentsToRegistry registers all template components defined on the site into the ui.Registry.
func (s *Site) BridgeComponentsToRegistry() {
	reg := s.GetRegistry()
	for name, c := range s.comps {
		compName := name
		comp := c
		reg.RegisterWithMeta(compName, ui.ComponentFunc(func(props any) (template.HTML, error) {
			return s.renderComponent(compName, props)
		}), ui.ComponentMeta{
			Name:         compName,
			SourceOrigin: "kiw",
			SourceFile:   comp.Source,
		})
	}
}

// BridgeToNode bridges both site template components and registered Go components to pkg/ui/node.
func (s *Site) BridgeToNode() {
	s.BridgeComponentsToRegistry()
	s.GetRegistry().BridgeToNode()
}

// EmitProps enables serializing a page's Props to a data-props attribute on
// the page's root element, providing a stable mount point for client-side
// frameworks. Off by default; pages with a nil Props are left untouched.
func (s *Site) EmitProps() *Site {
	s.emitProps = true
	return s
}
