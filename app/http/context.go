package http

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strconv"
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

// Response wraps http.ResponseWriter with structured content helpers.
type Response struct {
	w       http.ResponseWriter
	r       *http.Request
	status  int
	written bool
}

// NewResponse constructs a Response wrapper.
func NewResponse(w http.ResponseWriter, r *http.Request) *Response {
	return &Response{w: w, r: r, status: http.StatusOK}
}

// Raw returns the underlying http.ResponseWriter.
func (res *Response) Raw() http.ResponseWriter {
	if res == nil {
		return nil
	}
	return res.w
}

// Status sets the pending HTTP status code.
func (res *Response) Status(code int) *Response {
	if res != nil {
		res.status = code
	}
	return res
}

// Header sets a response header.
func (res *Response) Header(key, value string) *Response {
	if res != nil && res.w != nil {
		res.w.Header().Set(key, value)
	}
	return res
}

// Written reports whether a response body or status has been sent.
func (res *Response) Written() bool {
	return res != nil && res.written
}

// JSON writes a JSON payload with status code.
func (res *Response) JSON(status int, payload any) error {
	if res == nil || res.w == nil {
		return errors.New("http: nil response writer")
	}
	if status <= 0 {
		status = res.status
	}
	res.w.Header().Set("Content-Type", "application/json; charset=utf-8")
	res.w.WriteHeader(status)
	res.written = true
	return json.NewEncoder(res.w).Encode(payload)
}

// Text writes a plain text payload with status code.
func (res *Response) Text(status int, body string) error {
	if res == nil || res.w == nil {
		return errors.New("http: nil response writer")
	}
	if status <= 0 {
		status = res.status
	}
	res.w.Header().Set("Content-Type", "text/plain; charset=utf-8")
	res.w.WriteHeader(status)
	res.written = true
	_, err := res.w.Write([]byte(body))
	return err
}

// HTML writes an HTML response with status code.
func (res *Response) HTML(status int, markup string) error {
	if res == nil || res.w == nil {
		return errors.New("http: nil response writer")
	}
	if status <= 0 {
		status = res.status
	}
	res.w.Header().Set("Content-Type", "text/html; charset=utf-8")
	res.w.WriteHeader(status)
	res.written = true
	_, err := res.w.Write([]byte(markup))
	return err
}

// Problem writes an RFC 9457 Problem Details JSON response.
func (res *Response) Problem(status int, title, detail string, fields ...any) error {
	if res == nil || res.w == nil {
		return errors.New("http: nil response writer")
	}
	if status < 400 {
		status = http.StatusBadRequest
	}
	body := map[string]any{
		"type":   "about:blank",
		"title":  title,
		"status": status,
	}
	if detail != "" {
		body["detail"] = detail
	}
	if res.r != nil && res.r.URL != nil {
		body["instance"] = res.r.URL.Path
	}
	if len(fields) > 0 && fields[0] != nil {
		body["errors"] = fields[0]
	}
	res.w.Header().Set("Content-Type", "application/problem+json; charset=utf-8")
	res.w.WriteHeader(status)
	res.written = true
	return json.NewEncoder(res.w).Encode(body)
}

// NoContent writes HTTP 204 No Content.
func (res *Response) NoContent() {
	if res == nil || res.w == nil {
		return
	}
	res.w.WriteHeader(http.StatusNoContent)
	res.written = true
}

// Redirect issues an HTTP redirect response.
func (res *Response) Redirect(status int, location string) {
	if res == nil || res.w == nil || res.r == nil {
		return
	}
	if status < 300 || status >= 400 {
		status = http.StatusFound
	}
	http.Redirect(res.w, res.r, location, status)
	res.written = true
}

// Stream copies data from reader to the response with the given content type.
func (res *Response) Stream(status int, contentType string, r io.Reader) error {
	if res == nil || res.w == nil {
		return errors.New("http: nil response writer")
	}
	if status <= 0 {
		status = res.status
	}
	if contentType != "" {
		res.w.Header().Set("Content-Type", contentType)
	}
	res.w.WriteHeader(status)
	res.written = true
	_, err := io.Copy(res.w, r)
	return err
}

// AppError represents a structured application-level error mapped to HTTP status
// codes by controllers and the error handler boundary.
type AppError struct {
	Status int
	Code   string
	Title  string
	Detail string
	Fields any
	Err    error
}

func (e *AppError) Error() string {
	if e == nil {
		return ""
	}
	if e.Detail != "" {
		return e.Detail
	}
	if e.Title != "" {
		return e.Title
	}
	if e.Err != nil {
		return e.Err.Error()
	}
	return http.StatusText(e.Status)
}

func (e *AppError) Unwrap() error {
	if e == nil {
		return nil
	}
	return e.Err
}

func BadRequest(detail string, err error) *AppError {
	return &AppError{Status: http.StatusBadRequest, Code: "bad_request", Title: "Bad Request", Detail: detail, Err: err}
}

func Unauthorized(detail string, err error) *AppError {
	return &AppError{Status: http.StatusUnauthorized, Code: "unauthorized", Title: "Unauthorized", Detail: detail, Err: err}
}

func Forbidden(detail string, err error) *AppError {
	return &AppError{Status: http.StatusForbidden, Code: "forbidden", Title: "Forbidden", Detail: detail, Err: err}
}

func NotFound(detail string, err error) *AppError {
	return &AppError{Status: http.StatusNotFound, Code: "not_found", Title: "Not Found", Detail: detail, Err: err}
}

func Conflict(detail string, err error) *AppError {
	return &AppError{Status: http.StatusConflict, Code: "conflict", Title: "Conflict", Detail: detail, Err: err}
}

func Unprocessable(detail string, fields any) *AppError {
	var err error
	if e, ok := fields.(error); ok {
		err = e
	}
	return &AppError{Status: http.StatusUnprocessableEntity, Code: "validation_error", Title: "Unprocessable Entity", Detail: detail, Fields: fields, Err: err}
}

func InternalError(detail string, err error) *AppError {
	return &AppError{Status: http.StatusInternalServerError, Code: "internal_error", Title: "Internal Server Error", Detail: detail, Err: err}
}

// Handler processes a typed Request/Response pair and returns an error to be
// handled by the centralized ErrorHandler.
type Handler func(req *Request, res *Response) error

// Adapt converts a Handler into a router.HandlerFunc backed by errH.
func Adapt(h Handler, errH ErrorHandler) router.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request, params router.Params) {
		req := NewRequest(r, params)
		res := NewResponse(w, r)
		err := h(req, res)
		if err == nil || res.Written() {
			return
		}
		var appErr *AppError
		if errors.As(err, &appErr) {
			if appErr.Status >= 500 && errH != nil {
				errH.Handle(w, r, appErr.Status, appErr, "")
				return
			}
			_ = res.Problem(appErr.Status, appErr.Title, appErr.Detail, appErr.Fields)
			return
		}
		if errH != nil {
			errH.Handle(w, r, http.StatusInternalServerError, err, "")
			return
		}
		http.Error(w, fmt.Sprintf("internal error (%s)", strconv.Itoa(http.StatusInternalServerError)), http.StatusInternalServerError)
	}
}

// Use appends global middleware onto the Kernel router.
func (k *Kernel) Use(mw ...router.Middleware) {
	if k == nil || k.Router == nil {
		return
	}
	for _, m := range mw {
		if m != nil {
			k.Router.Use(m)
		}
	}
}
