// Package app provides the application runtime built on Krewire Libraries.
//
// It manages configuration, the DI container, two-phase service providers,
// AppPhase lifecycle transitions, routing, multi-engine views, observability
// probes, and graceful shutdown.
package app

import (
	"context"
	"io/fs"
	"log/slog"
	"os"
	"sync"
	"sync/atomic"

	"pkg.krewire.com/go/app/config"
	"pkg.krewire.com/go/app/data"
	kernel "pkg.krewire.com/go/app/http"
	"pkg.krewire.com/go/app/infra"
	appkernel "pkg.krewire.com/go/app/kernel"
	"pkg.krewire.com/go/app/mail"
	appsec "pkg.krewire.com/go/app/security"
	appterm "pkg.krewire.com/go/app/term"
	"pkg.krewire.com/go/app/view"
	"pkg.krewire.com/go/app/worker"
	corelog "pkg.krewire.com/go/core/log"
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
	termKernel       *appterm.Kernel
	platformKernel   PlatformKernel
	activeRunner     appkernel.Runner
	cache            data.Cache
	db               *orm.DB
	migrations       fs.FS
	views            fs.FS
	viewEngine       *view.ViewEngine
	viewRenderer     func(name string, data any) (string, error)
	renderers        *view.RendererRegistry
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
	phase            atomic.Value
	phaseMu          sync.RWMutex
	onPhaseChange    []func(prev, next AppPhase)
	mu               sync.RWMutex
	booted           bool
	license          license.Posture
}

// New creates a Krewire Application with normalized configuration, structured
// logging, a DI container, an event bus, an authorization gate, multi-engine
// view renderers, and an HTTP kernel.
func New(cfg Config) *Application {
	cfg = cfg.Normalize()
	logger := buildAppLogger(cfg)
	stdLog := corelog.New(logger)
	cont := appkernel.New(appkernel.WithLogger(logger))
	memCache := data.NewMemoryCache()
	eventBus := event.NewBus()
	authGate := appsec.NewGate()
	rendererReg := view.NewRendererRegistry()
	view.RegisterDefaultEngines(rendererReg, nil)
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
	a.phase.Store(PhaseCreated)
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
	a.attachConfiguredSSR()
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
