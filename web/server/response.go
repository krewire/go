package web

import (
	"encoding/json"
	"io"
	"net/http"
)

const (
	MimeJSON = "application/json; charset=utf-8"
	MimeHTML = "text/html; charset=utf-8"
	MimeText = "text/plain; charset=utf-8"
)

// HTML writes an HTML response with the given status code.
func HTML(w http.ResponseWriter, code int, body string) {
	w.Header().Set("Content-Type", MimeHTML)
	w.WriteHeader(code)
	io.WriteString(w, body)
}

// Redirect responds with a redirect to the target URL.
func Redirect(w http.ResponseWriter, r *http.Request, url string, code int) {
	http.Redirect(w, r, url, code)
}

// Response is a fluent HTTP response under construction. Finish with Write,
// or return it from an H handler to have the framework flush it.
type Response struct {
	status  int
	header  http.Header
	cookies []*http.Cookie
	body    any
	raw     []byte
	ctype   string
	loc     string
	stream  func(w io.Writer) error
}

// Respond starts a 200 response.
func Respond() *Response { return &Response{status: http.StatusOK, header: http.Header{}} }

// Created starts a 201 JSON response carrying v.
func Created(v any) *Response { return Respond().Status(http.StatusCreated).JSON(v) }

// NoContent is a 204 response with no body.
func NoContent() *Response { return &Response{status: http.StatusNoContent, header: http.Header{}} }

// Status sets the response status code.
func (rs *Response) Status(code int) *Response {
	rs.status = code
	return rs
}

// Set sets a response header value.
func (rs *Response) Set(key, value string) *Response {
	rs.header.Set(key, value)
	return rs
}

// JSON sets the body, encoded as JSON on Write.
func (rs *Response) JSON(v any) *Response {
	rs.body = v
	rs.ctype = MimeJSON
	return rs
}

// Text sets a plain-text body.
func (rs *Response) Text(s string) *Response {
	rs.raw = []byte(s)
	rs.ctype = MimeText
	return rs
}

// HTML sets an HTML body on the Response builder.
func (rs *Response) HTML(s string) *Response {
	rs.raw = []byte(s)
	rs.ctype = MimeHTML
	return rs
}

// Blob sets raw bytes with an explicit content type.
func (rs *Response) Blob(ctype string, b []byte) *Response {
	rs.raw = b
	rs.ctype = ctype
	return rs
}

// Redirect turns the response into a redirect to url (default 302).
func (rs *Response) Redirect(url string, code ...int) *Response {
	rs.loc = url
	if len(code) > 0 {
		rs.status = code[0]
	} else {
		rs.status = http.StatusFound
	}
	rs.body = nil
	rs.raw = nil
	return rs
}

// Write flushes the response: headers and cookies first, then status, then body or stream.
func (rs *Response) Write(w http.ResponseWriter) {
	for k, vs := range rs.header {
		for _, v := range vs {
			w.Header().Add(k, v)
		}
	}
	for _, c := range rs.cookies {
		http.SetCookie(w, c)
	}
	if rs.loc != "" {
		w.Header().Set("Location", rs.loc)
		w.WriteHeader(rs.status)
		return
	}
	if rs.ctype != "" {
		w.Header().Set("Content-Type", rs.ctype)
	} else if rs.body != nil {
		w.Header().Set("Content-Type", MimeJSON)
	}
	w.WriteHeader(rs.status)
	switch {
	case rs.stream != nil:
		fl, _ := w.(http.Flusher)
		_ = rs.stream(&flushingWriter{w: w, fl: fl})
	case rs.body != nil:
		_ = json.NewEncoder(w).Encode(rs.body)
	case len(rs.raw) > 0:
		_, _ = w.Write(rs.raw)
	}
}

type flushingWriter struct {
	w  io.Writer
	fl http.Flusher
}

func (f *flushingWriter) Write(p []byte) (int, error) {
	n, err := f.w.Write(p)
	if f.fl != nil {
		f.fl.Flush()
	}
	return n, err
}
