package krewire_test

import (
	"context"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"testing"
	"testing/fstest"

	krewire "pkg.krewire.com/go/app"
	"pkg.krewire.com/go/web/router"
)

type orderProvider struct {
	name  string
	order *[]string
}

func (p orderProvider) Name() string { return p.name }
func (p orderProvider) Register(_ *krewire.Application) error {
	*p.order = append(*p.order, "register:"+p.name)
	return nil
}
func (p orderProvider) Boot(_ context.Context, _ *krewire.Application) error {
	*p.order = append(*p.order, "boot:"+p.name)
	return nil
}

type sampleController struct {
	render func(name string, data any) (string, error)
}

func (c *sampleController) SetViewRenderer(fn func(name string, data any) (string, error)) {
	c.render = fn
}

func (c *sampleController) Register(r *router.Router) {
	r.Get("/index", func(w http.ResponseWriter, _ *http.Request, _ router.Params) {
		html, err := c.render("tasks/index", map[string]string{"Title": "Ship"})
		if err != nil {
			http.Error(w, err.Error(), http.StatusInternalServerError)
			return
		}
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		_, _ = w.Write([]byte(html))
	})
}

func TestTwoPhaseProviderAndControllerViews(t *testing.T) {
	var order []string
	views := fstest.MapFS{
		"home.kiw":        {Data: []byte("<p>Home</p>")},
		"tasks/index.kiw": {Data: []byte("<h1>{{.Title}}</h1>")},
	}

	app := krewire.New(krewire.Config{Name: "lifecycle-test", Environment: "test"}).
		WithViews(views).
		Use(
			orderProvider{name: "a", order: &order},
			orderProvider{name: "b", order: &order},
		).
		RegisterController("/tasks", &sampleController{})

	if err := app.Boot(context.Background()); err != nil {
		t.Fatalf("Boot failed: %v", err)
	}

	want := []string{"register:a", "register:b", "boot:a", "boot:b"}
	if len(order) != len(want) {
		t.Fatalf("got lifecycle order %v, want %v", order, want)
	}
	for i := range want {
		if order[i] != want[i] {
			t.Fatalf("step %d: got %q, want %q", i, order[i], want[i])
		}
	}

	home, err := app.View("home", nil)
	if err != nil || !strings.Contains(home, "Home") {
		t.Fatalf("app.View(home) = %q, %v", home, err)
	}

	rec := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodGet, "/tasks/index", nil)
	app.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), "Ship") {
		t.Fatalf("GET /tasks/index = %d %q", rec.Code, rec.Body.String())
	}
}

func TestAutoDiscoverViewsDir(t *testing.T) {
	dir := t.TempDir()
	t.Chdir(dir)

	if err := os.MkdirAll("views", 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile("views/welcome.kiw", []byte("<h1>Hello {{.Name}}</h1>"), 0o644); err != nil {
		t.Fatal(err)
	}

	app := krewire.New(krewire.Config{Name: "auto-views", Environment: "test"})
	got, err := app.View("welcome", map[string]string{"Name": "Krewire"})
	if err != nil || !strings.Contains(got, "Hello Krewire") {
		t.Fatalf("auto-discovered app.View(welcome) = %q, %v", got, err)
	}
}
