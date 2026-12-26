package app

import (
	"context"
	"io/fs"
	"net/http"
	"os"

	"pkg.krewire.com/go/app/ui"
	web "pkg.krewire.com/go/web/server"
)

// WithMigrations configures embedded SQL migrations to run automatically on Boot.
func (a *Application) WithMigrations(fsys fs.FS) *Application {
	a.migrations = fsys
	return a
}

// WithViews configures the root filesystem used to resolve .kiw views by name
// (for example, "tasks/index" resolves to "tasks/index.kiw").
func (a *Application) WithViews(fsys fs.FS) *Application {
	a.views = fsys
	if fsys != nil {
		a.viewEngine = ui.NewViewEngine(fsys)
		a.viewRenderer = a.viewEngine.Render
		if a.renderers == nil {
			a.renderers = ui.NewRendererRegistry()
		}
		ui.RegisterDefaultEngines(a.renderers, fsys)
		a.attachConfiguredSSR()
		a.container.Bind("views", fsys)
		a.container.Bind("view_renderer", a.viewRenderer)
		a.container.Bind("renderers", a.renderers)
	}
	return a
}

// Renderers returns the frontend-agnostic RendererRegistry.
func (a *Application) Renderers() *ui.RendererRegistry {
	return a.renderers
}

// UseRenderer registers one or more frontend-agnostic view Renderer adapters.
func (a *Application) UseRenderer(renderers ...ui.Renderer) *Application {
	if a.renderers == nil {
		a.renderers = ui.NewRendererRegistry()
	}
	for _, r := range renderers {
		if r != nil {
			a.renderers.Register(r)
		}
	}
	a.container.Bind("renderers", a.renderers)
	return a
}

// RenderViewResult renders a frontend-agnostic View via the active
// RendererRegistry or viewRenderer fallback.
func (a *Application) RenderViewResult(ctx context.Context, view ui.View) (ui.RenderResult, error) {
	if view.Engine == "" && a.viewRenderer != nil {
		// Honor custom viewRenderer hook when no explicit engine override is requested
		if a.renderers == nil {
			html, err := a.viewRenderer(view.Name, view.Data)
			return ui.RenderResult{HTML: html, ContentType: "text/html; charset=utf-8", State: view.Data, Refresh: view.Refresh, Fragment: view.Fragment}, err
		}
	}
	if a.renderers != nil {
		engine := view.Engine
		if engine == "" {
			engine = ui.DetectEngine(view.Name)
		}
		if _, ok := a.renderers.Resolve(engine); ok {
			return a.renderers.Render(ctx, view)
		}
	}
	html, err := a.View(view.Name, view.Data)
	if err != nil {
		return ui.RenderResult{}, err
	}
	return ui.RenderResult{
		HTML:        html,
		ContentType: "text/html; charset=utf-8",
		State:       view.Data,
		Refresh:     view.Refresh,
		Fragment:    view.Fragment,
	}, nil
}

// WithViewsDir configures the root directory used to resolve .kiw views by name.
func (a *Application) WithViewsDir(dir string) *Application {
	return a.WithViews(os.DirFS(dir))
}

// SetViewRenderer overrides the function used by View and wired controllers.
func (a *Application) SetViewRenderer(fn func(name string, data any) (string, error)) *Application {
	a.viewRenderer = fn
	if fn != nil {
		a.container.Bind("view_renderer", fn)
	}
	return a
}

// Views returns the root views filesystem configured on the application.
func (a *Application) Views() fs.FS { return a.views }

// View renders a named view from the configured views root using data.
func (a *Application) View(name string, data any) (string, error) {
	if a.viewRenderer != nil {
		return a.viewRenderer(name, data)
	}
	if a.viewEngine != nil {
		return a.viewEngine.Render(name, data)
	}
	return ui.NewViewEngine(a.views).Render(name, data)
}

// RenderView renders a named view, automatically injects the CSRF token from
// the request context into any POST <form> lacking one, and writes the HTML
// response.
func (a *Application) RenderView(w http.ResponseWriter, r *http.Request, name string, data any) error {
	html, err := a.View(name, data)
	if err != nil {
		return err
	}
	if r != nil {
		html = ui.InjectCSRF(html, web.CSRFFrom(r.Context()))
	}
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.WriteHeader(http.StatusOK)
	_, err = w.Write([]byte(html))
	return err
}
