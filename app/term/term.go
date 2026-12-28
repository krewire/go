// Package term provides the platform-agnostic terminal/CLI kernel and runner
// mirroring pkg.krewire.com/go/app/http: command routing, middleware pipeline,
// typed command context, error handling, and view/tui rendering.
package term

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"log/slog"
	"os"
	"strings"

	"github.com/krewire/ui/tui"
	tcore "github.com/krewire/ui/tui/core"
	"github.com/krewire/ui/tui/core/prompt"
	tuiscreen "github.com/krewire/ui/tui/screen"
	tueterm "github.com/krewire/ui/tui/term"
	"pkg.krewire.com/go/core/runner"
	"pkg.krewire.com/go/core/service"
)

// ErrCommandNotFound is returned when no command matches the supplied args.
var ErrCommandNotFound = errors.New("term: command not found")

// CommandHandler executes one CLI/TUI command.
type CommandHandler func(ctx context.Context, c *Context) error

// Middleware wraps a CommandHandler in an onion-model pipeline (logging,
// auth, telemetry, panic recovery, confirmation prompts).
type Middleware func(next CommandHandler) CommandHandler

// Command defines a named CLI/TUI command registered on Router.
type Command struct {
	Name    string
	Aliases []string
	Summary string
	Usage   string
	Handler CommandHandler
}

// Context carries normalized command arguments, parsed flags, output mode,
// I/O streams, terminal capabilities, prompt/screen helpers from go/tui, and
// the view renderer.
type Context struct {
	Command      string
	Args         []string
	Flags        map[string]string
	Mode         tui.OutputMode
	In           io.Reader
	Out          io.Writer
	ErrOut       io.Writer
	Terminal     *tueterm.Terminal
	Prompt       *prompt.IO
	viewRenderer func(ctx context.Context, name string, data any) (string, error)
}

// Flag returns the named flag value or fallback if unset.
func (c *Context) Flag(name, fallback string) string {
	if c == nil || c.Flags == nil {
		return fallback
	}
	if v, ok := c.Flags[name]; ok && v != "" {
		return v
	}
	return fallback
}

// Print writes formatted output to Out.
func (c *Context) Print(format string, args ...any) error {
	if c == nil || c.Out == nil {
		return nil
	}
	_, err := fmt.Fprintf(c.Out, format, args...)
	return err
}

// Println writes a line to Out.
func (c *Context) Println(args ...any) error {
	if c == nil || c.Out == nil {
		return nil
	}
	_, err := fmt.Fprintln(c.Out, args...)
	return err
}

// JSON encodes v to Out using github.com/krewire/ui/tui.WriteJSON.
func (c *Context) JSON(v any) error {
	if c == nil || c.Out == nil {
		return nil
	}
	return tui.WriteJSON(c.Out, v)
}

// Result emits a structured github.com/krewire/ui/tui.Result envelope to Out.
func (c *Context) Result(res tui.Result) error {
	if c == nil || c.Out == nil {
		return nil
	}
	return tui.WriteJSON(c.Out, res)
}

// Screen returns a double-buffered github.com/krewire/ui/tui/screen.Screen bound to Out.
func (c *Context) Screen(width, height int) *tuiscreen.Screen {
	if c == nil || c.Out == nil {
		return nil
	}
	return tuiscreen.NewBufferScreen(c.Out, width, height)
}

// View renders a named TUI view through the attached view renderer and writes it to Out.
func (c *Context) View(ctx context.Context, name string, data any) error {
	if c == nil || c.viewRenderer == nil {
		return fmt.Errorf("term: view renderer is not configured for %q", name)
	}
	rendered, err := c.viewRenderer(ctx, name, data)
	if err != nil {
		return err
	}
	_, err = io.WriteString(c.Out, rendered)
	return err
}

// Router dispatches terminal commands through a composable Middleware pipeline.
type Router struct {
	middlewares []Middleware
	commands    map[string]Command
	order       []string
}

// NewRouter constructs an empty terminal command Router.
func NewRouter() *Router {
	return &Router{
		commands: make(map[string]Command),
	}
}

// Use appends global command middleware executed in registration order.
func (r *Router) Use(mw ...Middleware) *Router {
	for _, m := range mw {
		if m != nil {
			r.middlewares = append(r.middlewares, m)
		}
	}
	return r
}

// Command registers a Command and its aliases on the Router.
func (r *Router) Command(cmd Command) *Router {
	name := strings.ToLower(strings.TrimSpace(cmd.Name))
	if name == "" {
		return r
	}
	cmd.Name = name
	if _, exists := r.commands[name]; !exists {
		r.order = append(r.order, name)
	}
	r.commands[name] = cmd
	for _, alias := range cmd.Aliases {
		a := strings.ToLower(strings.TrimSpace(alias))
		if a != "" {
			r.commands[a] = cmd
		}
	}
	return r
}

// Handle registers a named command handler concisely.
func (r *Router) Handle(name, summary string, handler CommandHandler) *Router {
	return r.Command(Command{Name: name, Summary: summary, Handler: handler})
}

// Commands returns all registered primary commands in registration order.
func (r *Router) Commands() []Command {
	out := make([]Command, 0, len(r.order))
	for _, name := range r.order {
		out = append(out, r.commands[name])
	}
	return out
}

// Resolve finds a command by primary name or alias.
func (r *Router) Resolve(name string) (Command, bool) {
	if r == nil {
		return Command{}, false
	}
	cmd, ok := r.commands[strings.ToLower(strings.TrimSpace(name))]
	return cmd, ok
}

// ParseArgs splits raw CLI args into command name, positional args, and --key=value / --flag flags.
func ParseArgs(raw []string) (cmd string, positional []string, flags map[string]string) {
	flags = make(map[string]string)
	for _, tok := range raw {
		if strings.HasPrefix(tok, "--") {
			kv := strings.TrimPrefix(tok, "--")
			if idx := strings.IndexByte(kv, '='); idx >= 0 {
				flags[kv[:idx]] = kv[idx+1:]
			} else {
				flags[kv] = "true"
			}
			continue
		}
		if cmd == "" {
			cmd = tok
		} else {
			positional = append(positional, tok)
		}
	}
	return cmd, positional, flags
}

// ErrorHandler handles recovered panics and command errors in the terminal runtime.
type ErrorHandler interface {
	Handle(c *Context, err error)
}

// DefaultErrorHandler logs structured errors and prints concise diagnostics to ErrOut.
type DefaultErrorHandler struct {
	Logger *slog.Logger
}

func (h DefaultErrorHandler) Handle(c *Context, err error) {
	if err == nil {
		return
	}
	if h.Logger != nil {
		h.Logger.Error("term command error", "command", c.Command, "error", err.Error())
	}
	if c != nil && c.ErrOut != nil {
		_, _ = fmt.Fprintf(c.ErrOut, "error: %s\n", tui.Sanitize(err.Error()))
	}
}

// AsTUIApp adapts all registered commands onto a github.com/krewire/ui/tui/core.App
// so flag parsing, help rendering, and POSIX exit codes reuse go/tui directly.
func (k *Kernel) AsTUIApp(version, summary string) *tcore.App {
	app := tcore.NewApp(k.AppName, version)
	if summary != "" {
		app.WithDescription(summary)
	}
	for _, cmd := range k.Router.Commands() {
		c := cmd
		app.Command(tcore.NewCommand(c.Name, c.Summary, nil, func(fs *flag.FlagSet) tcore.ExitCode {
			if err := k.Execute(context.Background(), append([]string{c.Name}, fs.Args()...)); err != nil {
				return tcore.ExitCodeFailure
			}
			return tcore.ExitCodeSuccess
		}))
	}
	return app
}

// Options configures a terminal Kernel.
type Options struct {
	AppName      string
	Args         []string
	In           io.Reader
	Out          io.Writer
	ErrOut       io.Writer
	Logger       *slog.Logger
	ErrorHandler ErrorHandler
	ViewRenderer func(ctx context.Context, name string, data any) (string, error)
}

// Kernel owns the terminal command Router, I/O streams, middleware pipeline,
// panic recovery boundary, and view/tui renderer bridge.
type Kernel struct {
	AppName      string
	Router       *Router
	Args         []string
	In           io.Reader
	Out          io.Writer
	ErrOut       io.Writer
	Terminal     *tueterm.Terminal
	Logger       *slog.Logger
	ErrorHandler ErrorHandler
	viewRenderer func(ctx context.Context, name string, data any) (string, error)
}

// NewKernel constructs a terminal/CLI Kernel.
func NewKernel(opts Options) *Kernel {
	in := opts.In
	if in == nil {
		in = os.Stdin
	}
	out := opts.Out
	if out == nil {
		out = os.Stdout
	}
	errOut := opts.ErrOut
	if errOut == nil {
		errOut = os.Stderr
	}
	errH := opts.ErrorHandler
	if errH == nil {
		errH = DefaultErrorHandler{Logger: opts.Logger}
	}
	return &Kernel{
		AppName:      opts.AppName,
		Router:       NewRouter(),
		Args:         opts.Args,
		In:           in,
		Out:          out,
		ErrOut:       errOut,
		Terminal:     tueterm.NewTerminalFor(os.Stdout),
		Logger:       opts.Logger,
		ErrorHandler: errH,
		viewRenderer: opts.ViewRenderer,
	}
}

// SetViewRenderer installs the view renderer bridge used by Context.View.
func (k *Kernel) SetViewRenderer(fn func(ctx context.Context, name string, data any) (string, error)) {
	if k != nil {
		k.viewRenderer = fn
	}
}

// Use appends global command middleware onto the terminal Kernel router.
func (k *Kernel) Use(mw ...Middleware) {
	if k != nil && k.Router != nil {
		k.Router.Use(mw...)
	}
}

// Execute parses args (defaulting to k.Args), runs global middleware with panic
// recovery, and invokes the matched command handler.
func (k *Kernel) Execute(ctx context.Context, args []string) error {
	if k == nil || k.Router == nil {
		return errors.New("term: nil kernel")
	}
	if ctx == nil {
		ctx = context.Background()
	}
	if len(args) == 0 {
		args = k.Args
	}
	cmdName, positional, flags := ParseArgs(args)
	if cmdName == "" {
		cmdName = "help"
	}

	c := &Context{
		Command:  cmdName,
		Args:     positional,
		Flags:    flags,
		Mode:     tui.ActiveOutputMode(),
		In:       k.In,
		Out:      k.Out,
		ErrOut:   k.ErrOut,
		Terminal: k.Terminal,
		Prompt: &prompt.IO{
			In:   k.In,
			Out:  k.Out,
			Term: k.Terminal,
		},
		viewRenderer: k.viewRenderer,
	}

	cmd, ok := k.Router.Resolve(cmdName)
	if !ok {
		if cmdName == "help" {
			return k.printHelp(c)
		}
		err := fmt.Errorf("%w: %q", ErrCommandNotFound, cmdName)
		if hint := k.suggestCommand(cmdName); hint != "" {
			err = fmt.Errorf("%w (did you mean %q?)", err, hint)
		}
		k.ErrorHandler.Handle(c, err)
		return err
	}
	if cmd.Handler == nil {
		return nil
	}

	exec := cmd.Handler
	for i := len(k.Router.middlewares) - 1; i >= 0; i-- {
		exec = k.Router.middlewares[i](exec)
	}

	var runErr error
	func() {
		defer func() {
			if rec := recover(); rec != nil {
				if e, ok := rec.(error); ok {
					runErr = e
				} else {
					runErr = fmt.Errorf("term panic: %v", rec)
				}
			}
		}()
		runErr = exec(ctx, c)
	}()
	if runErr != nil {
		k.ErrorHandler.Handle(c, runErr)
	}
	return runErr
}

func (k *Kernel) suggestCommand(input string) string {
	cmds := k.Router.Commands()
	names := make([]string, 0, len(cmds))
	for _, c := range cmds {
		names = append(names, c.Name)
	}
	return tui.Suggest(input, names)
}

func (k *Kernel) printHelp(c *Context) error {
	if k.AppName != "" {
		_ = c.Println(k.AppName)
	}
	for _, cmd := range k.Router.Commands() {
		if cmd.Summary != "" {
			_ = c.Print("  %-16s %s\n", cmd.Name, cmd.Summary)
		} else {
			_ = c.Print("  %s\n", cmd.Name)
		}
	}
	return nil
}

// NewRunner adapts the terminal Kernel into a platform-agnostic runner.Runner.
func (k *Kernel) NewRunner(args ...string) runner.Runner {
	return runner.Func(func(ctx context.Context, _ service.Registry) error {
		return k.Execute(ctx, args)
	})
}
