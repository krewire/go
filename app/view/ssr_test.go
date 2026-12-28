package view_test

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	appui "pkg.krewire.com/go/app/view"
)

func TestHTTPSSRAdapterAndRegistryAttach(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var req appui.SSRRequest
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
			http.Error(w, err.Error(), http.StatusBadRequest)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(appui.SSRResponse{
			HTML:        `<section data-ssr="` + req.Engine + `">` + req.Name + `</section>`,
			ContentType: "text/html; charset=utf-8",
			State:       req.Props,
			Headers:     map[string]string{"X-SSR-Engine": req.Engine},
		})
	}))
	defer srv.Close()

	adapter := appui.NewHTTPSSRAdapter(srv.URL)
	reg := appui.NewRendererRegistry()
	appui.RegisterDefaultEngines(reg, nil)
	reg.AttachSSR(adapter.Render, "vue", "tsx", "blade", "livewire")

	ctx := context.Background()
	for _, name := range []string{"Card.vue", "Home.tsx", "pages/welcome.blade.php", "Counter.livewire.php"} {
		res, err := reg.Render(ctx, appui.View{Name: name, Props: map[string]any{"count": 3}})
		if err != nil {
			t.Fatalf("%s SSR error: %v", name, err)
		}
		engine := appui.DetectEngine(name)
		want := `<section data-ssr="` + engine + `">` + name + `</section>`
		if res.HTML != want {
			t.Fatalf("%s HTML = %q, want %q", name, res.HTML, want)
		}
		if res.Headers["X-SSR-Engine"] != engine {
			t.Fatalf("%s header = %q, want %q", name, res.Headers["X-SSR-Engine"], engine)
		}
	}
}

func TestCommandSSRAdapter(t *testing.T) {
	// Echoes HTML using sh? No shell! Use node if available or /bin/cat returning JSON stdin check.
	// Here we use a tiny python3 inline script via CommandSSRAdapter (no shell involved).
	script := `import json, sys
req = json.load(sys.stdin)
json.dump({"html": f'<div data-cmd-ssr="{req["engine"]}">{req["name"]}</div>', "state": req.get("props")}, sys.stdout)`
	adapter := appui.NewCommandSSRAdapter("python3", "-c", script)

	res, err := adapter.Render(context.Background(), appui.View{
		Name:   "pages/about.blade.php",
		Engine: "blade",
		Props:  map[string]any{"user": "Ada"},
	})
	if err != nil {
		t.Fatalf("CommandSSRAdapter error: %v", err)
	}
	if !strings.Contains(res.HTML, `data-cmd-ssr="blade"`) || !strings.Contains(res.HTML, "pages/about.blade.php") {
		t.Fatalf("unexpected CommandSSRAdapter HTML: %s", res.HTML)
	}
}
