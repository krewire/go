package web

import (
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestServerRouterParityFeatures(t *testing.T) {
	type user struct{ ID string }

	r := NewRouter()
	r.AliasMiddleware("tag", func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
			w.Header().Set("X-Tag", "on")
			next.ServeHTTP(w, req)
		})
	})
	r.ModelBind("user", func(_ *http.Request, val string) (any, error) {
		if val == "404" {
			return nil, nil
		}
		if val == "boom" {
			return nil, errors.New("db down")
		}
		return &user{ID: val}, nil
	})

	r.WithMiddleware("tag").GET("/users/{user}").WhereNumber("user").Name("users.show").Handle(func(w http.ResponseWriter, req *http.Request, _ Params) {
		u, ok := BoundModel[*user](req.Context(), "user")
		if !ok {
			t.Fatal("expected bound user model")
		}
		reqObj := Wrap(req, nil)
		if !reqObj.RouteIs("users.*") {
			t.Fatalf("expected RouteIs users.*, got %q", reqObj.RouteName())
		}
		_, _ = w.Write([]byte("user:" + u.ID))
	})

	r.View("/welcome", func(name string, data any) (string, error) {
		return "<h1>" + name + ":" + data.(string) + "</h1>", nil
	}, "home", "hi")

	r.GET("/public").WithoutMiddleware("tag").Handle(func(w http.ResponseWriter, _ *http.Request, _ Params) {
		w.WriteHeader(http.StatusOK)
	})

	// Model bind hit
	rec := httptest.NewRecorder()
	r.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/users/42", nil))
	if rec.Code != 200 || rec.Body.String() != "user:42" || rec.Header().Get("X-Tag") != "on" {
		t.Fatalf("GET /users/42 = %d body=%q tag=%q", rec.Code, rec.Body.String(), rec.Header().Get("X-Tag"))
	}

	// Model bind miss -> 404
	rec = httptest.NewRecorder()
	r.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/users/404", nil))
	if rec.Code != http.StatusNotFound {
		t.Fatalf("GET /users/404 = %d, want 404", rec.Code)
	}

	// Constraint miss -> 404
	rec = httptest.NewRecorder()
	r.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/users/abc", nil))
	if rec.Code != http.StatusNotFound {
		t.Fatalf("GET /users/abc = %d, want 404", rec.Code)
	}

	// Method not allowed -> 405 with Allow header
	rec = httptest.NewRecorder()
	r.ServeHTTP(rec, httptest.NewRequest(http.MethodDelete, "/users/42", nil))
	if rec.Code != http.StatusMethodNotAllowed || rec.Header().Get("Allow") != "GET, HEAD" {
		t.Fatalf("DELETE /users/42 = %d allow=%q", rec.Code, rec.Header().Get("Allow"))
	}

	// View route
	rec = httptest.NewRecorder()
	r.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/welcome", nil))
	if rec.Code != 200 || !strings.Contains(rec.Body.String(), "<h1>home:hi</h1>") {
		t.Fatalf("GET /welcome = %d %q", rec.Code, rec.Body.String())
	}

	// RouteURL
	if got := r.RouteURL("users.show", "user", "42"); got != "/users/42" {
		t.Fatalf("RouteURL = %q, want /users/42", got)
	}
}

func TestResourceOptionsAndSingleton(t *testing.T) {
	noop := func(w http.ResponseWriter, _ *http.Request, p Params) {
		_, _ = w.Write([]byte(p["article"]))
	}

	r := NewRouter()
	r.ResourceFiltered("/articles", ResourceController{
		Index: noop,
		Show:  noop,
	}, ResourceOptions{
		Only:       []string{"index", "show"},
		Names:      map[string]string{"show": "art.detail"},
		Parameters: map[string]string{"articles": "article"},
		Middleware: []Middleware{func(next http.Handler) http.Handler {
			return http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
				w.Header().Set("X-Res", "1")
				next.ServeHTTP(w, req)
			})
		}},
	})
	r.Singleton("/profile", ResourceController{
		Show:   func(w http.ResponseWriter, _ *http.Request, _ Params) { _, _ = w.Write([]byte("profile")) },
		Update: func(w http.ResponseWriter, _ *http.Request, _ Params) { w.WriteHeader(http.StatusOK) },
	})

	if u := r.RouteURL("art.detail", "article", "99"); u != "/articles/99" {
		t.Fatalf("art.detail URL = %q, want /articles/99", u)
	}
	rec := httptest.NewRecorder()
	r.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/articles/99", nil))
	if rec.Code != 200 || rec.Body.String() != "99" || rec.Header().Get("X-Res") != "1" {
		t.Fatalf("GET /articles/99 = %d body=%q hdr=%q", rec.Code, rec.Body.String(), rec.Header().Get("X-Res"))
	}

	rec = httptest.NewRecorder()
	r.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/profile", nil))
	if rec.Code != 200 || rec.Body.String() != "profile" {
		t.Fatalf("GET /profile = %d %q", rec.Code, rec.Body.String())
	}
	if u := r.RouteURL("profile.show"); u != "/profile" {
		t.Fatalf("profile.show URL = %q, want /profile", u)
	}
}
