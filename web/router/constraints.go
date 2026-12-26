package router

import (
	"regexp"
	"strings"
)

func (r *Router) derive() *Router {
	return &Router{
		base:       r.base,
		parent:     r.root(),
		chain:      append([]namedMiddleware(nil), r.chain...),
		namePrefix: r.namePrefix,
		domain:     r.domain,
		where:      cloneMap(r.where),
		defaults:   cloneMap(r.defaults),
	}
}

// Prefix is an alias for Group(prefix).
func (r *Router) Prefix(prefix string) *Router { return r.Group(prefix) }

// Name returns a derived router that prefixes all route names registered through it.
func (r *Router) Name(prefix string) *Router {
	d := r.derive()
	d.namePrefix = r.namePrefix + prefix
	return d
}

// As is an alias for Name.
func (r *Router) As(prefix string) *Router { return r.Name(prefix) }

// Domain returns a derived router scoped to a host or parameterized subdomain pattern
// (for example, "{tenant}.example.com").
func (r *Router) Domain(domain string) *Router {
	d := r.derive()
	d.domain = strings.TrimSpace(domain)
	return d
}

// AliasMiddleware registers a named middleware alias on the root router.
func (r *Router) AliasMiddleware(name string, mw Middleware) *Router {
	root := r.root()
	if root.mwAliases == nil {
		root.mwAliases = make(map[string]Middleware)
	}
	root.mwAliases[name] = mw
	return r
}

// MiddlewareGroup registers a named group of middleware on the root router.
func (r *Router) MiddlewareGroup(name string, mws ...Middleware) *Router {
	root := r.root()
	if root.mwGroups == nil {
		root.mwGroups = make(map[string][]Middleware)
	}
	root.mwGroups[name] = append([]Middleware(nil), mws...)
	return r
}

func (r *Router) resolveNamedMiddleware(names ...string) []namedMiddleware {
	root := r.root()
	out := make([]namedMiddleware, 0, len(names))
	for _, name := range names {
		if grp, ok := root.mwGroups[name]; ok {
			for _, mw := range grp {
				out = append(out, namedMiddleware{name: name, mw: mw})
			}
			continue
		}
		if mw, ok := root.mwAliases[name]; ok {
			out = append(out, namedMiddleware{name: name, mw: mw})
			continue
		}
		panic("router: unknown middleware alias or group " + name)
	}
	return out
}

// WithMiddleware returns a derived router adding named middleware aliases or groups.
func (r *Router) WithMiddleware(names ...string) *Router {
	d := r.derive()
	d.chain = append(d.chain, r.resolveNamedMiddleware(names...)...)
	return d
}

// WithoutMiddleware returns a derived router omitting any inherited named middleware
// matching names.
func (r *Router) WithoutMiddleware(names ...string) *Router {
	d := r.derive()
	d.chain = filterNamedMiddleware(d.chain, names)
	return d
}

func filterNamedMiddleware(chain []namedMiddleware, skip []string) []namedMiddleware {
	if len(skip) == 0 || len(chain) == 0 {
		return chain
	}
	blocked := make(map[string]bool, len(skip))
	for _, n := range skip {
		blocked[n] = true
	}
	out := make([]namedMiddleware, 0, len(chain))
	for _, entry := range chain {
		if entry.name != "" && blocked[entry.name] {
			continue
		}
		out = append(out, entry)
	}
	return out
}

// Middleware returns a derived router that adds middleware to the current chain.
func (r *Router) Middleware(mws ...Middleware) *Router { return r.Group("", mws...) }

// Where adds a regex param constraint to the derived router.
func (r *Router) Where(param, constraint string) *Router {
	d := r.derive()
	if d.where == nil {
		d.where = map[string]string{}
	}
	d.where[param] = constraint
	return d
}

// WhereNumber constrains each named parameter to digits ([0-9]+).
func (r *Router) WhereNumber(params ...string) *Router {
	return r.whereAll(params, `[0-9]+`)
}

// WhereAlpha constrains each named parameter to ASCII letters ([a-zA-Z]+).
func (r *Router) WhereAlpha(params ...string) *Router {
	return r.whereAll(params, `[a-zA-Z]+`)
}

// WhereAlphaNumeric constrains each named parameter to ASCII letters and digits.
func (r *Router) WhereAlphaNumeric(params ...string) *Router {
	return r.whereAll(params, `[a-zA-Z0-9]+`)
}

// WhereUUID constrains each named parameter to a canonical UUID string.
func (r *Router) WhereUUID(params ...string) *Router {
	return r.whereAll(params, `[0-9a-fA-F]{8}-[0-9a-fA-F]{4}-[0-9a-fA-F]{4}-[0-9a-fA-F]{4}-[0-9a-fA-F]{12}`)
}

// WhereIn constrains param to one of the supplied literal values.
func (r *Router) WhereIn(param string, values ...string) *Router {
	return r.Where(param, buildInPattern(values))
}

// Defaults sets a default value for an optional route parameter.
func (r *Router) Defaults(param, value string) *Router {
	d := r.derive()
	if d.defaults == nil {
		d.defaults = map[string]string{}
	}
	d.defaults[param] = value
	return d
}

func (r *Router) whereAll(params []string, pattern string) *Router {
	cur := r
	for _, p := range params {
		cur = cur.Where(p, pattern)
	}
	return cur
}

func buildInPattern(values []string) string {
	escaped := make([]string, 0, len(values))
	for _, v := range values {
		escaped = append(escaped, regexp.QuoteMeta(v))
	}
	return strings.Join(escaped, "|")
}

func cloneMap(m map[string]string) map[string]string {
	if m == nil {
		return nil
	}
	out := make(map[string]string, len(m))
	for k, v := range m {
		out[k] = v
	}
	return out
}
