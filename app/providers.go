package app

import (
	"context"

	"pkg.krewire.com/go/app/data"
	"pkg.krewire.com/go/web/router"
)

// Module defines a modular unit with registration, boot, and graceful shutdown hooks.
type Module interface {
	Name() string
	Register(app *Application) error
	Boot(ctx context.Context, app *Application) error
	Shutdown(ctx context.Context) error
}

// Provider registers services, routes, or bindings into the Application container.
type Provider interface {
	Name() string
	Register(app *Application) error
}

// BootableProvider is an optional extension of Provider that runs a second phase
// after all modules and providers have completed Register.
type BootableProvider interface {
	Provider
	Boot(ctx context.Context, app *Application) error
}

// ProviderFunc adapts a function to a Provider.
//
// Deprecated: Use AppProvider (implementing Register, Boot, and Routes) instead.
type ProviderFunc struct {
	ProviderName string
	Fn           func(app *Application) error
}

func (p ProviderFunc) Name() string                    { return p.ProviderName }
func (p ProviderFunc) Register(app *Application) error { return p.Fn(app) }

// AppProvider is a composable BootableProvider for application-level service
// registration, global middleware, lifecycle hooks, plugins, and route mounting.
type AppProvider struct {
	ProviderName string
	OnRegister   func(app *Application) error
	OnBoot       func(ctx context.Context, app *Application) error
	Middlewares  []router.Middleware
	Hooks        []Hook
	Plugins      []Plugin
	Routes       []func(r *router.Router)
}

// Name returns the provider's identifier (defaults to "app").
func (p AppProvider) Name() string {
	if p.ProviderName != "" {
		return p.ProviderName
	}
	return "app"
}

// Register runs OnRegister (if set), attaches plugins and lifecycle hooks, and
// mounts any configured route registrars.
func (p AppProvider) Register(app *Application) error {
	if len(p.Plugins) > 0 {
		app.UsePlugin(p.Plugins...)
	}
	for _, h := range p.Hooks {
		if h.OnStart != nil {
			app.OnStart(h.OnStart)
		}
		if h.OnStop != nil {
			app.OnStop(h.OnStop)
		}
	}
	if p.OnRegister != nil {
		if err := p.OnRegister(app); err != nil {
			return err
		}
	}
	if len(p.Middlewares) > 0 {
		app.UseMiddleware(p.Middlewares...)
	}
	if len(p.Routes) > 0 {
		app.RegisterRoutes(p.Routes...)
	}
	return nil
}

// Boot runs OnBoot (if set) after all providers have completed Register.
func (p AppProvider) Boot(ctx context.Context, app *Application) error {
	if p.OnBoot != nil {
		return p.OnBoot(ctx, app)
	}
	return nil
}

// RegisterRoutes mounts modular route registrars (e.g. routes.Web, routes.API,
// routes.MCP) onto the Application's HTTP router.
func (a *Application) RegisterRoutes(registrars ...func(r *router.Router)) *Application {
	r := a.Router()
	for _, reg := range registrars {
		if reg != nil {
			reg(r)
		}
	}
	return a
}

// Cache returns the configured swappable cache port (pkg.krewire.com/go/data/cache).
func (a *Application) Cache() data.Cache { return a.cache }

// UseCache swaps the active cache driver at runtime without vendor lock-in.
func (a *Application) UseCache(c data.Cache) *Application {
	if c != nil {
		a.cache = c
		a.container.Bind("cache", c)
	}
	return a
}

// RegisterModule attaches a full lifecycle Module to the application.
func (a *Application) RegisterModule(modules ...Module) *Application {
	a.modules = append(a.modules, modules...)
	return a
}

// Use registers one or more service Providers into the application container.
func (a *Application) Use(providers ...Provider) *Application {
	a.providers = append(a.providers, providers...)
	return a
}

// Bind stores a named service instance in the DI container.
func (a *Application) Bind(key string, instance any) {
	a.container.Bind(key, instance)
}

// Resolve retrieves a named service instance from the DI container.
func (a *Application) Resolve(key string) (any, bool) {
	return a.container.Resolve(key)
}

// Route registers HTTP routes using the underlying Krewire router.
//
// Deprecated: Organize endpoints in routes/{web,api,mcp}.go and mount them via
// (*Application).RegisterRoutes(...) or AppProvider.Routes instead.
func (a *Application) Route(fn func(r *router.Router)) *Application {
	if fn != nil {
		fn(a.kernel.Router)
	}
	return a
}

// RegisterController mounts a controller's routes under prefix and wires the
// application instance and view renderer when supported by the controller.
func (a *Application) RegisterController(prefix string, ctrl interface{ Register(*router.Router) }) *Application {
	if ctrl == nil {
		return a
	}
	if att, ok := ctrl.(interface{ Attach(*Application) }); ok {
		att.Attach(a)
	}
	if vc, ok := ctrl.(interface {
		SetViewRenderer(func(name string, data any) (string, error))
	}); ok {
		vc.SetViewRenderer(a.View)
	}
	if prefix == "" || prefix == "/" {
		ctrl.Register(a.kernel.Router)
		return a
	}
	ctrl.Register(a.kernel.Router.Group(prefix))
	return a
}

// OnStart registers a lifecycle hook executed during Boot/Run.
func (a *Application) OnStart(fn func(context.Context) error) *Application {
	a.onStart = append(a.onStart, fn)
	return a
}

// OnStop registers a graceful shutdown hook.
func (a *Application) OnStop(fn func(context.Context) error) *Application {
	a.onStop = append(a.onStop, fn)
	return a
}
