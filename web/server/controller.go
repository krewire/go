package web

import "net/http"

type scopedMiddleware struct {
	mws    []Middleware
	only   map[string]bool
	except map[string]bool
}

// BaseController is an optional embed for controllers that share middleware,
// view rendering, authorization guards, and response helpers.
type BaseController struct {
	middlewares  []Middleware
	scoped       []scopedMiddleware
	viewRenderer func(name string, data any) (string, error)
}

// Use appends middleware applied to all controller actions.
func (b *BaseController) Use(mw ...Middleware) { b.middlewares = append(b.middlewares, mw...) }

// UseOnly registers middleware executed only for the named actions.
func (b *BaseController) UseOnly(mws []Middleware, actions ...string) {
	only := make(map[string]bool, len(actions))
	for _, a := range actions {
		only[a] = true
	}
	b.scoped = append(b.scoped, scopedMiddleware{mws: append([]Middleware(nil), mws...), only: only})
}

// UseExcept registers middleware executed for every action except those listed.
func (b *BaseController) UseExcept(mws []Middleware, actions ...string) {
	except := make(map[string]bool, len(actions))
	for _, a := range actions {
		except[a] = true
	}
	b.scoped = append(b.scoped, scopedMiddleware{mws: append([]Middleware(nil), mws...), except: except})
}

// Middleware returns the controller's unconditional middleware stack.
func (b *BaseController) Middleware() []Middleware {
	return append([]Middleware(nil), b.middlewares...)
}

// ActionMiddleware returns the full middleware stack applicable to action,
// preserving registration order (unconditional middleware first, then matching
// UseOnly/UseExcept rules).
func (b *BaseController) ActionMiddleware(action string) []Middleware {
	out := append([]Middleware(nil), b.middlewares...)
	for _, s := range b.scoped {
		if len(s.only) > 0 && !s.only[action] {
			continue
		}
		if len(s.except) > 0 && s.except[action] {
			continue
		}
		out = append(out, s.mws...)
	}
	return out
}

// WrapAction wraps h with the controller's middleware stack for action.
func (b *BaseController) WrapAction(action string, h HandlerFunc) HandlerFunc {
	return applyChain(b.ActionMiddleware(action), h)
}

// SetViewRenderer attaches a view rendering function used by View and Render.
func (b *BaseController) SetViewRenderer(fn func(name string, data any) (string, error)) {
	b.viewRenderer = fn
}

// View renders a named view with data into a 200 HTML Response.
func (b *BaseController) View(name string, data any) (*Response, error) {
	if b.viewRenderer == nil {
		return nil, BadRequest("view renderer is not configured")
	}
	html, err := b.viewRenderer(name, data)
	if err != nil {
		return nil, err
	}
	return Respond().HTML(html), nil
}

// Render renders a named view with data directly to w, writing an HTTP error response on failure.
func (b *BaseController) Render(w http.ResponseWriter, name string, data any) {
	res, err := b.View(name, data)
	if err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}
	res.Write(w)
}

// HTML returns a 200 HTML response helper.
func (b *BaseController) HTML(html string) *Response { return Respond().HTML(html) }

// Redirect returns an HTTP redirect response (default 302).
func (b *BaseController) Redirect(url string, code ...int) *Response {
	return Respond().Redirect(url, code...)
}

// RedirectBack redirects to a safe Referer or fallback URL (default 302).
func (b *BaseController) RedirectBack(r *Request, fallback string, code ...int) *Response {
	return Back(r, fallback, code...)
}

// RedirectRoute redirects to a named route (default 302).
func (b *BaseController) RedirectRoute(r *Router, name string, params PathParams, code ...int) (*Response, error) {
	u, err := r.URL(name, params)
	if err != nil {
		return nil, err
	}
	return Respond().Redirect(u, code...), nil
}

// OK returns a 200 JSON response helper.
func (b *BaseController) OK(v any) *Response { return Respond().JSON(v) }

// Created returns a 201 JSON response.
func (b *BaseController) Created(v any) *Response { return Created(v) }

// Accepted returns a 202 JSON response.
func (b *BaseController) Accepted(v any) *Response { return Accepted(v) }

// NoContent returns a 204 response.
func (b *BaseController) NoContent() *Response { return NoContent() }

// Paginate returns a 200 paginated JSON response envelope.
func (b *BaseController) Paginate(items any, page, perPage, total int) *Response {
	return Paginated(items, page, perPage, total)
}

// Download returns an attachment file download response.
func (b *BaseController) Download(filename, contentType string, data []byte) *Response {
	return DownloadResponse(filename, contentType, data)
}

// File returns an inline file response.
func (b *BaseController) File(filename, contentType string, data []byte) *Response {
	return FileResponse(filename, contentType, data)
}

// Flash stores a one-time flash message in the active session.
func (b *BaseController) Flash(r *Request, key, value string) {
	if r == nil {
		return
	}
	if sess := SessionFrom(r.Context()); sess != nil {
		sess.Set(flashKeyPrefix+key, value)
	}
}

// GetFlash reads and removes a one-time flash message from the active session.
func (b *BaseController) GetFlash(r *Request, key string) (string, bool) {
	if r == nil {
		return "", false
	}
	sess := SessionFrom(r.Context())
	if sess == nil {
		return "", false
	}
	v, ok := sess.Get(flashKeyPrefix + key)
	if !ok {
		return "", false
	}
	sess.Delete(flashKeyPrefix + key)
	s, ok := v.(string)
	return s, ok
}

// Validate wraps Request.Validate for controller helpers.
func (b *BaseController) Validate(r *Request, dst any) error { return r.Validate(dst) }

// Abort returns an HTTPError for the given HTTP status and message.
func (b *BaseController) Abort(status int, msg string) error {
	if msg == "" {
		msg = http.StatusText(status)
	}
	return &HTTPError{Status: status, Code: http.StatusText(status), Message: msg}
}

// AbortIf returns an HTTPError when condition is true.
func (b *BaseController) AbortIf(cond bool, status int, msg string) error {
	if !cond {
		return nil
	}
	return b.Abort(status, msg)
}

// AbortUnless returns an HTTPError when condition is false.
func (b *BaseController) AbortUnless(cond bool, status int, msg string) error {
	if cond {
		return nil
	}
	return b.Abort(status, msg)
}

// BadRequest returns a 400 error helper.
func (b *BaseController) BadRequest(msg string) error { return BadRequest(msg) }

// Unauthorized returns a 401 error helper.
func (b *BaseController) Unauthorized(msg string) error {
	return &HTTPError{Status: http.StatusUnauthorized, Code: "unauthorized", Message: msg}
}

// Forbidden returns a 403 error helper.
func (b *BaseController) Forbidden(msg string) error { return Forbidden(msg) }

// NotFoundErr returns a 404 error helper.
func (b *BaseController) NotFoundErr(msg string) error { return NotFound(msg) }

// Conflict returns a 409 error helper.
func (b *BaseController) Conflict(msg string) error { return Conflict(msg) }

// Unprocessable returns a 422 validation error helper with optional details.
func (b *BaseController) Unprocessable(msg string, details any) error {
	return &HTTPError{
		Status:  http.StatusUnprocessableEntity,
		Code:    "unprocessable_entity",
		Message: msg,
		Details: details,
	}
}

// TooManyRequests returns a 429 error helper.
func (b *BaseController) TooManyRequests(msg string) error { return TooManyRequests(msg) }
