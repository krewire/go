package web

import (
	"net/http"
	"strings"
)

// Registrar is the manual-registry counterpart to Controller.
type Registrar interface {
	RegisterRoutes(r *Router)
}

type registrarFunc func(*Router)

func (fn registrarFunc) RegisterRoutes(r *Router) { fn(r) }

// AsRegistrar wraps fn as a Registrar.
func AsRegistrar(fn func(*Router)) Registrar { return registrarFunc(fn) }

func (r *Router) RegisterRegistrar(reg Registrar) { reg.RegisterRoutes(r) }

func (r *Router) MountRegistrar(reg Registrar) { reg.RegisterRoutes(r) }

// Module is a composable, prefix-scoped bundle of routes for a DDD bounded context.
type Module struct {
	Prefix     string
	Middleware []Middleware
	Register   func(*Router)
}

func (m Module) RegisterRoutes(r *Router) {
	g := r.Group(m.Prefix, m.Middleware...)
	if m.Register != nil {
		m.Register(g)
	}
}

func (r *Router) RegisterModule(m Module) { m.RegisterRoutes(r) }

// ResourceController holds REST handlers for resource and singleton routes.
type ResourceController struct {
	Index   HandlerFunc // GET /
	Create  HandlerFunc // GET /create
	Store   HandlerFunc // POST /
	Show    HandlerFunc // GET /{id}
	Edit    HandlerFunc // GET /{id}/edit
	Update  HandlerFunc // PUT/PATCH /{id}
	Destroy HandlerFunc // DELETE /{id}
	Delete  HandlerFunc // alias for Destroy (BC)
}

func (c ResourceController) storeHandler() HandlerFunc {
	if c.Store != nil {
		return c.Store
	}
	return c.Create
}

func (c ResourceController) destroyHandler() HandlerFunc {
	if c.Destroy != nil {
		return c.Destroy
	}
	return c.Delete
}

// Resource registers the 7 conventional routes with canonical names.
func (r *Router) Resource(path string, c ResourceController) *Router {
	return r.ResourceFiltered(path, c, ResourceOptions{})
}

// Resources registers multiple REST resources at once.
func (r *Router) Resources(resources map[string]ResourceController) *Router {
	for path, ctrl := range resources {
		r.Resource(path, ctrl)
	}
	return r
}

// ApiResource registers the 5 API routes (skips create/edit).
func (r *Router) ApiResource(path string, c ResourceController) *Router {
	return r.ApiResourceFiltered(path, c, ResourceOptions{})
}

// ApiResources registers multiple API resources at once.
func (r *Router) ApiResources(resources map[string]ResourceController) *Router {
	for path, ctrl := range resources {
		r.ApiResource(path, ctrl)
	}
	return r
}

// ResourceOptions configures resource and singleton route registration.
type ResourceOptions struct {
	Only       []string
	Except     []string
	Names      map[string]string
	Parameters map[string]string
	Middleware []Middleware
}

func (opts ResourceOptions) routeName(baseName, action string) string {
	if n, ok := opts.Names[action]; ok && n != "" {
		return n
	}
	return baseName + "." + action
}

func (opts ResourceOptions) paramName(resource string) string {
	if p, ok := opts.Parameters[resource]; ok && p != "" {
		return p
	}
	if p, ok := opts.Parameters["id"]; ok && p != "" {
		return p
	}
	return "id"
}

// ResourceFiltered registers Resource with Only/Except filtering, custom route
// names, parameter renaming, and resource-scoped middleware.
func (r *Router) ResourceFiltered(path string, c ResourceController, opts ResourceOptions) *Router {
	target := r
	if len(opts.Middleware) > 0 {
		target = r.Group("", opts.Middleware...)
	}
	baseName := resourceBaseName(joinPattern(r.base, path))
	param := opts.paramName(strings.Trim(path, "/"))
	itemPath := path + "/{" + param + "}"

	actions := map[string]bool{
		"index":   shouldInclude("index", opts),
		"create":  shouldInclude("create", opts),
		"store":   shouldInclude("store", opts),
		"show":    shouldInclude("show", opts),
		"edit":    shouldInclude("edit", opts),
		"update":  shouldInclude("update", opts),
		"destroy": shouldInclude("destroy", opts),
	}
	if actions["index"] && c.Index != nil {
		target.Route(http.MethodGet, path).Name(opts.routeName(baseName, "index")).Handle(c.Index)
	}
	if actions["create"] && c.Create != nil {
		target.Route(http.MethodGet, path+"/create").Name(opts.routeName(baseName, "create")).Handle(c.Create)
	}
	if actions["store"] {
		if h := c.storeHandler(); h != nil {
			target.Route(http.MethodPost, path).Name(opts.routeName(baseName, "store")).Handle(h)
		}
	}
	if actions["show"] && c.Show != nil {
		target.Route(http.MethodGet, itemPath).Name(opts.routeName(baseName, "show")).Handle(c.Show)
	}
	if actions["edit"] && c.Edit != nil {
		target.Route(http.MethodGet, itemPath+"/edit").Name(opts.routeName(baseName, "edit")).Handle(c.Edit)
	}
	if actions["update"] && c.Update != nil {
		target.Route(http.MethodPut, itemPath).Name(opts.routeName(baseName, "update")).Handle(c.Update)
		target.Route(http.MethodPatch, itemPath).Name(opts.routeName(baseName, "update")).Handle(c.Update)
	}
	if actions["destroy"] {
		if h := c.destroyHandler(); h != nil {
			target.Route(http.MethodDelete, itemPath).Name(opts.routeName(baseName, "destroy")).Handle(h)
		}
	}
	return r
}

// Singleton registers a single-instance resource without an ID parameter
// (GET /, GET /edit, PUT/PATCH /, plus optional GET /create, POST /, DELETE /).
func (r *Router) Singleton(path string, c ResourceController, opts ...ResourceOptions) *Router {
	var o ResourceOptions
	if len(opts) > 0 {
		o = opts[0]
	}
	target := r
	if len(o.Middleware) > 0 {
		target = r.Group("", o.Middleware...)
	}
	baseName := resourceBaseName(joinPattern(r.base, path))
	if shouldInclude("create", o) && c.Create != nil {
		target.Route(http.MethodGet, path+"/create").Name(o.routeName(baseName, "create")).Handle(c.Create)
	}
	if shouldInclude("store", o) && c.Store != nil {
		target.Route(http.MethodPost, path).Name(o.routeName(baseName, "store")).Handle(c.Store)
	}
	if shouldInclude("show", o) && c.Show != nil {
		target.Route(http.MethodGet, path).Name(o.routeName(baseName, "show")).Handle(c.Show)
	}
	if shouldInclude("edit", o) && c.Edit != nil {
		target.Route(http.MethodGet, path+"/edit").Name(o.routeName(baseName, "edit")).Handle(c.Edit)
	}
	if shouldInclude("update", o) && c.Update != nil {
		target.Route(http.MethodPut, path).Name(o.routeName(baseName, "update")).Handle(c.Update)
		target.Route(http.MethodPatch, path).Name(o.routeName(baseName, "update")).Handle(c.Update)
	}
	if shouldInclude("destroy", o) {
		if h := c.destroyHandler(); h != nil {
			target.Route(http.MethodDelete, path).Name(o.routeName(baseName, "destroy")).Handle(h)
		}
	}
	return r
}

// ApiResourceFiltered registers API resource with filtering (skips create/edit by default).
func (r *Router) ApiResourceFiltered(path string, c ResourceController, opts ResourceOptions) *Router {
	if len(opts.Only) == 0 {
		opts.Except = appendUnique(opts.Except, "create", "edit")
	}
	return r.ResourceFiltered(path, c, opts)
}

func appendUnique(base []string, vals ...string) []string {
	have := map[string]bool{}
	for _, v := range base {
		have[v] = true
	}
	for _, v := range vals {
		if !have[v] {
			base = append(base, v)
			have[v] = true
		}
	}
	return base
}

func shouldInclude(action string, opts ResourceOptions) bool {
	if len(opts.Only) > 0 {
		for _, o := range opts.Only {
			if o == action {
				return true
			}
		}
		return false
	}
	for _, e := range opts.Except {
		if e == action {
			return false
		}
	}
	return true
}

func resourceBaseName(path string) string {
	trimmed := strings.Trim(path, "/")
	if trimmed == "" {
		return "resource"
	}
	return strings.ReplaceAll(trimmed, "/", ".")
}
