package krewire

import (
	"context"

	"pkg.krewire.com/go/app/data"
	"pkg.krewire.com/go/app/infra"
	fwmail "pkg.krewire.com/go/app/mail"
	fwtui "pkg.krewire.com/go/app/tui"
	"pkg.krewire.com/go/app/worker"
	"pkg.krewire.com/go/data/orm"
	tuicore "pkg.krewire.com/go/tui/core"
)

// DB returns the active ORM database handle, if configured.
func (a *Application) DB() *orm.DB { return a.db }

// UseDB attaches an ORM database handle and registers it in the DI container.
func (a *Application) UseDB(db *orm.DB) *Application {
	if db != nil {
		a.db = db
		a.container.Bind("db", db)
	}
	return a
}

// Storage returns the active object storage port, if configured.
func (a *Application) Storage() data.Storage { return a.storage }

// UseStorage attaches a swappable object storage port without vendor lock-in.
func (a *Application) UseStorage(s data.Storage) *Application {
	if s != nil {
		a.storage = s
		a.container.Bind("storage", s)
	}
	return a
}

// Mailer returns the active mailer port (defaults to in-memory driver).
func (a *Application) Mailer() fwmail.Mailer { return a.mailer }

// UseMailer swaps the active mailer driver (memory, SMTP, Resend, Postmark, SendGrid).
func (a *Application) UseMailer(m fwmail.Mailer) *Application {
	if m != nil {
		a.mailer = m
		a.container.Bind("mailer", m)
	}
	return a
}

// AddWorker registers a supervised background worker on the application.
// Workers start automatically during Boot/Run and drain gracefully during Shutdown.
func (a *Application) AddWorker(name string, fn worker.TaskFunc) *Application {
	a.workers.Add(name, fn)
	return a
}

// Proxy mounts a reverse-proxy gateway capability under prefix targeting targetURL.
func (a *Application) Proxy(prefix, targetURL string) error {
	return a.kernel.Proxy(prefix, targetURL)
}

// Infra returns the composable infrastructure resource registry.
func (a *Application) Infra() *infra.Registry {
	return a.infraReg
}

// DeclareInfra registers an infrastructure resource and optional readiness probe.
func (a *Application) DeclareInfra(res infra.Resource, check func(context.Context) error) *Application {
	a.infraReg.Declare(res)
	if check != nil {
		infra.AddReadinessCheck(a.kernel.Health, res.Name, check)
	}
	return a
}

// NewCLI constructs a composable Krewire TUI CLI application.
func (a *Application) NewCLI(summary string) *tuicore.App {
	return fwtui.NewCLI(a.cfg.Name, "0.1.0", summary)
}

// RunCLI executes a Krewire TUI CLI application with args and returns its exit code.
func (a *Application) RunCLI(cliApp *tuicore.App, args []string) int {
	return fwtui.RunCLI(cliApp, args)
}
