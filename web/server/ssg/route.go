package ssg

import (
	"fmt"
	"net/url"
	"strings"
)

// NamedRoute registers a named route path used by the route() template helper.
func (s *Site) NamedRoute(name, path string) *Site {
	name = strings.TrimSpace(name)
	path = strings.TrimSpace(path)
	if name == "" || path == "" {
		return s
	}
	if s.namedRoutes == nil {
		s.namedRoutes = map[string]string{}
	}
	if !strings.HasPrefix(path, "/") && !strings.HasPrefix(path, "http://") && !strings.HasPrefix(path, "https://") {
		path = "/" + path
	}
	s.namedRoutes[name] = path
	return s
}

// WithRoutes registers multiple named routes in one call.
func (s *Site) WithRoutes(routes map[string]string) *Site {
	for name, path := range routes {
		s.NamedRoute(name, path)
	}
	return s
}

// Route resolves a named route to a URL path, substituting optional parameters.
// Parameters may be supplied as a single map[string]string / map[string]any, or
// as alternating key, value arguments (e.g. route("blog.post", "slug", "hello")).
// Returns "" if the route name is unknown or a required placeholder is missing.
func (s *Site) Route(name string, params ...any) string {
	pattern, ok := s.namedRoutes[strings.TrimSpace(name)]
	if !ok || pattern == "" {
		return ""
	}
	kv := parseRouteArgs(params...)
	out, ok := expandRoutePattern(pattern, kv)
	if !ok {
		return ""
	}
	if strings.HasPrefix(out, "http://") || strings.HasPrefix(out, "https://") {
		return out
	}
	if base := strings.TrimRight(s.BasePath, "/"); base != "" && base != "/" {
		if out == "/" {
			return base + "/"
		}
		return base + out
	}
	return out
}

func parseRouteArgs(params ...any) map[string]string {
	out := map[string]string{}
	if len(params) == 1 {
		switch m := params[0].(type) {
		case map[string]string:
			for k, v := range m {
				out[k] = v
			}
		case map[string]any:
			for k, v := range m {
				out[k] = fmt.Sprint(v)
			}
		}
		return out
	}
	for i := 0; i+1 < len(params); i += 2 {
		k := strings.TrimSpace(fmt.Sprint(params[i]))
		if k != "" {
			out[k] = fmt.Sprint(params[i+1])
		}
	}
	return out
}

func expandRoutePattern(pattern string, params map[string]string) (string, bool) {
	if pattern == "/" {
		return "/", true
	}
	parts := strings.Split(pattern, "/")
	for i, seg := range parts {
		if strings.HasPrefix(seg, "{") && strings.HasSuffix(seg, "}") && len(seg) > 2 {
			key := seg[1 : len(seg)-1]
			val, ok := params[key]
			if !ok || val == "" {
				return "", false
			}
			parts[i] = url.PathEscape(val)
			continue
		}
		if strings.HasPrefix(seg, ":") && len(seg) > 1 {
			key := seg[1:]
			val, ok := params[key]
			if !ok || val == "" {
				return "", false
			}
			parts[i] = url.PathEscape(val)
		}
	}
	out := strings.Join(parts, "/")
	if out == "" {
		return "/", true
	}
	return out, true
}

func defaultRouteName(path string) string {
	trimmed := strings.Trim(strings.TrimSpace(path), "/")
	if trimmed == "" {
		return "home"
	}
	trimmed = strings.TrimSuffix(trimmed, ".html")
	return strings.ReplaceAll(trimmed, "/", ".")
}
