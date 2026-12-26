package web

import (
	"encoding/json"
	"io"
	"mime"
	"net/http"
	"net/url"
	"path/filepath"
	"regexp"
	"strings"
	"time"
)

const flashKeyPrefix = "_flash:"

var validJSONPCallback = regexp.MustCompile(`^[a-zA-Z_$][0-9a-zA-Z_$.]*$`)

// PaginationMeta summarizes page metadata for paginated JSON responses.
type PaginationMeta struct {
	Page       int `json:"page"`
	PerPage    int `json:"per_page"`
	Total      int `json:"total"`
	TotalPages int `json:"total_pages"`
}

// PaginatedResponse is the canonical envelope returned by Paginated.
type PaginatedResponse struct {
	Data any            `json:"data"`
	Meta PaginationMeta `json:"meta"`
}

// Paginated returns a 200 JSON response with pagination metadata.
func Paginated(items any, page, perPage, total int) *Response {
	if page < 1 {
		page = 1
	}
	if perPage < 1 {
		perPage = 15
	}
	if total < 0 {
		total = 0
	}
	totalPages := 0
	if total > 0 {
		totalPages = (total + perPage - 1) / perPage
	}
	return Respond().JSON(PaginatedResponse{
		Data: items,
		Meta: PaginationMeta{
			Page:       page,
			PerPage:    perPage,
			Total:      total,
			TotalPages: totalPages,
		},
	})
}

// WithStatus is a fluent alias for Status.
func (rs *Response) WithStatus(code int) *Response { return rs.Status(code) }

// Header sets a single response header value.
func (rs *Response) Header(key, value string) *Response { return rs.Set(key, value) }

// AddHeader appends a response header value without overwriting existing values.
func (rs *Response) AddHeader(key, value string) *Response {
	rs.header.Add(key, value)
	return rs
}

// WithHeaders sets multiple response headers at once.
func (rs *Response) WithHeaders(headers map[string]string) *Response {
	for k, v := range headers {
		rs.header.Set(k, v)
	}
	return rs
}

// ContentType explicitly sets the Content-Type header.
func (rs *Response) ContentType(ct string) *Response {
	rs.ctype = ct
	return rs
}

// Cookie attaches a cookie to be emitted via Set-Cookie on Write.
func (rs *Response) Cookie(c *http.Cookie) *Response {
	if c != nil {
		rs.cookies = append(rs.cookies, c)
	}
	return rs
}

// WithoutCookie expires a cookie by name on Write.
func (rs *Response) WithoutCookie(name string, path ...string) *Response {
	p := "/"
	if len(path) > 0 && path[0] != "" {
		p = path[0]
	}
	return rs.Cookie(&http.Cookie{
		Name:     name,
		Value:    "",
		Path:     p,
		MaxAge:   -1,
		Expires:  time.Unix(0, 0),
		HttpOnly: true,
	})
}

// Cache sets Cache-Control for maxAgeSeconds (public or private).
func (rs *Response) Cache(maxAgeSeconds int, public bool) *Response {
	scope := "private"
	if public {
		scope = "public"
	}
	return rs.Set("Cache-Control", scope+", max-age="+strconvItoa(maxAgeSeconds))
}

// NoCache sets Cache-Control headers forbidding caching.
func (rs *Response) NoCache() *Response {
	return rs.Set("Cache-Control", "no-store, no-cache, must-revalidate, private")
}

// ETag sets the ETag response header (quoting it if unquoted).
func (rs *Response) ETag(tag string) *Response {
	if tag != "" && !strings.HasPrefix(tag, `"`) && !strings.HasPrefix(tag, `W/"`) {
		tag = `"` + tag + `"`
	}
	return rs.Set("ETag", tag)
}

// Download configures an attachment download response.
func (rs *Response) Download(filename, contentType string, data []byte) *Response {
	safeName := filepath.Base(filename)
	if contentType == "" {
		contentType = "application/octet-stream"
	}
	rs.ctype = contentType
	rs.raw = data
	rs.body = nil
	rs.stream = nil
	rs.header.Set("Content-Disposition", mime.FormatMediaType("attachment", map[string]string{"filename": safeName}))
	return rs
}

// File configures an inline file response.
func (rs *Response) File(filename, contentType string, data []byte) *Response {
	safeName := filepath.Base(filename)
	if contentType == "" {
		contentType = "application/octet-stream"
	}
	rs.ctype = contentType
	rs.raw = data
	rs.body = nil
	rs.stream = nil
	rs.header.Set("Content-Disposition", mime.FormatMediaType("inline", map[string]string{"filename": safeName}))
	return rs
}

// Stream configures a chunked streaming response flushed after each write.
func (rs *Response) Stream(contentType string, fn func(w io.Writer) error) *Response {
	if contentType != "" {
		rs.ctype = contentType
	}
	rs.body = nil
	rs.raw = nil
	rs.stream = fn
	return rs
}

// StreamDownload configures a streaming file download response.
func (rs *Response) StreamDownload(filename, contentType string, fn func(w io.Writer) error) *Response {
	safeName := filepath.Base(filename)
	if contentType == "" {
		contentType = "application/octet-stream"
	}
	rs.header.Set("Content-Disposition", mime.FormatMediaType("attachment", map[string]string{"filename": safeName}))
	return rs.Stream(contentType, fn)
}

// JSONP writes a JSONP response when callback is a valid JavaScript identifier;
// otherwise it falls back to standard JSON.
func (rs *Response) JSONP(callback string, v any) *Response {
	callback = strings.TrimSpace(callback)
	if !validJSONPCallback.MatchString(callback) {
		return rs.JSON(v)
	}
	raw, err := json.Marshal(v)
	if err != nil {
		return rs.Status(http.StatusInternalServerError).JSON(map[string]string{"error": "encode failed"})
	}
	rs.body = nil
	rs.stream = nil
	rs.ctype = "application/javascript; charset=utf-8"
	rs.raw = []byte(callback + "(" + string(raw) + ");")
	return rs
}

// Flash stores a flash value in the request session if Sessions middleware ran.
func (rs *Response) Flash(r *Request, key, value string) *Response {
	if r != nil {
		if sess := SessionFrom(r.Context()); sess != nil {
			sess.Set(flashKeyPrefix+key, value)
		}
	}
	return rs
}

// DownloadResponse creates a 200 attachment download response.
func DownloadResponse(filename, contentType string, data []byte) *Response {
	return Respond().Download(filename, contentType, data)
}

// FileResponse creates a 200 inline file response.
func FileResponse(filename, contentType string, data []byte) *Response {
	return Respond().File(filename, contentType, data)
}

// StreamResponse creates a 200 streaming response.
func StreamResponse(contentType string, fn func(w io.Writer) error) *Response {
	return Respond().Stream(contentType, fn)
}

// Back returns a redirect response to a safe same-origin or relative Referer,
// falling back to fallback when Referer is missing or points off-origin.
func Back(r *Request, fallback string, code ...int) *Response {
	target := fallback
	if target == "" {
		target = "/"
	}
	if r != nil {
		if ref := strings.TrimSpace(r.Referer()); ref != "" {
			if u, err := url.Parse(ref); err == nil {
				if u.Host == "" && strings.HasPrefix(ref, "/") && !strings.HasPrefix(ref, "//") {
					target = ref
				} else if u.Host != "" && strings.EqualFold(u.Host, r.Host) {
					target = ref
				}
			}
		}
	}
	return Respond().Redirect(target, code...)
}

// RouteRedirect creates a redirect response to a named route.
func RouteRedirect(r *Router, name string, params PathParams, code ...int) (*Response, error) {
	u, err := r.URL(name, params)
	if err != nil {
		return nil, err
	}
	return Respond().Redirect(u, code...), nil
}
