package web

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"mime/multipart"
	"path"
	"strconv"
	"strings"
)

func (r *Request) loadInputs() map[string]any {
	if r.inputsLoaded {
		return r.inputs
	}
	r.inputsLoaded = true
	data := make(map[string]any)

	// Query values (lowest precedence).
	for k, vs := range r.URL.Query() {
		if len(vs) == 1 {
			data[k] = vs[0]
		} else if len(vs) > 1 {
			data[k] = append([]string(nil), vs...)
		}
	}

	// Form values (override query).
	if r.IsForm() && r.Body != nil {
		if strings.Contains(strings.ToLower(r.Header.Get("Content-Type")), "multipart/form-data") {
			_ = r.ParseMultipartForm(32 << 20)
		} else {
			_ = r.ParseForm()
		}
		for k, vs := range r.PostForm {
			if len(vs) == 1 {
				data[k] = vs[0]
			} else if len(vs) > 1 {
				data[k] = append([]string(nil), vs...)
			}
		}
	}

	// JSON object body (override query/form, preserve body for later readers).
	if r.IsJSON() && r.Body != nil {
		raw, err := io.ReadAll(io.LimitReader(r.Body, maxBodyBytes))
		r.Body = io.NopCloser(bytes.NewReader(raw))
		if err == nil && len(bytes.TrimSpace(raw)) > 0 {
			var obj map[string]any
			if json.Unmarshal(raw, &obj) == nil {
				for k, v := range obj {
					data[k] = v
				}
			}
		}
	}

	r.inputs = data
	return r.inputs
}

// All returns all merged input values from query, form, and JSON body.
func (r *Request) All() map[string]any {
	src := r.loadInputs()
	out := make(map[string]any, len(src))
	for k, v := range src {
		out[k] = v
	}
	return out
}

// Merge inserts or overrides input values on the request input map.
func (r *Request) Merge(values map[string]any) *Request {
	in := r.loadInputs()
	for k, v := range values {
		in[k] = v
	}
	return r
}

// Input returns the string value for key from query, form, or JSON body.
func (r *Request) Input(key string, fallback ...string) string {
	v, ok := r.loadInputs()[key]
	if !ok || v == nil {
		if len(fallback) > 0 {
			return fallback[0]
		}
		return ""
	}
	switch t := v.(type) {
	case string:
		return t
	case []string:
		if len(t) > 0 {
			return t[0]
		}
		return ""
	default:
		return fmt.Sprint(t)
	}
}

// String is an alias for Input.
func (r *Request) String(key string, fallback ...string) string {
	return r.Input(key, fallback...)
}

// Int reads key from input and parses it as int.
func (r *Request) Int(key string, fallback ...int) int {
	def := 0
	if len(fallback) > 0 {
		def = fallback[0]
	}
	v, ok := r.loadInputs()[key]
	if !ok || v == nil {
		return def
	}
	switch t := v.(type) {
	case float64:
		return int(t)
	case int:
		return t
	case string:
		if n, err := strconv.Atoi(strings.TrimSpace(t)); err == nil {
			return n
		}
	}
	return def
}

// Float reads key from input and parses it as float64.
func (r *Request) Float(key string, fallback ...float64) float64 {
	def := 0.0
	if len(fallback) > 0 {
		def = fallback[0]
	}
	v, ok := r.loadInputs()[key]
	if !ok || v == nil {
		return def
	}
	switch t := v.(type) {
	case float64:
		return t
	case int:
		return float64(t)
	case string:
		if f, err := strconv.ParseFloat(strings.TrimSpace(t), 64); err == nil {
			return f
		}
	}
	return def
}

// Bool reads key from input and parses common truthy/falsy representations.
func (r *Request) Bool(key string, fallback ...bool) bool {
	def := false
	if len(fallback) > 0 {
		def = fallback[0]
	}
	v, ok := r.loadInputs()[key]
	if !ok || v == nil {
		return def
	}
	switch t := v.(type) {
	case bool:
		return t
	case float64:
		return t != 0
	case string:
		switch strings.ToLower(strings.TrimSpace(t)) {
		case "1", "true", "on", "yes":
			return true
		case "0", "false", "off", "no":
			return false
		}
	}
	return def
}

// StringSlice returns a slice of strings for key from query, form, or JSON array input.
func (r *Request) StringSlice(key string) []string {
	v, ok := r.loadInputs()[key]
	if !ok || v == nil {
		return nil
	}
	switch t := v.(type) {
	case []string:
		return append([]string(nil), t...)
	case []any:
		out := make([]string, 0, len(t))
		for _, item := range t {
			out = append(out, fmt.Sprint(item))
		}
		return out
	case string:
		if t == "" {
			return nil
		}
		return []string{t}
	default:
		return []string{fmt.Sprint(t)}
	}
}

// Only returns a map containing only the specified input keys that exist.
func (r *Request) Only(keys ...string) map[string]any {
	src := r.loadInputs()
	out := make(map[string]any, len(keys))
	for _, k := range keys {
		if v, ok := src[k]; ok {
			out[k] = v
		}
	}
	return out
}

// Except returns a map containing all input keys except those listed.
func (r *Request) Except(keys ...string) map[string]any {
	skip := make(map[string]bool, len(keys))
	for _, k := range keys {
		skip[k] = true
	}
	src := r.loadInputs()
	out := make(map[string]any, len(src))
	for k, v := range src {
		if !skip[k] {
			out[k] = v
		}
	}
	return out
}

// Has reports whether all listed keys exist in input.
func (r *Request) Has(keys ...string) bool {
	src := r.loadInputs()
	for _, k := range keys {
		if _, ok := src[k]; !ok {
			return false
		}
	}
	return len(keys) > 0
}

// HasAny reports whether at least one listed key exists in input.
func (r *Request) HasAny(keys ...string) bool {
	src := r.loadInputs()
	for _, k := range keys {
		if _, ok := src[k]; ok {
			return true
		}
	}
	return false
}

// Filled reports whether all listed keys exist and have non-empty values.
func (r *Request) Filled(keys ...string) bool {
	src := r.loadInputs()
	for _, k := range keys {
		v, ok := src[k]
		if !ok || isEmptyValue(v) {
			return false
		}
	}
	return len(keys) > 0
}

// Missing reports whether all listed keys are absent from input.
func (r *Request) Missing(keys ...string) bool {
	src := r.loadInputs()
	for _, k := range keys {
		if _, ok := src[k]; ok {
			return false
		}
	}
	return true
}

// WhenHas invokes fn with the input value when key exists.
func (r *Request) WhenHas(key string, fn func(any)) *Request {
	if v, ok := r.loadInputs()[key]; ok && fn != nil {
		fn(v)
	}
	return r
}

// WhenFilled invokes fn with the input value when key exists and is non-empty.
func (r *Request) WhenFilled(key string, fn func(any)) *Request {
	if v, ok := r.loadInputs()[key]; ok && !isEmptyValue(v) && fn != nil {
		fn(v)
	}
	return r
}

func isEmptyValue(v any) bool {
	if v == nil {
		return true
	}
	switch t := v.(type) {
	case string:
		return strings.TrimSpace(t) == ""
	case []string:
		return len(t) == 0
	case []any:
		return len(t) == 0
	case map[string]any:
		return len(t) == 0
	}
	return false
}

// Path returns the request URL path.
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
