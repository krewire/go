package web

import (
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
	handle      HandlerFunc
	segments    []segment
	constraints map[string]string
}

type segment struct {
	text     string
	param    string
	hasParam bool
}

// joinPattern mounts pattern under base, preserving a leading slash when the
// base has one (e.g. base "/api/v1" + pattern "/users" -> "/api/v1/users").
func joinPattern(base, pattern string) string {
	trimmed := strings.Trim(pattern, "/")
	if base == "" {
		return "/" + trimmed
	}
	return strings.TrimRight(base, "/") + "/" + trimmed
}

// match reports whether path matches the route pattern and returns extracted parameters.
func (rt *Route) match(path string) (Params, bool) {
	parts := splitPath(path)
	if len(parts) != len(rt.segments) {
		return nil, false
	}
	params := make(Params, len(rt.segments))
	for i, seg := range rt.segments {
		if seg.hasParam {
			if parts[i] == "" {
				return nil, false
			}
			if reStr, ok := rt.constraints[seg.param]; ok && reStr != "" {
				if re, err := regexp.Compile("^(?:" + reStr + ")$"); err == nil && !re.MatchString(parts[i]) {
					return nil, false
				}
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

func parsePattern(pattern string) []segment {
	segs := make([]segment, 0, 8)
	for _, part := range splitPath(pattern) {
		if len(part) > 2 && strings.HasPrefix(part, "{") && strings.HasSuffix(part, "}") {
			segs = append(segs, segment{param: part[1 : len(part)-1], hasParam: true})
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
