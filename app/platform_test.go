package app_test

import (
	"bytes"
	"context"
	"strings"
	"testing"

	"pkg.krewire.com/go/app"
	appterm "pkg.krewire.com/go/app/term"
	"pkg.krewire.com/go/core/service"
)

func buildSharedApp(target string) *app.App {
	a := app.New(app.Config{
		Name:        "omni-app",
		Target:      target,
		Environment: "testing",
	})
	a.Use(app.AppProvider{
		ProviderName: "shared-domain",
		OnRegister: func(ap *app.Application) error {
			ap.Bind("greeting", "Hello from unified kernel")
			return nil
		},
	})
	return a
}

func TestPlatformAgnosticApp_TerminalCLI(t *testing.T) {
	t.Setenv("APP_KEY", "test-secret-key-32-bytes-minimum!!")

	var out, errOut bytes.Buffer
	a := buildSharedApp("cli").
		UseTermIO(strings.NewReader(""), &out, &errOut).
		UseTermArgs([]string{"status", "--format=tui"})

	if r, ok := a.Renderers().Resolve("tui"); ok {
		if tr, ok := r.(*app.TUIRenderer); ok {
			tr.Register("status.tui", func(data any) (string, error) {
				return "STATUS: " + data.(string) + "\n", nil
			})
		}
	}

	a.TermRouter().Handle("status", "Show app status", func(ctx context.Context, c *appterm.Context) error {
		v, _ := a.Resolve("greeting")
		return c.View(ctx, "status.tui", v.(string))
	})

	if a.Target() != app.TargetCLI {
		t.Fatalf("Target() = %q, want cli", a.Target())
	}
	if err := a.Run(context.Background()); err != nil {
		t.Fatalf("CLI Run failed: %v", err)
	}
	if out.String() != "STATUS: Hello from unified kernel\n" {
		t.Fatalf("unexpected CLI output: %q", out.String())
	}
	if a.Phase() != app.PhaseStopped {
		t.Fatalf("final Phase() = %q, want stopped", a.Phase())
	}
}

func TestPlatformAgnosticApp_ServiceDesktopNativeMobileIoT(t *testing.T) {
	t.Setenv("APP_KEY", "test-secret-key-32-bytes-minimum!!")

	// 1. Background service runner cancels cleanly on ctx cancel
	svcCtx, cancel := context.WithCancel(context.Background())
	svcApp := buildSharedApp("service").OnReady(func(_ context.Context) error {
		cancel()
		return nil
	})
	if err := svcApp.Run(svcCtx); err != nil {
		t.Fatalf("service Run failed: %v", err)
	}

	// 2. Desktop, Native, Mobile, IoT: same app.New(), only the Runner changes
	for _, target := range []app.PlatformTarget{
		app.TargetDesktop,
		app.TargetNative,
		app.TargetMobile,
		app.TargetIoT,
	} {
		var executed bool
		a := buildSharedApp(string(target))
		a.UseRunner(app.RunnerFor(target, string(target)+"-runner", func(_ context.Context, reg service.Registry) error {
			executed = true
			if _, ok := reg.Get("greeting"); !ok {
				t.Fatalf("%s missing shared DI binding", target)
			}
			return nil
		}))
		if a.Target() != target {
			t.Fatalf("Target() = %q, want %q", a.Target(), target)
		}
		if err := a.Run(context.Background()); err != nil {
			t.Fatalf("%s Run failed: %v", target, err)
		}
		if !executed {
			t.Fatalf("%s runner did not execute", target)
		}
	}
}
