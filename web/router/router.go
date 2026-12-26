package router

import (
	"io/fs"
	"net/http"
	"os"
	"path/filepath"
	"sort"
	"strings"
)

type namedMiddleware struct {
	name string
	mw   Middleware
}

// Router registers routes and dispatches requests.
type Router struct {
	routes  []*Route
	statics []staticRoute
	// NotFound, when set, handles unmatched routes.
	NotFound HandlerFunc
	// MethodNotAllowed, when set, handles requests whose path matches another HTTP method.
	// The Allow header is populated before calling this handler.
	MethodNotAllowed HandlerFunc
	mws              []Middleware

	base      string
	parent    *Router
	chain     []namedMiddleware
	named     map[string][]segment
	mwAliases map[string]Middleware
	mwGroups  map[string][]Middleware

	namePrefix string
	domain     string
	where      map[string]string
	defaults   map[string]string

	built http.Handler
	dirty bool
}

type staticRoute struct {
	prefix string
	dir    string
	fsys   fs.FS
}

// New returns an empty Router.
func New() *Router {
	return &Router{}
}

// NewRouter returns an empty Router.
func NewRouter() *Router {
	return New()
}

// Routes returns all registered routes on the root router.
func (r *Router) Routes() []*Route {
	return r.root().routes
}

// HasRoute reports whether a route with method and pattern is registered.
func (r *Router) HasRoute(method, pattern string) bool {
	resolved := joinPattern(r.base, pattern)
	for _, rt := range r.root().routes {
		if rt.method == method && rt.pattern == resolved && rt.domain == r.domain {
			return true
		}
	}
	return false
}

// Get registers a handler for GET requests on a path pattern.
func (r *Router) Get(pattern string, h HandlerFunc) {
	r.Handle(http.MethodGet, pattern, h)
}

// Post registers a handler for POST requests on a path pattern.
func (r *Router) Post(pattern string, h HandlerFunc) {
	r.Handle(http.MethodPost, pattern, h)
}

// Put registers a handler for PUT requests on a path pattern.
func (r *Router) Put(pattern string, h HandlerFunc) {
	r.Handle(http.MethodPut, pattern, h)
}

// Delete registers a handler for DELETE requests on a path pattern.
func (r *Router) Delete(pattern string, h HandlerFunc) {
	r.Handle(http.MethodDelete, pattern, h)
}

// Patch registers a handler for PATCH requests on a path pattern.
func (r *Router) Patch(pattern string, h HandlerFunc) {
	r.Handle(http.MethodPatch, pattern, h)
}

// Options registers a handler for OPTIONS requests on a path pattern.
func (r *Router) Options(pattern string, h HandlerFunc) {
	r.Handle(http.MethodOptions, pattern, h)
}

// Head registers a handler for HEAD requests on a path pattern.
func (r *Router) Head(pattern string, h HandlerFunc) {
	r.Handle(http.MethodHead, pattern, h)
}

// Any registers a handler for all common HTTP methods on a path pattern.
func (r *Router) Any(pattern string, h HandlerFunc) {
	for _, m := range []string{http.MethodGet, http.MethodPost, http.MethodPut, http.MethodPatch, http.MethodDelete, http.MethodOptions, http.MethodHead} {
		r.Handle(m, pattern, h)
	}
}

// Match registers a handler for the given HTTP methods on a path pattern.
func (r *Router) Match(methods []string, pattern string, h HandlerFunc) {
	for _, m := range methods {
		if m == "" {
			continue
		}
		r.Handle(strings.ToUpper(strings.TrimSpace(m)), pattern, h)
	}
}

// HandleFunc registers a standard http.HandlerFunc on pattern.
func (r *Router) HandleFunc(pattern string, h func(http.ResponseWriter, *http.Request)) {
	if h == nil {
		return
	}
	pattern = strings.TrimSpace(pattern)
	method := ""
	path := pattern
	if idx := strings.IndexByte(pattern, ' '); idx > 0 {
		method = strings.ToUpper(strings.TrimSpace(pattern[:idx]))
		path = strings.TrimSpace(pattern[idx+1:])
	}
	adapter := func(w http.ResponseWriter, req *http.Request, _ Params) {
		h(w, req)
	}
	if method == http.MethodGet {
		r.Handle(http.MethodGet, path, adapter)
		r.Handle(http.MethodHead, path, adapter)
	} else if method != "" {
		r.Handle(method, path, adapter)
	} else {
		r.Any(path, adapter)
	}
}

// Fallback registers a catch-all handler for unmatched routes.
func (r *Router) Fallback(h HandlerFunc) {
	r.root().NotFound = h
	r.root().dirty = true
}

// Redirect registers a GET route that redirects to `to`.
func (r *Router) Redirect(from, to string, code ...int) {
	c := http.StatusFound
	if len(code) > 0 {
		c = code[0]
	}
	r.Get(from, func(w http.ResponseWriter, req *http.Request, _ Params) {
		http.Redirect(w, req, to, c)
	})
}

// PermanentRedirect registers a GET route that permanently redirects (301) to `to`.
func (r *Router) PermanentRedirect(from, to string) {
	r.Redirect(from, to, http.StatusMovedPermanently)
}

// Handle registers a handler for the given HTTP method and path pattern.
func (r *Router) Handle(method, pattern string, h HandlerFunc) {
	if h == nil {
		h = func(http.ResponseWriter, *http.Request, Params) {}
	}
	h = applyNamedChain(r.chain, h)
	root := r.root()
	resolved := joinPattern(r.base, pattern)
	route := &Route{
		method:      method,
		pattern:     resolved,
		domain:      r.domain,
		domainSegs:  parseDomain(r.domain),
		segments:    parsePattern(resolved),
		handle:      h,
		constraints: cloneMap(r.where),
		compiled:    compileConstraints(r.where),
		defaults:    cloneMap(r.defaults),
	}
	root.routes = append(root.routes, route)
	root.dirty = true
}

// MustHandle is Handle that panics on duplicate method+pattern.
func (r *Router) MustHandle(method, pattern string, h HandlerFunc) {
	if r.HasRoute(method, pattern) {
		panic("router: duplicate route " + method + " " + joinPattern(r.base, pattern))
	}
	r.Handle(method, pattern, h)
}

// Mount mounts a sub-router or callback under prefix.
func (r *Router) Mount(prefix string, fn func(*Router), mws ...Middleware) *Router {
	g := r.Group(prefix, mws...)
	if fn != nil {
		fn(g)
	}
	return g
}

func applyChain(chain []Middleware, h HandlerFunc) HandlerFunc {
	for i := len(chain) - 1; i >= 0; i-- {
		mw := chain[i]
		next := h
		h = func(w http.ResponseWriter, req *http.Request, p Params) {
			for k, v := range p {
				req.SetPathValue(k, v)
			}
			var inner HandlerFunc = next
			stub := http.HandlerFunc(func(rw http.ResponseWriter, rr *http.Request) {
				inner(rw, rr, p)
			})
			mw(stub).ServeHTTP(w, req)
		}
	}
	return h
}

func applyNamedChain(chain []namedMiddleware, h HandlerFunc) HandlerFunc {
	if len(chain) == 0 {
		return h
	}
	mws := make([]Middleware, len(chain))
	for i, entry := range chain {
		mws[i] = entry.mw
	}
	return applyChain(mws, h)
}

// Use registers middleware applied to every route in registration order.
func (r *Router) Use(mw ...Middleware) {
	root := r.root()
	root.mws = append(root.mws, mw...)
	root.dirty = true
}

// Group returns a scoped router sharing the parent's middleware.
func (r *Router) Group(prefix string, mws ...Middleware) *Router {
	base := strings.Trim(r.base, "/")
	if p := strings.Trim(prefix, "/"); p != "" {
		base += "/" + p
	}
	chain := make([]namedMiddleware, 0, len(r.chain)+len(mws))
	chain = append(chain, r.chain...)
	for _, mw := range mws {
		chain = append(chain, namedMiddleware{mw: mw})
	}
	return &Router{
		base:       "/" + strings.Trim(base, "/"),
		parent:     r.root(),
		chain:      chain,
		namePrefix: r.namePrefix,
		domain:     r.domain,
		where:      cloneMap(r.where),
		defaults:   cloneMap(r.defaults),
	}
}

// Static serves files from dir under the URL prefix.
func (r *Router) Static(prefix, dir string) {
	root := r.root()
	root.statics = append(root.statics, staticRoute{prefix: joinPattern(r.base, prefix), dir: dir})
	root.dirty = true
}

// StaticFS serves files from fsys under the URL prefix.
func (r *Router) StaticFS(prefix string, fsys fs.FS) {
	root := r.root()
	root.statics = append(root.statics, staticRoute{prefix: joinPattern(r.base, prefix), fsys: fsys})
	root.dirty = true
}

// ServeHTTP implements http.Handler.
func (r *Router) ServeHTTP(w http.ResponseWriter, req *http.Request) {
	r.handler().ServeHTTP(w, req)
}

func (r *Router) root() *Router {
	if r.parent != nil {
		return r.parent
	}
	return r
}

func (r *Router) handler() http.Handler {
	if r.built != nil && !r.dirty {
		return r.built
	}
	var h http.Handler = http.HandlerFunc(r.serve)
	for i := len(r.mws) - 1; i >= 0; i-- {
		h = r.mws[i](h)
	}
	r.built = h
	r.dirty = false
	return h
}

func (r *Router) serve(w http.ResponseWriter, req *http.Request) {
	var (
		headFallback *Route
		headParams   Params
		allowed      []string
		allowedSeen  map[string]bool
	)
	for _, rt := range r.routes {
		params, ok := rt.matchRequest(req.Host, req.URL.Path)
		if !ok {
			continue
		}
		if rt.method == req.Method {
			rt.handle(w, req, params)
			return
		}
		if req.Method == http.MethodHead && rt.method == http.MethodGet && headFallback == nil {
			headFallback = rt
			headParams = params
		}
		if allowedSeen == nil {
			allowedSeen = make(map[string]bool)
		}
		if !allowedSeen[rt.method] {
			allowedSeen[rt.method] = true
			allowed = append(allowed, rt.method)
		}
		if rt.method == http.MethodGet && !allowedSeen[http.MethodHead] {
			allowedSeen[http.MethodHead] = true
			allowed = append(allowed, http.MethodHead)
		}
	}
	if headFallback != nil {
		headFallback.handle(&headResponseWriter{ResponseWriter: w}, req, headParams)
		return
	}
	if len(allowed) > 0 {
		sort.Strings(allowed)
		w.Header().Set("Allow", strings.Join(allowed, ", "))
		if r.MethodNotAllowed != nil {
			r.MethodNotAllowed(w, req, nil)
			return
		}
		http.Error(w, http.StatusText(http.StatusMethodNotAllowed), http.StatusMethodNotAllowed)
		return
	}
	for _, st := range r.statics {
		if !strings.HasPrefix(req.URL.Path, st.prefix) {
			continue
		}
		if st.fsys != nil {
			http.StripPrefix(st.prefix, http.FileServer(http.FS(st.fsys))).ServeHTTP(w, req)
			return
		}
		rel := strings.TrimPrefix(req.URL.Path, st.prefix)
		targetPath := filepath.Join(st.dir, filepath.Clean("/"+rel))

		baseDir, err := filepath.EvalSymlinks(st.dir)
		if err != nil {
			baseDir = filepath.Clean(st.dir)
		}
		realPath, err := filepath.EvalSymlinks(targetPath)
		if err != nil {
			r.writeNotFound(w, req)
			return
		}
		relCheck, err := filepath.Rel(baseDir, realPath)
		if err != nil || relCheck == ".." || strings.HasPrefix(relCheck, ".."+string(filepath.Separator)) {
			r.writeNotFound(w, req)
			return
		}
		fi, err := os.Stat(realPath)
		if err != nil {
			r.writeNotFound(w, req)
			return
		}
		if fi.IsDir() {
			indexPath := filepath.Join(realPath, "index.html")
			realIndex, err := filepath.EvalSymlinks(indexPath)
			if err != nil {
				r.writeNotFound(w, req)
				return
			}
			relIndexCheck, err := filepath.Rel(baseDir, realIndex)
			if err != nil || relIndexCheck == ".." || strings.HasPrefix(relIndexCheck, ".."+string(filepath.Separator)) {
				r.writeNotFound(w, req)
				return
			}
		}
		http.ServeFile(w, req, realPath)
		return
	}
	r.writeNotFound(w, req)
}

func (r *Router) writeNotFound(w http.ResponseWriter, req *http.Request) {
	if r.NotFound != nil {
		r.NotFound(w, req, nil)
		return
	}
	http.NotFound(w, req)
}

type headResponseWriter struct {
	http.ResponseWriter
}

func (h *headResponseWriter) Write(p []byte) (int, error) {
	return len(p), nil
}
