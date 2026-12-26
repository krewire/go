package web

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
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
