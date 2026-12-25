// Package app provides the application runtime built on Krewire Libraries.
//
// It manages configuration, the DI container, two-phase service providers,
// modular lifecycle hooks, routing, views, observability probes, and graceful
// shutdown.
package app

import (
	"context"
	"io/fs"
	"log/slog"
	"net/http"
	"os"
	"os/signal"
	"sync"
	"syscall"

	"pkg.krewire.com/go/core/env"
	"pkg.krewire.com/go/security/license"

	"pkg.krewire.com/go/app/config"
	"pkg.krewire.com/go/app/data"
	kernel "pkg.krewire.com/go/app/http"
	"pkg.krewire.com/go/app/infra"
	appkernel "pkg.krewire.com/go/app/kernel"
	"pkg.krewire.com/go/app/mail"
	"pkg.krewire.com/go/app/ui"
	"pkg.krewire.com/go/app/worker"
	orm "pkg.krewire.com/go/data"
	observe "pkg.krewire.com/go/observability/telemetry"
	"pkg.krewire.com/go/web/router"
	web "pkg.krewire.com/go/web/server"
)

// Config configures a Krewire application.
type Config = config.Config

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
// registration, route mounting, and startup boot hooks.
type AppProvider struct {
	ProviderName string
	OnRegister   func(app *Application) error
	OnBoot       func(ctx context.Context, app *Application) error
	Routes       []func(r *router.Router)
}

// Name returns the provider's identifier (defaults to "app").
func (p AppProvider) Name() string {
	if p.ProviderName != "" {
		return p.ProviderName
	}
	return "app"
}

// Register runs OnRegister (if set) and mounts any configured route registrars.
func (p AppProvider) Register(app *Application) error {
	if p.OnRegister != nil {
		if err := p.OnRegister(app); err != nil {
			return err
		}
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

// Application is the runtime container for a Krewire app.
type Application struct {
	cfg          config.Config
	logger       *slog.Logger
	container    *appkernel.Container
	kernel       *kernel.Kernel
	cache        data.Cache
	db           *orm.DB
	migrations   fs.FS
	views        fs.FS
	viewEngine   *ui.ViewEngine
	viewRenderer func(name string, data any) (string, error)
	storage      data.Storage
	mailer       mail.Mailer
	workers      *worker.Manager
	infraReg     *infra.Registry
	modules      []Module
	providers    []Provider
	onStart      []func(context.Context) error
	onStop       []func(context.Context) error
	mu           sync.RWMutex
	booted       bool
	license      license.Posture
}

// New creates a Krewire Application with normalized configuration, structured
// logging, a DI container, and an HTTP kernel.
func New(cfg Config) *Application {
	cfg = cfg.Normalize()
	logger := buildAppLogger(cfg)
	cont := appkernel.New(appkernel.WithLogger(logger))
	memCache := data.NewMemoryCache()
	k := kernel.NewKernel(kernel.Options{
		AppName:       cfg.Name,
		Environment:   cfg.Environment,
		HealthPath:    cfg.HealthPath,
		ReadyPath:     cfg.ReadyPath,
		MetricsPath:   cfg.MetricsPath,
		CORSOrigins:   cfg.CORSOrigins,
		Debug:         cfg.Debug,
		LogDir:        cfg.LogDir,
		PersistErrors: cfg.PersistErrorFiles(),
		DisableCSRF:   cfg.DisableCSRF,
		Logger:        logger,
	})

	a := &Application{
		cfg:       cfg,
		logger:    logger,
		container: cont,
		kernel:    k,
		cache:     memCache,
		mailer:    mail.NewMemory(),
		workers:   worker.NewManager(logger),
		infraReg:  infra.NewRegistry(),
	}
	cont.Bind("config", cfg)
	cont.Bind("logger", logger)
	cont.Bind("log_dir", cfg.LogDir)
	cont.Bind("error_handler", k.ErrorHandler())
	cont.Bind("cache", memCache)
	cont.Bind("mailer", a.mailer)
	a.Use(LoggingServiceProvider{})
	for _, dir := range []string{"views", "web/views", "resources/views"} {
		if info, err := os.Stat(dir); err == nil && info.IsDir() {
			a.WithViewsDir(dir)
			break
		}
	}
	return a
}

// Config returns the normalized application configuration.
func (a *Application) Config() Config { return a.cfg }

// Logger returns the structured slog.Logger.
func (a *Application) Logger() *slog.Logger { return a.logger }

// Container returns the application DI container.
func (a *Application) Container() *appkernel.Container { return a.container }

// Router returns the HTTP router backed by pkg.krewire.com/go/web/router.
func (a *Application) Router() *router.Router { return a.kernel.Router }

// Health returns the observability health registry.
func (a *Application) Health() *observe.Health { return a.kernel.Health }

// Metrics returns the observability metrics registry.
func (a *Application) Metrics() *observe.Registry { return a.kernel.Metrics }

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
		a.container.Bind("views", fsys)
		a.container.Bind("view_renderer", a.viewRenderer)
	}
	return a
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
// application view renderer when the controller supports SetViewRenderer.
func (a *Application) RegisterController(prefix string, ctrl interface{ Register(*router.Router) }) *Application {
	if ctrl == nil {
		return a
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

// Boot initializes all registered modules, providers, and start hooks once.
func (a *Application) Boot(ctx context.Context) error {
	a.mu.Lock()
	defer a.mu.Unlock()
	if a.booted {
		return nil
	}
	a.license = license.EvaluateFromEnv()
	a.container.Bind("license", a.license)
	a.logger.Info("license posture", "licensed", a.license.Licensed, "official", a.license.Official, "tier", a.license.Tier, "advanced_security", a.license.AdvancedSecurity)
	if a.db == nil && a.cfg.DatabaseURL != "" {
		db, err := data.OpenDatabase(a.cfg.DatabaseURL)
		if err != nil {
			return err
		}
		a.db = db
		a.container.Bind("db", db)
	}
	if a.db != nil && a.migrations != nil {
		if err := data.MigrateFS(ctx, a.db, a.migrations); err != nil {
			return err
		}
	}
	for _, m := range a.modules {
		if err := m.Register(a); err != nil {
			return err
		}
	}
	for _, p := range a.providers {
		if err := p.Register(a); err != nil {
			return err
		}
	}
	for _, m := range a.modules {
		if err := m.Boot(ctx, a); err != nil {
			return err
		}
	}
	for _, p := range a.providers {
		if bp, ok := p.(BootableProvider); ok {
			if err := bp.Boot(ctx, a); err != nil {
				return err
			}
		}
	}
	for _, fn := range a.onStart {
		if err := fn(ctx); err != nil {
			return err
		}
	}
	a.workers.Start(ctx)
	a.kernel.Health.MarkStarted()
	a.booted = true
	return nil
}

// License returns the offline-evaluated license posture of this application.
// Unlicensed applications run normally on license.TierFree.
func (a *Application) License() license.Posture {
	a.mu.RLock()
	defer a.mu.RUnlock()
	return a.license
}

// Shutdown runs all registered stop hooks, drains workers, and shuts down modules in reverse order.
func (a *Application) Shutdown(ctx context.Context) error {
	a.kernel.Health.MarkDraining()
	a.workers.Stop()
	for i := len(a.onStop) - 1; i >= 0; i-- {
		if err := a.onStop[i](ctx); err != nil {
			return err
		}
	}
	for i := len(a.modules) - 1; i >= 0; i-- {
		if err := a.modules[i].Shutdown(ctx); err != nil {
			return err
		}
	}
	if a.cache != nil {
		_ = a.cache.Close()
	}
	if a.db != nil {
		_ = a.db.Close()
	}
	return nil
}

// ServeHTTP implements http.Handler.
func (a *Application) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	a.kernel.Router.ServeHTTP(w, r)
}

// Run boots the application, listens for OS signals if ctx has none, and serves
// hardened HTTP until canceled.
func (a *Application) Run(ctx context.Context) error {
	if _, err := env.RequireAppKey(); err != nil {
		return err
	}
	if ctx == nil {
		var stop context.CancelFunc
		ctx, stop = signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
		defer stop()
	}
	if err := a.Boot(ctx); err != nil {
		a.ReportError(ctx, "application boot failed", err)
		return err
	}
	srv := a.kernel.NewServer(a.cfg.Addr)
	errCh := make(chan error, 1)
	go func() {
		if err := srv.ListenAndServe(); err != nil && err != http.ErrServerClosed {
			errCh <- err
		}
		close(errCh)
	}()

	select {
	case <-ctx.Done():
		shutCtx, cancel := context.WithTimeout(context.Background(), a.cfg.ShutdownTimeout)
		defer cancel()
		_ = srv.Shutdown(shutCtx)
		if err := a.Shutdown(shutCtx); err != nil {
			a.ReportError(shutCtx, "application shutdown failed", err)
			return err
		}
		return nil
	case err := <-errCh:
		a.ReportError(ctx, "http server failed", err, "addr", a.cfg.Addr)
		return err
	}
}
