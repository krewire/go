package http

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"strings"

	"pkg.krewire.com/go/security/validation"
	"pkg.krewire.com/go/web/router"
)

// Request wraps an incoming *http.Request together with matched route
// parameters and ergonomic input binding helpers.
type Request struct {
	raw    *http.Request
	params router.Params
}

// NewRequest constructs a Request wrapper from an *http.Request and router.Params.
func NewRequest(r *http.Request, params router.Params) *Request {
	return &Request{raw: r, params: params}
}

// Raw returns the underlying *http.Request.
func (r *Request) Raw() *http.Request {
	if r == nil {
		return nil
	}
	return r.raw
}

// Context returns the request context, or context.Background() if nil.
func (r *Request) Context() context.Context {
	if r != nil && r.raw != nil {
		return r.raw.Context()
	}
	return context.Background()
}

// WithContext returns a shallow copy of Request with an updated context.
func (r *Request) WithContext(ctx context.Context) *Request {
	if r == nil || r.raw == nil {
		return r
	}
	return &Request{raw: r.raw.WithContext(ctx), params: r.params}
}

// Method returns the HTTP method.
func (r *Request) Method() string {
	if r == nil || r.raw == nil {
		return ""
	}
	return r.raw.Method
}

// Path returns the request URL path.
func (r *Request) Path() string {
	if r == nil || r.raw == nil || r.raw.URL == nil {
		return ""
	}
	return r.raw.URL.Path
}

// Params returns all extracted route parameters.
func (r *Request) Params() router.Params {
	if r == nil {
		return nil
	}
	return r.params
}

// Param returns the named route parameter value.
func (r *Request) Param(key string) string {
	if r == nil {
		return ""
	}
	return r.params.Get(key)
}

// ParamInt parses the named route parameter as an int.
func (r *Request) ParamInt(key string) (int, bool) {
	if r == nil {
		return 0, false
	}
	return r.params.Int(key)
}

// Query returns a query parameter value.
func (r *Request) Query(key string) string {
	if r == nil || r.raw == nil || r.raw.URL == nil {
		return ""
	}
	return r.raw.URL.Query().Get(key)
}

// QueryDefault returns a query parameter or fallback if empty.
func (r *Request) QueryDefault(key, fallback string) string {
	if v := strings.TrimSpace(r.Query(key)); v != "" {
		return v
	}
	return fallback
}

// Header returns a request header value.
func (r *Request) Header(key string) string {
	if r == nil || r.raw == nil {
		return ""
	}
	return r.raw.Header.Get(key)
}

// RequestID returns the correlation request ID header if present.
func (r *Request) RequestID() string {
	return r.Header("X-Request-Id")
}

// BearerToken extracts a Bearer token from the Authorization header.
func (r *Request) BearerToken() string {
	auth := strings.TrimSpace(r.Header("Authorization"))
	if len(auth) > 7 && strings.EqualFold(auth[:7], "Bearer ") {
		return strings.TrimSpace(auth[7:])
	}
	return ""
}

// BodyBytes reads and returns the raw request body.
func (r *Request) BodyBytes() ([]byte, error) {
	if r == nil || r.raw == nil || r.raw.Body == nil {
		return nil, errors.New("http: empty request body")
	}
	return io.ReadAll(r.raw.Body)
}

// BindJSON decodes a JSON request body into dst.
func (r *Request) BindJSON(dst any) error {
	if r == nil || r.raw == nil || r.raw.Body == nil {
		return BadRequest("request body is required", nil)
	}
	if err := json.NewDecoder(r.raw.Body).Decode(dst); err != nil {
		return BadRequest("invalid JSON payload", err)
	}
	return nil
}

// Validatable is optionally implemented by DTOs for custom domain validation.
type Validatable interface {
	Validate() error
}

// BindAndValidate decodes JSON into dst and validates struct tags plus
// Validatable.Validate() if implemented.
func (r *Request) BindAndValidate(dst any) error {
	if err := r.BindJSON(dst); err != nil {
		return err
	}
	if err := validation.Struct(dst); err != nil {
		var ve *validation.ValidationError
		if errors.As(err, &ve) {
			return Unprocessable("validation failed", ve.Fields)
		}
		return Unprocessable("validation failed", err)
	}
	if v, ok := dst.(Validatable); ok {
		if err := v.Validate(); err != nil {
			return Unprocessable(err.Error(), err)
		}
	}
	return nil
}
