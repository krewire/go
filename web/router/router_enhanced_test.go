package router

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestOptionalAndWildcardParamsAndDefaults(t *testing.T) {
	r := New()
	r.GET("/posts/{slug?}").Defaults("slug", "latest").Name("posts.index").Handle(func(w http.ResponseWriter, _ *http.Request, p Params) {
		_, _ = w.Write([]byte("slug=" + p["slug"]))
	})
	r.GET("/files/{path...}").Name("files.show").Handle(func(w http.ResponseWriter, _ *http.Request, p Params) {
		_, _ = w.Write([]byte("path=" + p["path"]))
	})

	rec := httptest.NewRecorder()
	r.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/posts", nil))
	if rec.Code != http.StatusOK || rec.Body.String() != "slug=latest" {
		t.Fatalf("GET /posts = %d %q", rec.Code, rec.Body.String())
	}

	rec = httptest.NewRecorder()
	r.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/posts/hello", nil))
	if rec.Code != http.StatusOK || rec.Body.String() != "slug=hello" {
		t.Fatalf("GET /posts/hello = %d %q", rec.Code, rec.Body.String())
	}

	rec = httptest.NewRecorder()
	r.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/files/a/b/c.txt", nil))
	if rec.Code != http.StatusOK || rec.Body.String() != "path=a/b/c.txt" {
		t.Fatalf("GET /files/a/b/c.txt = %d %q", rec.Code, rec.Body.String())
	}

	if got := r.RouteURL("posts.index"); got != "/posts" {
		t.Fatalf("RouteURL posts.index = %q, want /posts", got)
	}
	if got := r.RouteURL("posts.index", "slug", "go"); got != "/posts/go" {
		t.Fatalf("RouteURL posts.index(go) = %q, want /posts/go", got)
	}
	if got := r.RouteURL("files.show", "path", "a/b/c.txt"); got != "/files/a/b/c.txt" {
		t.Fatalf("RouteURL files.show = %q, want /files/a/b/c.txt", got)
	}
}

func TestConstraintHelpersAndDomainRouting(t *testing.T) {
	r := New()
	r.GET("/items/{id}").WhereNumber("id").Handle(func(w http.ResponseWriter, _ *http.Request, p Params) {
		_, _ = w.Write([]byte("num:" + p["id"]))
	})
	r.GET("/tags/{name}").WhereAlpha("name").Handle(func(w http.ResponseWriter, _ *http.Request, p Params) {
		_, _ = w.Write([]byte("alpha:" + p["name"]))
	})
	r.GET("/codes/{code}").WhereAlphaNumeric("code").Handle(func(w http.ResponseWriter, _ *http.Request, p Params) {
		_, _ = w.Write([]byte("alnum:" + p["code"]))
	})
	r.GET("/objs/{id}").WhereUUID("id").Handle(func(w http.ResponseWriter, _ *http.Request, p Params) {
		_, _ = w.Write([]byte("uuid:" + p["id"]))
	})
	r.GET("/env/{stage}").WhereIn("stage", "dev", "prod").Handle(func(w http.ResponseWriter, _ *http.Request, p Params) {
		_, _ = w.Write([]byte("stage:" + p["stage"]))
	})
	r.Domain("{tenant}.example.com").GET("/whoami").Handle(func(w http.ResponseWriter, _ *http.Request, p Params) {
		_, _ = w.Write([]byte("tenant:" + p["tenant"]))
	})

	cases := []struct {
		host string
		path string
		code int
		want string
	}{
		{"", "/items/42", 200, "num:42"},
		{"", "/items/abc", 404, ""},
		{"", "/tags/golang", 200, "alpha:golang"},
		{"", "/tags/go1", 404, ""},
		{"", "/codes/A1B2", 200, "alnum:A1B2"},
		{"", "/codes/A1-B2", 404, ""},
		{"", "/objs/550e8400-e29b-41d4-a716-446655440000", 200, "uuid:550e8400-e29b-41d4-a716-446655440000"},
		{"", "/objs/not-a-uuid", 404, ""},
		{"", "/env/prod", 200, "stage:prod"},
		{"", "/env/staging", 404, ""},
		{"acme.example.com", "/whoami", 200, "tenant:acme"},
		{"other.org", "/whoami", 404, ""},
	}
	for _, tc := range cases {
		rec := httptest.NewRecorder()
		req := httptest.NewRequest(http.MethodGet, tc.path, nil)
		if tc.host != "" {
			req.Host = tc.host
		}
		r.ServeHTTP(rec, req)
		if rec.Code != tc.code {
			t.Fatalf("%s %s status = %d, want %d", tc.host, tc.path, rec.Code, tc.code)
		}
		if tc.want != "" && rec.Body.String() != tc.want {
			t.Fatalf("%s %s body = %q, want %q", tc.host, tc.path, rec.Body.String(), tc.want)
		}
	}
}

func TestMethodNotAllowedAndHeadFallback(t *testing.T) {
	r := New()
	r.Get("/ping", func(w http.ResponseWriter, _ *http.Request, _ Params) {
		w.Header().Set("X-Ping", "ok")
		_, _ = w.Write([]byte("pong"))
	})
	r.Post("/ping", func(w http.ResponseWriter, _ *http.Request, _ Params) {
		w.WriteHeader(http.StatusCreated)
	})

	rec := httptest.NewRecorder()
	r.ServeHTTP(rec, httptest.NewRequest(http.MethodDelete, "/ping", nil))
	if rec.Code != http.StatusMethodNotAllowed {
		t.Fatalf("DELETE /ping status = %d, want 405", rec.Code)
	}
	if allow := rec.Header().Get("Allow"); allow != "GET, HEAD, POST" {
		t.Fatalf("Allow = %q, want GET, HEAD, POST", allow)
	}

	headRec := httptest.NewRecorder()
	r.ServeHTTP(headRec, httptest.NewRequest(http.MethodHead, "/ping", nil))
	if headRec.Code != http.StatusOK || headRec.Header().Get("X-Ping") != "ok" || headRec.Body.Len() != 0 {
		t.Fatalf("HEAD /ping = %d hdr=%q body=%q", headRec.Code, headRec.Header().Get("X-Ping"), headRec.Body.String())
	}
}

func TestNamedMiddlewareWithoutMiddlewareAndPathValue(t *testing.T) {
	var trace []string
	mw := func(label string) Middleware {
		return func(next http.Handler) http.Handler {
			return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				trace = append(trace, label+":"+r.PathValue("id"))
				next.ServeHTTP(w, r)
			})
		}
	}

	r := New()
	r.AliasMiddleware("auth", mw("auth"))
	r.AliasMiddleware("audit", mw("audit"))
	r.MiddlewareGroup("api", mw("grp"))

	api := r.WithMiddleware("auth", "audit", "api")
	api.GET("/users/{id}").WithoutMiddleware("audit").Handle(func(w http.ResponseWriter, _ *http.Request, p Params) {
		trace = append(trace, "handler:"+p["id"])
		w.WriteHeader(http.StatusOK)
	})

	rec := httptest.NewRecorder()
	r.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/users/7", nil))
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200", rec.Code)
	}
	got := strings.Join(trace, ",")
	if got != "auth:7,grp:7,handler:7" {
		t.Fatalf("trace = %q, want auth:7,grp:7,handler:7", got)
	}
}
