package web

import (
	"fmt"
	"net/http"
	"strings"
)

// Controller is a cohesive set of routes. Implement Register and hand the
// controller to Router.Register to mount it.
type Controller interface {
	// Register mounts the controller's routes on r.
	Register(r *Router)
}

// InvokableController handles a single action route.
type InvokableController interface {
	Invoke(http.ResponseWriter, *http.Request, Params)
}

// HandleInvokable registers a single-action controller on method and pattern.
func (r *Router) HandleInvokable(method, pattern string, ctrl InvokableController) {
	if ctrl == nil {
		panic("web: HandleInvokable expects non-nil InvokableController")
	}
	r.Handle(strings.ToUpper(strings.TrimSpace(method)), pattern, ctrl.Invoke)
}

// Register mounts c's routes onto the router. It accepts Controller, Registrar,
// or InvokableController via type switch.
func (r *Router) Register(c any) {
	if reg, ok := c.(Registrar); ok {
		reg.RegisterRoutes(r)
		return
	}
	if ctrl, ok := c.(Controller); ok {
		ctrl.Register(r)
		return
	}
	panic("web: Register expects Controller or Registrar")
}

// RouteBuilder fluently configures a single route before registration.
// Obtain one with Router.Route; finish with Handle.
type RouteBuilder struct {
	router    *Router
	method    string
	pattern   string
	name      string
	domain    string
	hasDomain bool
	mws       []Middleware
	withNames []string
	without   []string
	where     map[string]string
	defaults  map[string]string
}

// Route starts a fluent route declaration:
//
//	r.Route(http.MethodGet, "/users/{id}").Name("users.show").Handle(h)
func (r *Router) Route(method, pattern string) *RouteBuilder {
	return &RouteBuilder{router: r, method: method, pattern: pattern}
}

// GET starts a fluent GET route declaration.
func (r *Router) GET(pattern string) *RouteBuilder {
	return r.Route(http.MethodGet, pattern)
}

// POST starts a fluent POST route declaration.
func (r *Router) POST(pattern string) *RouteBuilder {
	return r.Route(http.MethodPost, pattern)
}

// PUT starts a fluent PUT route declaration.
func (r *Router) PUT(pattern string) *RouteBuilder {
	return r.Route(http.MethodPut, pattern)
}

// PATCH starts a fluent PATCH route declaration.
func (r *Router) PATCH(pattern string) *RouteBuilder {
	return r.Route(http.MethodPatch, pattern)
}

// DELETE starts a fluent DELETE route declaration.
func (r *Router) DELETE(pattern string) *RouteBuilder {
	return r.Route(http.MethodDelete, pattern)
}

// Name tags the route for reverse lookup via Router.URL. Reusing a name
// overwrites the previous mapping (last wins). The router's namePrefix is prepended.
func (rb *RouteBuilder) Name(name string) *RouteBuilder {
	if rb.router.namePrefix != "" {
		name = rb.router.namePrefix + name
	}
	rb.name = name
	return rb
}

// Domain overrides the host/subdomain pattern for this route.
func (rb *RouteBuilder) Domain(domain string) *RouteBuilder {
	rb.domain = strings.TrimSpace(domain)
	rb.hasDomain = true
	return rb
}

// Where adds a regex param constraint for this route.
func (rb *RouteBuilder) Where(param, constraint string) *RouteBuilder {
	if rb.where == nil {
		rb.where = map[string]string{}
	}
	rb.where[param] = constraint
	return rb
}

// WhereNumber constrains each named parameter to digits ([0-9]+).
func (rb *RouteBuilder) WhereNumber(params ...string) *RouteBuilder {
	for _, p := range params {
		rb.Where(p, `[0-9]+`)
	}
	return rb
}

// WhereAlpha constrains each named parameter to ASCII letters ([a-zA-Z]+).
func (rb *RouteBuilder) WhereAlpha(params ...string) *RouteBuilder {
	for _, p := range params {
		rb.Where(p, `[a-zA-Z]+`)
	}
	return rb
}

// WhereAlphaNumeric constrains each named parameter to ASCII letters and digits.
func (rb *RouteBuilder) WhereAlphaNumeric(params ...string) *RouteBuilder {
	for _, p := range params {
		rb.Where(p, `[a-zA-Z0-9]+`)
	}
	return rb
}

// WhereUUID constrains each named parameter to a canonical UUID string.
func (rb *RouteBuilder) WhereUUID(params ...string) *RouteBuilder {
	for _, p := range params {
		rb.Where(p, `[0-9a-fA-F]{8}-[0-9a-fA-F]{4}-[0-9a-fA-F]{4}-[0-9a-fA-F]{4}-[0-9a-fA-F]{12}`)
	}
	return rb
}

// WhereIn constrains param to one of the supplied literal values.
func (rb *RouteBuilder) WhereIn(param string, values ...string) *RouteBuilder {
	return rb.Where(param, buildInPattern(values))
}

// Defaults sets a default value for an optional route parameter.
func (rb *RouteBuilder) Defaults(param, value string) *RouteBuilder {
	if rb.defaults == nil {
		rb.defaults = map[string]string{}
	}
	rb.defaults[param] = value
	return rb
}

// Use attaches middleware scoped to this single route, applied after any
// group middleware and before the handler.
func (rb *RouteBuilder) Use(mws ...Middleware) *RouteBuilder {
	rb.mws = append(rb.mws, mws...)
	return rb
}

// WithMiddleware attaches named middleware aliases or groups to this route.
func (rb *RouteBuilder) WithMiddleware(names ...string) *RouteBuilder {
	rb.withNames = append(rb.withNames, names...)
	return rb
}

// WithoutMiddleware skips inherited named middleware aliases or groups for this route.
func (rb *RouteBuilder) WithoutMiddleware(names ...string) *RouteBuilder {
	rb.without = append(rb.without, names...)
	return rb
}

// Handle registers the route with its final handler.
func (rb *RouteBuilder) Handle(h HandlerFunc) {
	if h == nil {
		h = func(http.ResponseWriter, *http.Request, Params) {}
	}
	baseChain := filterNamedMiddleware(append([]namedMiddleware(nil), rb.router.chain...), rb.without)
	if len(rb.withNames) > 0 {
		baseChain = append(baseChain, rb.router.resolveNamedMiddleware(rb.withNames...)...)
	}
	wrapped := applyNamedChain(baseChain, applyChain(rb.mws, h))

	where := cloneWhere(rb.router.where)
	if len(rb.where) > 0 {
		if where == nil {
			where = map[string]string{}
		}
		for k, v := range rb.where {
			where[k] = v
		}
	}
	defaults := cloneWhere(rb.router.defaults)
	if len(rb.defaults) > 0 {
		if defaults == nil {
			defaults = map[string]string{}
		}
		for k, v := range rb.defaults {
			defaults[k] = v
		}
	}
	domain := rb.router.domain
	if rb.hasDomain {
		domain = rb.domain
	}

	root := rb.router.root()
	resolved := joinPattern(rb.router.base, rb.pattern)
	route := &Route{
		method:      rb.method,
		pattern:     resolved,
		name:        rb.name,
		domain:      domain,
		domainSegs:  parseDomain(domain),
		segments:    parsePattern(resolved),
		handle:      wrapped,
		constraints: where,
		compiled:    compileConstraints(where),
		defaults:    defaults,
	}
	root.routes = append(root.routes, route)
	if rb.name != "" {
		if root.named == nil {
			root.named = map[string][]segment{}
		}
		root.named[rb.name] = route.segments
	}
	root.dirty = true
}

// PathParams supplies values for {param} segments in reverse URL generation.
type PathParams map[string]string

// URL rebuilds the path of a named route, substituting params. Unknown names
// and missing or invalid required parameter values return an error.
func (r *Router) URL(name string, params PathParams) (string, error) {
	segs, ok := r.root().named[name]
	if !ok {
		return "", fmt.Errorf("web: unknown route name %q", name)
	}
	var b strings.Builder
	for _, seg := range segs {
		if !seg.hasParam {
			b.WriteByte('/')
			b.WriteString(seg.text)
			continue
		}
		v, ok := params[seg.param]
		if !ok || v == "" {
			if seg.optional {
				continue
			}
			return "", fmt.Errorf("web: route %q missing valid value for param %q", name, seg.param)
		}
		if seg.wildcard {
			if strings.ContainsAny(v, "?#") {
				return "", fmt.Errorf("web: route %q missing valid value for param %q", name, seg.param)
			}
			b.WriteByte('/')
			b.WriteString(strings.Trim(v, "/"))
			continue
		}
		if strings.ContainsAny(v, "/?#") {
			return "", fmt.Errorf("web: route %q missing valid value for param %q", name, seg.param)
		}
		b.WriteByte('/')
		b.WriteString(v)
	}
	out := b.String()
	if out == "" {
		out = "/"
	}
	return out, nil
}

// RouteURL resolves a named route into a path string using optional params.
// Params may be passed as a single PathParams / map[string]string / map[string]any,
// or as alternating key, value arguments (for example: r.RouteURL("users.profile", "id", "42")).
// Returns "" when the route name is unknown or required parameters are missing.
func (r *Router) RouteURL(name string, params ...any) string {
	pp := make(PathParams)
	if len(params) == 1 {
		switch m := params[0].(type) {
		case PathParams:
			for k, v := range m {
				pp[k] = v
			}
		case map[string]string:
			for k, v := range m {
				pp[k] = v
			}
		case map[string]any:
			for k, v := range m {
				pp[k] = fmt.Sprint(v)
			}
		}
	} else {
		for i := 0; i+1 < len(params); i += 2 {
			k := strings.TrimSpace(fmt.Sprint(params[i]))
			if k != "" {
				pp[k] = fmt.Sprint(params[i+1])
			}
		}
	}
	u, err := r.URL(name, pp)
	if err != nil {
		return ""
	}
	return u
}
