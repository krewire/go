package web

import (
	"fmt"
	"net"
	"net/http"
	"regexp"
	"strconv"
	"strings"
)

// Params holds the path variables extracted from a route pattern.
type Params map[string]string

// Get returns the parameter value for key, or "" if absent.
func (p Params) Get(key string) string { return p[key] }

// Or returns the parameter value for key, or fallback when absent or empty.
func (p Params) Or(key, fallback string) string {
	if v := p[key]; v != "" {
		return v
	}
	return fallback
}

// Int parses the parameter value for key as an int.
func (p Params) Int(key string) (int, bool) {
	v := p[key]
	if v == "" {
		return 0, false
	}
	n, err := strconv.Atoi(v)
	return n, err == nil
}

// Int64 parses the parameter value for key as an int64.
func (p Params) Int64(key string) (int64, bool) {
	v := p[key]
	if v == "" {
		return 0, false
	}
	n, err := strconv.ParseInt(v, 10, 64)
	return n, err == nil
}

// HandlerFunc handles an HTTP request with the route's parameters.
type HandlerFunc func(http.ResponseWriter, *http.Request, Params)

// Route represents a registered HTTP route pattern, handler, and path segments.
type Route struct {
	method      string
	pattern     string
	name        string
	domain      string
	domainSegs  []segment
	handle      HandlerFunc
	segments    []segment
	constraints map[string]string
	compiled    map[string]*regexp.Regexp
	defaults    map[string]string
}

// Method returns the HTTP method of the route.
func (rt *Route) Method() string { return rt.method }

// Pattern returns the registered path pattern.
func (rt *Route) Pattern() string { return rt.pattern }

// Name returns the route name.
func (rt *Route) Name() string { return rt.name }

// Domain returns the route host/domain pattern, if scoped.
func (rt *Route) Domain() string { return rt.domain }

type segment struct {
	text     string
	param    string
	hasParam bool
	optional bool
	wildcard bool
}

// joinPattern mounts pattern under base, preserving a leading slash when the
// base has one (e.g. base "/api/v1" + pattern "/users" -> "/api/v1/users").
func joinPattern(base, pattern string) string {
	trimmed := strings.Trim(pattern, "/")
	if base == "" {
		return "/" + trimmed
	}
	if trimmed == "" {
		return "/" + strings.Trim(base, "/")
	}
	return strings.TrimRight(base, "/") + "/" + trimmed
}

func compileConstraints(constraints map[string]string) map[string]*regexp.Regexp {
	if len(constraints) == 0 {
		return nil
	}
	out := make(map[string]*regexp.Regexp, len(constraints))
	for k, reStr := range constraints {
		if reStr == "" {
			continue
		}
		re, err := regexp.Compile("^(?:" + reStr + ")$")
		if err != nil {
			panic(fmt.Sprintf("web: invalid constraint regex %q for param %q: %v", reStr, k, err))
		}
		out[k] = re
	}
	return out
}

func stripPort(host string) string {
	if h, _, err := net.SplitHostPort(host); err == nil {
		return h
	}
	return host
}

func splitHost(host string) []string {
	return strings.FieldsFunc(strings.ToLower(stripPort(strings.TrimSpace(host))), func(r rune) bool { return r == '.' })
}

func parseDomain(domain string) []segment {
	domain = strings.TrimSpace(domain)
	if domain == "" {
		return nil
	}
	parts := splitHost(domain)
	segs := make([]segment, 0, len(parts))
	for _, part := range parts {
		if len(part) > 2 && strings.HasPrefix(part, "{") && strings.HasSuffix(part, "}") {
			segs = append(segs, segment{param: part[1 : len(part)-1], hasParam: true})
			continue
		}
		segs = append(segs, segment{text: part})
	}
	return segs
}

func (rt *Route) matchDomain(host string) (Params, bool) {
	if len(rt.domainSegs) == 0 {
		return nil, true
	}
	parts := splitHost(host)
	if len(parts) != len(rt.domainSegs) {
		return nil, false
	}
	params := make(Params)
	for i, seg := range rt.domainSegs {
		if seg.hasParam {
			if parts[i] == "" || !rt.checkConstraint(seg.param, parts[i]) {
				return nil, false
			}
			params[seg.param] = parts[i]
			continue
		}
		if seg.text != parts[i] {
			return nil, false
		}
	}
	return params, true
}

func (rt *Route) checkConstraint(param, value string) bool {
	if re, ok := rt.compiled[param]; ok && re != nil {
		return re.MatchString(value)
	}
	if reStr, ok := rt.constraints[param]; ok && reStr != "" {
		if re, err := regexp.Compile("^(?:" + reStr + ")$"); err == nil {
			return re.MatchString(value)
		}
	}
	return true
}

// match reports whether path matches the route pattern and returns extracted parameters.
func (rt *Route) match(path string) (Params, bool) {
	parts := splitPath(path)
	params := make(Params, len(rt.segments))
	pi := 0
	for si, seg := range rt.segments {
		if seg.wildcard {
			rest := strings.Join(parts[pi:], "/")
			if rest == "" {
				if seg.optional {
					if def, ok := rt.defaults[seg.param]; ok {
						params[seg.param] = def
					}
					return params, true
				}
				return nil, false
			}
			if !rt.checkConstraint(seg.param, rest) {
				return nil, false
			}
			params[seg.param] = rest
			return params, true
		}
		if pi >= len(parts) {
			if seg.optional {
				if def, ok := rt.defaults[seg.param]; ok {
					params[seg.param] = def
				}
				for j := si + 1; j < len(rt.segments); j++ {
					if !rt.segments[j].optional {
						return nil, false
					}
					if def, ok := rt.defaults[rt.segments[j].param]; ok {
						params[rt.segments[j].param] = def
					}
				}
				return params, true
			}
			return nil, false
		}
		if seg.hasParam {
			if parts[pi] == "" || !rt.checkConstraint(seg.param, parts[pi]) {
				return nil, false
			}
			params[seg.param] = parts[pi]
			pi++
			continue
		}
		if seg.text != parts[pi] {
			return nil, false
		}
		pi++
	}
	if pi != len(parts) {
		return nil, false
	}
	return params, true
}

func (rt *Route) matchRequest(host, path string) (Params, bool) {
	dParams, ok := rt.matchDomain(host)
	if !ok {
		return nil, false
	}
	pParams, ok := rt.match(path)
	if !ok {
		return nil, false
	}
	if len(dParams) == 0 {
		return pParams, true
	}
	if pParams == nil {
		pParams = make(Params, len(dParams))
	}
	for k, v := range dParams {
		pParams[k] = v
	}
	return pParams, true
}

func parsePattern(pattern string) []segment {
	segs := make([]segment, 0, 8)
	for _, part := range splitPath(pattern) {
		if len(part) > 2 && strings.HasPrefix(part, "{") && strings.HasSuffix(part, "}") {
			inner := part[1 : len(part)-1]
			seg := segment{hasParam: true}
			if strings.HasSuffix(inner, "...?") {
				seg.param = strings.TrimSuffix(inner, "...?")
				seg.wildcard = true
				seg.optional = true
			} else if strings.HasSuffix(inner, "...") {
				seg.param = strings.TrimSuffix(inner, "...")
				seg.wildcard = true
			} else if strings.HasSuffix(inner, "?") {
				seg.param = strings.TrimSuffix(inner, "?")
				seg.optional = true
			} else {
				seg.param = inner
			}
			segs = append(segs, seg)
			continue
		}
		segs = append(segs, segment{text: part})
	}
	return segs
}

// splitPath splits a URL path into non-empty segments.
func splitPath(p string) []string {
	return strings.FieldsFunc(p, func(r rune) bool { return r == '/' })
}
