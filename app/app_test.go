package app_test

import (
	"bytes"
	"context"
	"flag"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	tuicore "github.com/krewire/ui/tui/core"
	"github.com/krewire/ui/web/node"
	"pkg.krewire.com/go/app"
	"pkg.krewire.com/go/app/infra"
	"pkg.krewire.com/go/app/testkit"
	"pkg.krewire.com/go/core/errors"
	test "pkg.krewire.com/go/testing"
	"pkg.krewire.com/go/web/router"
)

type demoModule struct {
	registered bool
	booted     bool
	stopped    bool
}

func (m *demoModule) Name() string { return "demo-module" }
func (m *demoModule) Register(a *app.Application) error {
	m.registered = true
	a.Bind("greeting", "hello unified krewire")
	return nil
}
func (m *demoModule) Boot(_ context.Context, _ *app.Application) error {
	m.booted = true
	return nil
}
func (m *demoModule) Shutdown(_ context.Context) error {
	m.stopped = true
	return nil
}

func TestUnifiedCompositeFramework(t *testing.T) {
	testkit.Describe(t, "Krewire Production Framework", func(s *test.Suite) {
		s.It("composes Libraries, Observability, Cache, TUI, UI, and Test without vendor lock-in", func(t *testing.T) {
			a := app.New(app.Config{
				Name:        "unified-app",
				Environment: "test",
				CORSOrigins: []string{"https://app.com"},
			})

			mod := &demoModule{}
			a.RegisterModule(mod)

			a.Route(func(r *router.Router) {
				r.Get("/ui", func(w http.ResponseWriter, req *http.Request, _ router.Params) {
					html, err := app.RenderNode(req.Context(), node.Badge(node.BadgeProps{Variant: "primary"}, node.Text("Krewire UI")))
					if err != nil {
						http.Error(w, err.Error(), http.StatusInternalServerError)
						return
					}
					w.Header().Set("Content-Type", "text/html; charset=utf-8")
					_, _ = w.Write([]byte(html))
				})
			})

			client := testkit.New(t, a)
			test.Expect(t, mod.registered).ToBeTrue()
			test.Expect(t, mod.booted).ToBeTrue()

			// 1. Liveness, Readiness, Metrics, Security Headers, and Request ID
			health := client.Get("/healthz")
			client.AssertStatus(health, http.StatusOK)
			client.AssertContains(health, `"status":"ok"`)
			test.Expect(t, health.Header().Get("X-Content-Type-Options")).ToEqual("nosniff")
			test.Expect(t, health.Header().Get("X-Request-Id") != "").ToBeTrue()

			ready := client.Get("/readyz")
			client.AssertStatus(ready, http.StatusOK)

			metrics := client.Get("/metrics")
			client.AssertStatus(metrics, http.StatusOK)
			client.AssertContains(metrics, "http_requests_total")

			// 2. Pluggable Cache Port
			err := a.Cache().SetString(context.Background(), "k", "v", time.Minute)
			test.Expect(t, err == nil).ToBeTrue()
			got, err := a.Cache().GetString(context.Background(), "k")
			test.Expect(t, err == nil).ToBeTrue()
			test.Expect(t, got).ToEqual("v")

			// 3. UI rendering
			uiRes := client.Get("/ui")
			client.AssertStatus(uiRes, http.StatusOK)
			client.AssertContains(uiRes, "Krewire UI")

			// 4. TUI banner
			var tuiBuf bytes.Buffer
			a.Banner(&tuiBuf, "Composite runtime ready")
			test.Expect(t, strings.Contains(tuiBuf.String(), "unified-app")).ToBeTrue()

			// 5. DI container & Module Shutdown
			val, ok := a.Resolve("greeting")
			test.Expect(t, ok).ToBeTrue()
			test.Expect(t, val.(string)).ToEqual("hello unified krewire")

			test.Expect(t, a.Shutdown(context.Background()) == nil).ToBeTrue()
			test.Expect(t, mod.stopped).ToBeTrue()
		})

		s.It("builds and mounts a .kiw site via MountSite and BuildSite", func(t *testing.T) {
			root := t.TempDir()
			_ = os.MkdirAll(filepath.Join(root, "layouts"), 0o755)
			_ = os.WriteFile(filepath.Join(root, "layouts", "Base.kiw"), []byte("<!doctype html><html><body>{{.Content}}</body></html>"), 0o644)
			_ = os.MkdirAll(filepath.Join(root, "pages"), 0o755)
			_ = os.WriteFile(filepath.Join(root, "pages", "index.kiw"), []byte("---\ntitle: Home\nlayout: Base\n---\n<h1>Hello Krewire</h1>\n"), 0o644)

			outDir := filepath.Join(root, ".krewire", "build")
			written, err := app.BuildSite(root, outDir)
			if err != nil {
				t.Fatalf("BuildSite: %v", err)
			}
			test.Expect(t, len(written) > 0).ToBeTrue()

			a := app.New(app.Config{Name: "site-app", Environment: "test"})
			if _, err := a.MountSite(root); err != nil {
				t.Fatalf("MountSite: %v", err)
			}

			client := testkit.New(t, a)
			home := client.Get("/")
			client.AssertStatus(home, http.StatusOK)
			client.AssertContains(home, "Hello Krewire")
		})

		s.It("composes worker, gateway proxy, infra, and CLI capabilities on one Application without kind restrictions", func(t *testing.T) {
			upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				_, _ = w.Write([]byte("upstream:" + r.URL.Path))
			}))
			defer upstream.Close()

			a := app.New(app.Config{Name: "all-in-one", Environment: "test"})

			// Worker capability
			var workerRan atomic.Bool
			a.AddWorker("sync", func(ctx context.Context) error {
				workerRan.Store(true)
				<-ctx.Done()
				return nil
			})

			// Infra capability
			a.DeclareInfra(infra.Resource{Name: "cache-store", Type: "memory", Endpoint: "local"}, func(context.Context) error {
				return nil
			})

			// Gateway proxy capability
			if err := a.Proxy("/gw", upstream.URL); err != nil {
				t.Fatalf("Proxy: %v", err)
			}

			// CLI capability
			cliRan := false
			cliApp := a.NewCLI("All-in-one CLI")
			cliApp.Command(tuicore.NewCommand("status", "print status", nil, func(_ *flag.FlagSet) errs.ExitCode {
				cliRan = true
				return errs.ExitCodeSuccess
			}))
			test.Expect(t, a.RunCLI(cliApp, []string{"status"})).ToEqual(0)
			test.Expect(t, cliRan).ToBeTrue()

			client := testkit.New(t, a)
			gw := client.Get("/gw/ping")
			client.AssertStatus(gw, http.StatusOK)
			client.AssertContains(gw, "upstream:/ping")

			ready := client.Get("/readyz")
			client.AssertStatus(ready, http.StatusOK)

			deadline := time.Now().Add(time.Second)
			for !workerRan.Load() && time.Now().Before(deadline) {
				time.Sleep(5 * time.Millisecond)
			}
			test.Expect(t, workerRan.Load()).ToBeTrue()
			test.Expect(t, len(a.Infra().Resources())).ToEqual(1)
			test.Expect(t, a.Shutdown(context.Background()) == nil).ToBeTrue()
		})
	})
}
