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
	"pkg.krewire.com/go/app/ui"
	"pkg.krewire.com/go/app/worker"
	"pkg.krewire.com/go/core/env"
	orm "pkg.krewire.com/go/data"
	observe "pkg.krewire.com/go/observability/telemetry"
	"pkg.krewire.com/go/security/license"
	"pkg.krewire.com/go/web/router"
)

// Config configures a Krewire application.
type Config = config.Config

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

// License returns the offline-evaluated license posture of this application.
func (a *Application) License() license.Posture {
	a.mu.RLock()
	defer a.mu.RUnlock()
	return a.license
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
