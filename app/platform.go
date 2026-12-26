package app

import (
	"context"
	"fmt"
	"io"

	apphttp "pkg.krewire.com/go/app/http"
	appkernel "pkg.krewire.com/go/app/kernel"
	appterm "pkg.krewire.com/go/app/term"
	"pkg.krewire.com/go/core/service"
)

// PlatformTarget identifies the execution surface driven by an Application's
// active Runner. app.New() and the core runtime remain identical across targets;
// only the Runner changes.
type PlatformTarget string

const (
	TargetWeb     PlatformTarget = "web"
	TargetCLI     PlatformTarget = "cli"
	TargetService PlatformTarget = "service"
	TargetWorker  PlatformTarget = "worker"
	TargetDesktop PlatformTarget = "desktop"
	TargetNative  PlatformTarget = "native"
	TargetMobile  PlatformTarget = "mobile"
	TargetIoT     PlatformTarget = "iot"
	TargetCustom  PlatformTarget = "custom"
)

// PlatformKernel represents any platform transport/runtime kernel (HTTP, CLI/TUI,
// background service, desktop, native, mobile, IoT) pluggable into Application.
type PlatformKernel interface {
	Platform() PlatformTarget
	Name() string
	Runner() appkernel.Runner
}

// PlatformRunner pairs a PlatformTarget label with an executable Runner.
type PlatformRunner struct {
	Target     PlatformTarget
	RunnerName string
	RunFn      func(ctx context.Context, reg service.Registry) error
}

func (r PlatformRunner) Platform() PlatformTarget { return r.Target }
func (r PlatformRunner) Name() string             { return r.RunnerName }
func (r PlatformRunner) Runner() appkernel.Runner { return r }
func (r PlatformRunner) Run(ctx context.Context, reg service.Registry) error {
	if r.RunFn == nil {
		return nil
	}
	return r.RunFn(ctx, reg)
}

// RunnerFor builds a PlatformRunner for any target surface (web, cli, service,
// worker, desktop, native, mobile, iot, or custom).
func RunnerFor(target PlatformTarget, name string, fn func(ctx context.Context, reg service.Registry) error) PlatformRunner {
	return PlatformRunner{
		Target:     target,
		RunnerName: name,
		RunFn:      fn,
	}
}

type httpPlatformKernel struct {
	app *Application
}

func (h httpPlatformKernel) Platform() PlatformTarget { return TargetWeb }
func (h httpPlatformKernel) Name() string             { return "http" }
func (h httpPlatformKernel) Runner() appkernel.Runner { return h.app.DefaultHTTPRunner() }

type termPlatformKernel struct {
	kernel *appterm.Kernel
}

func (t termPlatformKernel) Platform() PlatformTarget { return TargetCLI }
func (t termPlatformKernel) Name() string             { return "term" }
func (t termPlatformKernel) Runner() appkernel.Runner { return t.kernel.NewRunner() }

// Target returns the resolved PlatformTarget for this application.
func (a *Application) Target() PlatformTarget {
	if a.platformKernel != nil && a.platformKernel.Platform() != "" {
		return a.platformKernel.Platform()
	}
	if a.cfg.Target != "" {
		return PlatformTarget(a.cfg.Target)
	}
	return TargetWeb
}

// UseRunner selects the active Runner executed by a.Run(ctx), keeping app.New()
// and the core container/lifecycle completely platform-agnostic.
func (a *Application) UseRunner(r appkernel.Runner) *Application {
	if r != nil {
		a.activeRunner = r
		if pk, ok := r.(PlatformKernel); ok {
			a.platformKernel = pk
		}
		a.container.Bind("runner", r)
	}
	return a
}

// UsePlatformKernel attaches a PlatformKernel (HTTP, Term/CLI, Desktop, Native,
// Mobile, IoT, or custom) as the active execution surface.
func (a *Application) UsePlatformKernel(pk PlatformKernel) *Application {
	if pk != nil {
		a.platformKernel = pk
		a.activeRunner = pk.Runner()
		a.container.Bind("platform_kernel", pk)
		a.container.Bind("runner", a.activeRunner)
	}
	return a
}

// PlatformKernel returns the currently selected PlatformKernel.
func (a *Application) PlatformKernel() PlatformKernel {
	if a.platformKernel != nil {
		return a.platformKernel
	}
	switch a.Target() {
	case TargetCLI:
		return termPlatformKernel{kernel: a.TermKernel()}
	default:
		return httpPlatformKernel{app: a}
	}
}

// TermKernel returns the terminal/CLI kernel (app/term -> view/tui).
func (a *Application) TermKernel() *appterm.Kernel {
	if a.termKernel == nil {
		a.termKernel = appterm.NewKernel(appterm.Options{
			AppName: a.cfg.Name,
			Logger:  a.logger,
			ViewRenderer: func(ctx context.Context, name string, data any) (string, error) {
				res, err := a.RenderViewResult(ctx, View{Name: name, Data: data})
				return res.HTML, err
			},
		})
		a.container.Bind("term_kernel", a.termKernel)
		a.container.Bind("term_router", a.termKernel.Router)
	}
	return a.termKernel
}

// TermRouter returns the terminal command router.
func (a *Application) TermRouter() *appterm.Router {
	return a.TermKernel().Router
}

// UseTermArgs configures CLI arguments for the terminal runner.
func (a *Application) UseTermArgs(args []string) *Application {
	a.TermKernel().Args = args
	return a
}

// UseTermIO configures stdin, stdout, and stderr streams for the terminal kernel.
func (a *Application) UseTermIO(in io.Reader, out, errOut io.Writer) *Application {
	tk := a.TermKernel()
	if in != nil {
		tk.In = in
	}
	if out != nil {
		tk.Out = out
	}
	if errOut != nil {
		tk.ErrOut = errOut
	}
	return a
}

// DefaultTermRunner returns a Runner executing the terminal/CLI kernel (app/term -> view/tui).
func (a *Application) DefaultTermRunner(args ...string) appkernel.Runner {
	return a.TermKernel().NewRunner(args...)
}

// DefaultServiceRunner returns a Runner that blocks until ctx cancels while
// background workers, event consumers, and lifecycle hooks remain active.
func (a *Application) DefaultServiceRunner() appkernel.Runner {
	return RunnerFor(TargetService, "service", func(ctx context.Context, _ service.Registry) error {
		<-ctx.Done()
		return nil
	})
}

// Runner resolves the active platform Runner configured on the application,
// falling back to the default Runner matching Config.Target.
func (a *Application) Runner() appkernel.Runner {
	if a.activeRunner != nil {
		return a.activeRunner
	}
	if a.platformKernel != nil {
		if r := a.platformKernel.Runner(); r != nil {
			return r
		}
	}
	switch a.Target() {
	case TargetCLI:
		return a.DefaultTermRunner()
	case TargetService, TargetWorker:
		return a.DefaultServiceRunner()
	case TargetWeb, "":
		return a.DefaultHTTPRunner()
	default:
		return RunnerFor(a.Target(), string(a.Target()), func(context.Context, service.Registry) error {
			return fmt.Errorf("app: no runner configured for target %q", a.Target())
		})
	}
}

// HTTPKernel returns the HTTP runtime kernel (alias for Kernel).
func (a *Application) HTTPKernel() *apphttp.Kernel {
	return a.kernel
}

var (
	_ PlatformKernel = PlatformRunner{}
	_ PlatformKernel = httpPlatformKernel{}
	_ PlatformKernel = termPlatformKernel{}
)
