package router_test

import (
	"io"
	"net/http"
	"net/http/httptest"
	"testing"

	"pkg.krewire.com/go/web/router"
)

func TestRouterBasic(t *testing.T) {
	r := router.NewRouter()
	r.Get("/hello/{name}", func(w http.ResponseWriter, req *http.Request, p router.Params) {
		w.Write([]byte("Hello, " + p["name"]))
	})

	rec := httptest.NewRecorder()
	req := httptest.NewRequest("GET", "/hello/krewire", nil)
	r.ServeHTTP(rec, req)

	if rec.Code != http.StatusOK {
		t.Fatalf("expected 200, got %d", rec.Code)
	}
	body, _ := io.ReadAll(rec.Body)
	if string(body) != "Hello, krewire" {
		t.Fatalf("expected 'Hello, krewire', got %q", string(body))
	}
}

func TestRouterURL(t *testing.T) {
	r := router.NewRouter()
	r.GET("/users/{id}/profile").Name("users.profile").Handle(func(w http.ResponseWriter, req *http.Request, p router.Params) {})

	url, err := r.URL("users.profile", router.PathParams{"id": "42"})
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if url != "/users/42/profile" {
		t.Fatalf("expected /users/42/profile, got %s", url)
	}
	if got := r.RouteURL("users.profile", "id", "42"); got != "/users/42/profile" {
		t.Fatalf("r.RouteURL(kv) = %q, want /users/42/profile", got)
	}
	if got := r.RouteURL("users.profile", map[string]string{"id": "7"}); got != "/users/7/profile" {
		t.Fatalf("r.RouteURL(map) = %q, want /users/7/profile", got)
	}
	if got := r.RouteURL("missing"); got != "" {
		t.Fatalf("r.RouteURL(missing) = %q, want empty", got)
	}
}
