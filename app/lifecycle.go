package app

import (
	"context"
	"net/http"
	"os"
	"os/signal"
	"syscall"

	"pkg.krewire.com/go/app/data"
	appkernel "pkg.krewire.com/go/app/kernel"
	"pkg.krewire.com/go/core/env"
	"pkg.krewire.com/go/core/service"
	"pkg.krewire.com/go/security/license"
)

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

// Boot initializes all registered modules, providers, plugins, and start hooks
// once, transitioning deterministically through AppPhase stages.
func (a *Application) Boot(ctx context.Context) error {
	a.mu.Lock()
	defer a.mu.Unlock()
	if a.booted {
		return nil
	}

	a.setPhase(PhaseBeforeBoot)
	for _, fn := range a.onBeforeBoot {
		if err := fn(ctx); err != nil {
			return err
		}
	}

	a.license = license.EvaluateFromEnv()
	a.container.Bind("license", a.license)
	if a.Target() == TargetCLI {
		a.logger.Debug("license posture", "licensed", a.license.Licensed, "official", a.license.Official, "tier", a.license.Tier, "advanced_security", a.license.AdvancedSecurity)
	} else {
		a.logger.Info("license posture", "licensed", a.license.Licensed, "official", a.license.Official, "tier", a.license.Tier, "advanced_security", a.license.AdvancedSecurity)
	}

	a.setPhase(PhaseMigrating)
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

	a.setPhase(PhaseRegistering)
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

	a.setPhase(PhaseBooting)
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

	a.setPhase(PhaseStarting)
	for _, fn := range a.onStart {
		if err := fn(ctx); err != nil {
			return err
		}
	}
	a.workers.Start(ctx)
	a.kernel.Health.MarkStarted()

	a.setPhase(PhaseReady)
	for _, fn := range a.onReady {
		if err := fn(ctx); err != nil {
			return err
		}
	}
	a.booted = true
	return nil
}

// Shutdown drains traffic and stops workers, hooks, plugins, modules, and
// persistence pools in reverse registration order.
func (a *Application) Shutdown(ctx context.Context) error {
	a.setPhase(PhaseDraining)
	for i := len(a.onBeforeShutdown) - 1; i >= 0; i-- {
		if err := a.onBeforeShutdown[i](ctx); err != nil {
			return err
		}
	}
	a.kernel.Health.MarkDraining()

	a.setPhase(PhaseStopping)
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
	a.setPhase(PhaseStopped)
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
	if a.Target() == TargetWeb {
		if _, err := env.RequireAppKey(); err != nil {
			return err
		}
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

// Run boots the application, resolves the active platform Runner (Web HTTP,
// Terminal/CLI, Service/Worker, Desktop, Native, Mobile, IoT, or custom),
// listens for OS signals if ctx has none, and executes until completion.
func (a *Application) Run(ctx context.Context) error {
	return a.RunWith(ctx, a.Runner())
}
