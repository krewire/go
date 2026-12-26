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

	"pkg.krewire.com/go/app/config"
	"pkg.krewire.com/go/app/data"
	kernel "pkg.krewire.com/go/app/http"
	"pkg.krewire.com/go/app/infra"
	appkernel "pkg.krewire.com/go/app/kernel"
	"pkg.krewire.com/go/app/mail"
	appsec "pkg.krewire.com/go/app/security"
	"pkg.krewire.com/go/app/ui"
	"pkg.krewire.com/go/app/worker"
	"pkg.krewire.com/go/core/env"
	corelog "pkg.krewire.com/go/core/log"
	"pkg.krewire.com/go/core/service"
	orm "pkg.krewire.com/go/data"
	"pkg.krewire.com/go/messaging/event"
	observe "pkg.krewire.com/go/observability/telemetry"
	"pkg.krewire.com/go/security/license"
	"pkg.krewire.com/go/web/router"
)

// Config configures a Krewire application.
type Config = config.Config

// Application is the runtime container and composition root for a Krewire app.
type Application struct {
	cfg              config.Config
	logger           *slog.Logger
	log              corelog.Log
	container        *appkernel.Container
	kernel           *kernel.Kernel
	cache            data.Cache
	db               *orm.DB
	migrations       fs.FS
	views            fs.FS
	viewEngine       *ui.ViewEngine
	viewRenderer     func(name string, data any) (string, error)
	renderers        *ui.RendererRegistry
	storage          data.Storage
	mailer           mail.Mailer
	events           event.EventBus
	gate             appsec.Gate
	workers          *worker.Manager
	infraReg         *infra.Registry
	modules          []Module
	providers        []Provider
	plugins          []Plugin
	onBeforeBoot     []func(context.Context) error
	onStart          []func(context.Context) error
	onReady          []func(context.Context) error
	onBeforeShutdown []func(context.Context) error
	onStop           []func(context.Context) error
	mu               sync.RWMutex
	booted           bool
	license          license.Posture
}

// New creates a Krewire Application with normalized configuration, structured
// logging, a DI container, an event bus, an authorization gate, a view
// renderer registry, and an HTTP kernel.
func New(cfg Config) *Application {
	cfg = cfg.Normalize()
	logger := buildAppLogger(cfg)
	stdLog := corelog.New(logger)
	cont := appkernel.New(appkernel.WithLogger(logger))
	memCache := data.NewMemoryCache()
	eventBus := event.NewBus()
	authGate := appsec.NewGate()
	rendererReg := ui.NewRendererRegistry()
	k := kernel.NewKernel(kernel.Options{
		AppName:              cfg.Name,
		Environment:          cfg.Environment,
		HealthPath:           cfg.HealthPath,
		ReadyPath:            cfg.ReadyPath,
		MetricsPath:          cfg.MetricsPath,
		CORSOrigins:          cfg.CORSOrigins,
		Debug:                cfg.Debug,
		LogDir:               cfg.LogDir,
		PersistErrors:        cfg.PersistErrorFiles(),
		DisableCSRF:          cfg.DisableCSRF,
		TrustedProxies:       cfg.TrustedProxies,
		EnableTrimStrings:    cfg.EnableTrimStrings,
		EnableMethodOverride: cfg.EnableMethodOverride,
		Logger:               logger,
	})

	a := &Application{
		cfg:       cfg,
		logger:    logger,
		log:       stdLog,
		container: cont,
		kernel:    k,
		cache:     memCache,
		renderers: rendererReg,
		mailer:    mail.NewMemory(),
		events:    eventBus,
		gate:      authGate,
		workers:   worker.NewManager(logger),
		infraReg:  infra.NewRegistry(),
	}
	cont.Bind("config", cfg)
	cont.Bind("logger", logger)
	cont.Bind("log", stdLog)
	cont.Bind("log_dir", cfg.LogDir)
	cont.Bind("error_handler", k.ErrorHandler())
	cont.Bind("cache", memCache)
	cont.Bind("mailer", a.mailer)
	cont.Bind("events", eventBus)
	cont.Bind("event_dispatcher", event.EventDispatcher(eventBus))
	cont.Bind("gate", authGate)
	cont.Bind("renderers", rendererReg)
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

// Log returns the unified Log contract logger.
func (a *Application) Log() corelog.Log { return a.log }

// Container returns the application DI container.
func (a *Application) Container() *appkernel.Container { return a.container }

// Kernel returns the HTTP runtime Kernel.
func (a *Application) Kernel() *kernel.Kernel { return a.kernel }

// Router returns the HTTP router backed by pkg.krewire.com/go/web/router.
func (a *Application) Router() *router.Router { return a.kernel.Router }

// UseMiddleware appends global HTTP middleware onto the Kernel router.
func (a *Application) UseMiddleware(mw ...router.Middleware) *Application {
	a.kernel.Use(mw...)
	return a
}

// Events returns the application EventBus.
func (a *Application) Events() event.EventBus { return a.events }

// UseEventBus replaces the active EventBus and updates DI container bindings.
func (a *Application) UseEventBus(bus event.EventBus) *Application {
	if bus != nil {
		a.events = bus
		a.container.Bind("events", bus)
		a.container.Bind("event_dispatcher", event.EventDispatcher(bus))
	}
	return a
}

// DispatchEvent publishes one or more domain events via the application EventBus.
func (a *Application) DispatchEvent(ctx context.Context, events ...event.Event) error {
	if a.events == nil {
		return nil
	}
	return a.events.Dispatch(ctx, events...)
}

// Gate returns the application authorization Policy Gate.
func (a *Application) Gate() appsec.Gate { return a.gate }

// UseGate replaces the active authorization Gate and updates the DI binding.
func (a *Application) UseGate(g appsec.Gate) *Application {
	if g != nil {
		a.gate = g
		a.container.Bind("gate", g)
	}
	return a
}

// OnBeforeBoot registers a lifecycle hook executed before module/provider registration.
func (a *Application) OnBeforeBoot(fn func(context.Context) error) *Application {
	if fn != nil {
		a.onBeforeBoot = append(a.onBeforeBoot, fn)
	}
	return a
}

// OnReady registers a lifecycle hook executed after boot and readiness marking.
func (a *Application) OnReady(fn func(context.Context) error) *Application {
	if fn != nil {
		a.onReady = append(a.onReady, fn)
	}
	return a
}

// OnBeforeShutdown registers a lifecycle hook executed before draining on shutdown.
func (a *Application) OnBeforeShutdown(fn func(context.Context) error) *Application {
	if fn != nil {
		a.onBeforeShutdown = append(a.onBeforeShutdown, fn)
	}
	return a
}

// Health returns the observability health registry.
func (a *Application) Health() *observe.Health { return a.kernel.Health }

// Metrics returns the observability metrics registry.
func (a *Application) Metrics() *observe.Registry { return a.kernel.Metrics }

// License returns the offline-evaluated license posture of this application.
func (a *Application) License() license.Posture {
	a.mu.RLock()
	defer a.mu.RUnlock()
	return a.license
}

// Boot initializes all registered modules, providers, plugins, and start hooks once.
func (a *Application) Boot(ctx context.Context) error {
	a.mu.Lock()
	defer a.mu.Unlock()
	if a.booted {
		return nil
	}
	for _, fn := range a.onBeforeBoot {
		if err := fn(ctx); err != nil {
			return err
		}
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
	for _, pl := range a.plugins {
		if err := pl.Register(a); err != nil {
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
	for _, pl := range a.plugins {
		if err := pl.Boot(ctx, a); err != nil {
			return err
		}
	}
	for _, fn := range a.onStart {
		if err := fn(ctx); err != nil {
			return err
		}
	}
	a.workers.Start(ctx)
	a.kernel.Health.MarkStarted()
	for _, fn := range a.onReady {
		if err := fn(ctx); err != nil {
			return err
		}
	}
	a.booted = true
	return nil
}

// Shutdown runs all registered stop hooks, drains workers, and shuts down
// plugins and modules in reverse order.
func (a *Application) Shutdown(ctx context.Context) error {
	for i := len(a.onBeforeShutdown) - 1; i >= 0; i-- {
		if err := a.onBeforeShutdown[i](ctx); err != nil {
			return err
		}
	}
	a.kernel.Health.MarkDraining()
	a.workers.Stop()
	for i := len(a.onStop) - 1; i >= 0; i-- {
		if err := a.onStop[i](ctx); err != nil {
			return err
		}
	}
	for i := len(a.plugins) - 1; i >= 0; i-- {
		if err := a.plugins[i].Shutdown(ctx); err != nil {
			return err
		}
	}
	for i := len(a.modules) - 1; i >= 0; i-- {
		if err := a.modules[i].Shutdown(ctx); err != nil {
			return err
		}
	}
	if a.events != nil {
		_ = a.events.Wait(ctx)
	}
	if a.cache != nil {
		_ = a.cache.Close()
	}
	if a.db != nil {
		_ = a.db.Close()
	}
	return nil
}

// DefaultHTTPRunner returns a Runner that serves the Kernel HTTP router until ctx cancels.
func (a *Application) DefaultHTTPRunner() appkernel.Runner {
	return appkernel.RunnerFunc(func(ctx context.Context, _ service.Registry) error {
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
			return nil
		case err := <-errCh:
			return err
		}
	})
}

// RunWith boots the application, executes runner, and performs graceful shutdown.
func (a *Application) RunWith(ctx context.Context, r appkernel.Runner) error {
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
	if r == nil {
		r = a.DefaultHTTPRunner()
	}
	runErr := r.Run(ctx, a.container)
	shutCtx, cancel := context.WithTimeout(context.Background(), a.cfg.ShutdownTimeout)
	defer cancel()
	if err := a.Shutdown(shutCtx); err != nil {
		a.ReportError(shutCtx, "application shutdown failed", err)
		if runErr == nil {
			return err
		}
	}
	if runErr != nil {
		a.ReportError(ctx, "application runner failed", runErr)
	}
	return runErr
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
