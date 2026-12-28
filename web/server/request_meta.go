package web

import (
	"mime/multipart"
	"path"
	"strings"
)

func (r *Request) Path() string {
	return r.URL.Path
}

// HostName returns the host name without port.
func (r *Request) HostName() string {
	return stripPort(r.Host)
}

// Scheme returns the resolved request scheme ("https" or "http"), honoring TrustProxies.
func (r *Request) Scheme() string {
	if s := SchemeFrom(r.Context()); s != "" {
		return s
	}
	if r.TLS != nil {
		return "https"
	}
	return "http"
}

// IsSecure reports whether the request arrived over HTTPS.
func (r *Request) IsSecure() bool {
	return strings.EqualFold(r.Scheme(), "https")
}

// URLWithoutQuery returns scheme://host/path without query parameters.
func (r *Request) URLWithoutQuery() string {
	return r.Scheme() + "://" + r.Host + r.URL.Path
}

// FullURL returns scheme://host/path?query.
func (r *Request) FullURL() string {
	if r.URL.RawQuery == "" {
		return r.URLWithoutQuery()
	}
	return r.URLWithoutQuery() + "?" + r.URL.RawQuery
}

// ClientIP returns the resolved client IP, honoring TrustProxies context when set.
func (r *Request) ClientIP() string {
	if ip := ClientIPFrom(r.Context()); ip != "" {
		return ip
	}
	return stripPort(r.RemoteAddr)
}

// IsPath reports whether the request path matches any glob pattern (e.g. "/admin/*").
func (r *Request) IsPath(patterns ...string) bool {
	p := r.URL.Path
	for _, pat := range patterns {
		if matchWildcard(pat, p) {
			return true
		}
	}
	return false
}

// RouteName returns the matched route name stored by Router, or "".
func (r *Request) RouteName() string {
	return RouteNameFrom(r.Context())
}

// RouteIs reports whether the matched route name matches any glob pattern (e.g. "users.*").
func (r *Request) RouteIs(patterns ...string) bool {
	name := r.RouteName()
	if name == "" {
		return false
	}
	for _, pat := range patterns {
		if matchWildcard(pat, name) {
			return true
		}
	}
	return false
}

func matchWildcard(pattern, value string) bool {
	if pattern == "*" || pattern == value {
		return true
	}
	if strings.HasSuffix(pattern, "*") {
		return strings.HasPrefix(value, strings.TrimSuffix(pattern, "*"))
	}
	matched, err := path.Match(pattern, value)
	return err == nil && matched
}

// BearerToken extracts the token from an Authorization: Bearer header.
func (r *Request) BearerToken() string {
	auth := strings.TrimSpace(r.Header.Get("Authorization"))
	if len(auth) > 7 && strings.EqualFold(auth[:7], "Bearer ") {
		return strings.TrimSpace(auth[7:])
	}
	return ""
}

// UserAgent returns the User-Agent header value.
func (r *Request) UserAgent() string {
	return r.Header.Get("User-Agent")
}

// Referer returns the Referer header value.
func (r *Request) Referer() string {
	return r.Header.Get("Referer")
}

// HeaderOr returns the header value or fallback when empty.
func (r *Request) HeaderOr(key, fallback string) string {
	if v := r.Header.Get(key); v != "" {
		return v
	}
	return fallback
}

// HasHeader reports whether key is present in the request headers.
func (r *Request) HasHeader(key string) bool {
	_, ok := r.Header[httpCanonicalKey(key)]
	return ok
}

func httpCanonicalKey(k string) string {
	parts := strings.Split(k, "-")
	for i, p := range parts {
		if p == "" {
			continue
		}
		parts[i] = strings.ToUpper(p[:1]) + strings.ToLower(p[1:])
	}
	return strings.Join(parts, "-")
}

// IsAJAX reports whether the request includes X-Requested-With: XMLHttpRequest.
func (r *Request) IsAJAX() bool {
	return strings.EqualFold(r.Header.Get("X-Requested-With"), "XMLHttpRequest")
}

// IsPrefetch reports whether the request is a browser prefetch.
func (r *Request) IsPrefetch() bool {
	return strings.EqualFold(r.Header.Get("Purpose"), "prefetch") ||
		strings.EqualFold(r.Header.Get("X-Moz"), "prefetch") ||
		strings.EqualFold(r.Header.Get("Sec-Purpose"), "prefetch")
}

// ExpectsJSON reports whether the request expects a JSON response.
func (r *Request) ExpectsJSON() bool {
	return r.IsAJAX() || r.WantsJSON()
}

// CookieValue returns the cookie value or fallback when absent.
func (r *Request) CookieValue(name string, fallback ...string) string {
	c, err := r.Cookie(name)
	if err != nil {
		if len(fallback) > 0 {
			return fallback[0]
		}
		return ""
	}
	return c.Value
}

// HasCookie reports whether cookie name is present.
func (r *Request) HasCookie(name string) bool {
	_, err := r.Cookie(name)
	return err == nil
}

// FileHeader returns the first multipart file header for key, if present.
func (r *Request) FileHeader(key string) (*multipart.FileHeader, bool) {
	if r.MultipartForm == nil {
		if !strings.Contains(strings.ToLower(r.Header.Get("Content-Type")), "multipart/form-data") {
			return nil, false
		}
		if err := r.ParseMultipartForm(32 << 20); err != nil {
			return nil, false
		}
	}
	files := r.MultipartForm.File[key]
	if len(files) == 0 {
		return nil, false
	}
	return files[0], true
}

// HasFile reports whether a multipart upload exists for key.
func (r *Request) HasFile(key string) bool {
	_, ok := r.FileHeader(key)
	return ok
}

// Accepts returns the first candidate content type matching the Accept header,
// or "" if none match.
func (r *Request) Accepts(contentTypes ...string) string {
	accept := strings.ToLower(r.Header.Get("Accept"))
	if accept == "" || strings.Contains(accept, "*/*") {
		if len(contentTypes) > 0 {
			return contentTypes[0]
		}
		return ""
	}
	for _, ct := range contentTypes {
		lc := strings.ToLower(ct)
		if strings.Contains(accept, lc) {
			return ct
		}
		if slash := strings.IndexByte(lc, '/'); slash > 0 && strings.Contains(accept, lc[:slash]+"/*") {
			return ct
		}
	}
	return ""
}
