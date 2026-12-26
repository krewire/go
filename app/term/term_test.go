package term_test

import (
	"bytes"
	"context"
	"errors"
	"strings"
	"testing"

	appterm "pkg.krewire.com/go/app/term"
)

func TestTermKernelRouterMiddlewareAndView(t *testing.T) {
	var out, errOut bytes.Buffer
	var order []string

	k := appterm.NewKernel(appterm.Options{
		AppName: "krewire-cli",
		In:      strings.NewReader(""),
		Out:     &out,
		ErrOut:  &errOut,
		ViewRenderer: func(_ context.Context, name string, data any) (string, error) {
			return "[TUI:" + name + "] " + data.(string) + "\n", nil
		},
	})

	k.Use(func(next appterm.CommandHandler) appterm.CommandHandler {
		return func(ctx context.Context, c *appterm.Context) error {
			order = append(order, "mw_before")
			err := next(ctx, c)
			order = append(order, "mw_after")
			return err
		}
	})

	k.Router.Command(appterm.Command{
		Name:    "greet",
		Aliases: []string{"hi"},
		Summary: "Greet user in terminal",
		Handler: func(ctx context.Context, c *appterm.Context) error {
			order = append(order, "handler")
			name := c.Flag("name", "world")
			if len(c.Args) > 0 {
				name = c.Args[0]
			}
			return c.View(ctx, "greet.tui", name)
		},
	})

	k.Router.Handle("boom", "Panic test", func(_ context.Context, _ *appterm.Context) error {
		panic("unexpected cli fault")
	})

	if err := k.NewRunner("hi", "Ada", "--color=true").Run(context.Background(), nil); err != nil {
		t.Fatalf("greet runner failed: %v", err)
	}
	if got := out.String(); got != "[TUI:greet.tui] Ada\n" {
		t.Fatalf("out = %q, want [TUI:greet.tui] Ada\\n", got)
	}
	if strings.Join(order, ",") != "mw_before,handler,mw_after" {
		t.Fatalf("middleware order = %v", order)
	}

	// Panic recovery boundary
	err := k.Execute(context.Background(), []string{"boom"})
	if err == nil || !strings.Contains(err.Error(), "unexpected cli fault") {
		t.Fatalf("expected recovered panic error, got %v", err)
	}
	if !strings.Contains(errOut.String(), "unexpected cli fault") {
		t.Fatalf("expected panic written to ErrOut, got %q", errOut.String())
	}

	// Unknown command returns ErrCommandNotFound with go/tui suggestion
	if err := k.Execute(context.Background(), []string{"gret"}); !errors.Is(err, appterm.ErrCommandNotFound) || !strings.Contains(err.Error(), "greet") {
		t.Fatalf("expected ErrCommandNotFound with suggestion greet, got %v", err)
	}

	// Screen buffer integration from go/tui/screen
	sc := (&appterm.Context{Out: &out}).Screen(20, 3)
	if sc == nil {
		t.Fatal("expected non-nil tui/screen.Screen")
	}

	// Adapter into go/tui/core.App
	if tuiApp := k.AsTUIApp("1.0.0", "demo"); tuiApp == nil {
		t.Fatal("expected non-nil tui/core.App")
	}
}
