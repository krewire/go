package app

import (
	"context"
	"errors"
	"net/http"

	apphttp "pkg.krewire.com/go/app/http"
	appview "pkg.krewire.com/go/app/view"
	"pkg.krewire.com/go/web/router"
	web "pkg.krewire.com/go/web/server"
)

// Controller defines the HTTP adapter contract mounted onto a Router.
type Controller interface {
	Register(r *router.Router)
}

// BaseController provides standard application-adapter helpers for HTTP
// controllers: DTO binding & validation, action execution, authorization gate
// checks, event dispatching, view rendering, and application-level error mapping.
type BaseController struct {
	app *Application
}

// Attach wires the owning Application onto the BaseController.
func (c *BaseController) Attach(a *Application) {
	c.app = a
}

// App returns the attached *Application, if any.
func (c *BaseController) App() *Application {
	return c.app
}

// Handle adapts a typed Handler into a router.HandlerFunc backed by the
// application's ErrorHandler.
func (c *BaseController) Handle(h Handler) router.HandlerFunc {
	var errH ErrorHandler
	if c != nil && c.app != nil {
		errH = c.app.ErrorHandler()
	}
	return apphttp.Adapt(h, errH)
}

// BindAndValidate decodes JSON from req into dto and validates tags plus any
// custom Validate() error.
func (c *BaseController) BindAndValidate(req *Request, dto any) error {
	if req == nil {
		return BadRequest("request is required", nil)
	}
	return req.BindAndValidate(dto)
}

// DispatchEvent publishes one or more domain events through the application's
// EventDispatcher.
func (c *BaseController) DispatchEvent(ctx context.Context, events ...Event) error {
	if c == nil || c.app == nil {
		return nil
	}
	return c.app.DispatchEvent(ctx, events...)
}

// Authorize evaluates action on resource for subject using the application's
// authorization Gate, returning a 403 AppError when denied.
func (c *BaseController) Authorize(ctx context.Context, subject any, action string, resource any) error {
	if c == nil || c.app == nil || c.app.gate == nil {
		return Forbidden("authorization gate is not configured", ErrForbidden)
	}
	if err := c.app.gate.Authorize(ctx, subject, action, resource); err != nil {
		if errors.Is(err, ErrForbidden) {
			return Forbidden(err.Error(), err)
		}
		return err
	}
	return nil
}

// View renders a named view with CSRF protection and writes an HTML response.
func (c *BaseController) View(res *Response, req *Request, name string, data any) error {
	return c.Render(res, req, NewView(name, data))
}

// Render renders a frontend-agnostic View through the application's
// RendererRegistry (or ViewEngine fallback) and writes the HTTP response.
func (c *BaseController) Render(res *Response, req *Request, view View) error {
	if c == nil || c.app == nil {
		return InternalError("controller is not attached to an application", nil)
	}
	if res == nil || res.Raw() == nil {
		return InternalError("response writer is required", nil)
	}
	var rawReq *http.Request
	if req != nil {
		rawReq = req.Raw()
	}
	ctx := context.Background()
	if req != nil {
		ctx = req.Context()
	}

	result, err := c.app.RenderViewResult(ctx, view)
	if err != nil {
		return err
	}
	for k, v := range result.Headers {
		res.Header(k, v)
	}
	html := result.HTML
	if rawReq != nil && (result.ContentType == "" || result.ContentType == "text/html; charset=utf-8") {
		html = appview.InjectCSRF(html, web.CSRFFrom(rawReq.Context()))
	}
	if result.ContentType == "application/json" || (html == "" && result.State != nil) {
		return res.JSON(http.StatusOK, result.State)
	}
	return res.HTML(http.StatusOK, html)
}

// Fail translates an application or domain error into an HTTP response through
// the application's ErrorHandler or Problem Details formatter.
func (c *BaseController) Fail(res *Response, req *Request, err error) {
	if err == nil || res == nil || res.Raw() == nil {
		return
	}
	var rawReq *http.Request
	if req != nil {
		rawReq = req.Raw()
	}
	var appErr *AppError
	if errors.As(err, &appErr) && appErr.Status < 500 {
		_ = res.Problem(appErr.Status, appErr.Title, appErr.Detail, appErr.Fields)
		return
	}
	if errors.Is(err, ErrForbidden) {
		_ = res.Problem(http.StatusForbidden, "Forbidden", err.Error())
		return
	}
	if c != nil && c.app != nil {
		status := http.StatusInternalServerError
		if appErr != nil && appErr.Status >= 400 {
			status = appErr.Status
		}
		c.app.HandleError(res.Raw(), rawReq, status, err)
		return
	}
	_ = res.Problem(http.StatusInternalServerError, "Internal Server Error", err.Error())
}
