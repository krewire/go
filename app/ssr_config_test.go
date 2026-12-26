package app_test

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"testing/fstest"

	"pkg.krewire.com/go/app"
)

func TestAppNewAutoWiresSSRFromConfig(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var req app.SSRRequest
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
			http.Error(w, err.Error(), http.StatusBadRequest)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(app.SSRResponse{
			HTML: `<main data-auto-ssr="` + req.Engine + `">` + req.Name + `</main>`,
		})
	}))
	defer srv.Close()

	a := app.New(app.Config{
		Name:        "ssr-auto-app",
		Environment: "testing",
		SSREndpoint: srv.URL,
		SSREngines:  []string{"blade", "livewire", "vue"},
	}).WithViews(fstest.MapFS{
		"home.kiw": {Data: []byte("<p>native kiw</p>")},
	})

	res, err := a.RenderViewResult(context.Background(), app.View{Name: "pages/welcome.blade.php"})
	if err != nil {
		t.Fatalf("blade auto-SSR error: %v", err)
	}
	if res.HTML != `<main data-auto-ssr="blade">pages/welcome.blade.php</main>` {
		t.Fatalf("unexpected blade SSR HTML: %s", res.HTML)
	}

	kiwRes, err := a.RenderViewResult(context.Background(), app.View{Name: "home.kiw"})
	if err != nil || !strings.Contains(kiwRes.HTML, "native kiw") || strings.Contains(kiwRes.HTML, "data-auto-ssr") {
		t.Fatalf("expected native .kiw unaffected, got (%q, %v)", kiwRes.HTML, err)
	}
}
