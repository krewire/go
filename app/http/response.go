package http

import (
	"encoding/json"
	"errors"
	"io"
	"net/http"
)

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
