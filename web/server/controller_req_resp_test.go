package web

import (
	"bytes"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

type sampleFormReq struct {
	Name  string `form:"name" json:"name" validate:"required"`
	Allow bool   `form:"-" json:"-"`
}

func (f *sampleFormReq) Authorize(*Request) bool { return f.Name != "forbidden" }

type pingAction struct{}

func (pingAction) Invoke(w http.ResponseWriter, _ *http.Request, _ Params) {
	_, _ = w.Write([]byte("invoked"))
}

func TestRequestHelpersAndInputMerging(t *testing.T) {
	body := `{"name":"Alice","age":30,"active":true,"tags":["go","web"]}`
	rawReq := httptest.NewRequest(http.MethodPost, "/api/users?page=2&role=admin", strings.NewReader(body))
	rawReq.Header.Set("Content-Type", "application/json")
	rawReq.Header.Set("Authorization", "Bearer tok_123")
	rawReq.Header.Set("Accept", "application/json")
	rawReq.Header.Set("X-Requested-With", "XMLHttpRequest")
	rawReq.AddCookie(&http.Cookie{Name: "theme", Value: "dark"})

	req := Wrap(rawReq, Params{"id": "5"})
	if req.Input("name") != "Alice" || req.Int("age") != 30 || !req.Bool("active") || req.Int("page") != 2 {
		t.Fatalf("unexpected parsed inputs: %#v", req.All())
	}
	if !req.Has("name", "role") || !req.Filled("name") || !req.Missing("absent") {
		t.Fatal("Has/Filled/Missing mismatch")
	}
	if req.BearerToken() != "tok_123" || !req.IsAJAX() || !req.ExpectsJSON() {
		t.Fatal("header inspection mismatch")
	}
	if req.CookieValue("theme") != "dark" || !req.HasCookie("theme") {
		t.Fatal("cookie inspection mismatch")
	}
	if !req.IsPath("/api/*") || req.Accepts("text/html", "application/json") != "application/json" {
		t.Fatal("path/accepts mismatch")
	}
	if got := req.StringSlice("tags"); len(got) != 2 || got[0] != "go" {
		t.Fatalf("StringSlice = %v", got)
	}
	req.Merge(map[string]any{"extra": "yes"})
	if req.Input("extra") != "yes" || len(req.Only("extra")) != 1 {
		t.Fatal("Merge/Only mismatch")
	}
	if _, exists := req.Except("extra")["extra"]; exists {
		t.Fatal("Except should omit extra")
	}
	// Ensure JSON body remains readable after Input/All.
	var dst map[string]any
	if err := json.NewDecoder(req.Body).Decode(&dst); err != nil || dst["name"] != "Alice" {
		t.Fatalf("JSON body not preserved: %v %v", dst, err)
	}
}

func TestResponseHelpers(t *testing.T) {
	// Pagination
	rec := httptest.NewRecorder()
	Paginated([]string{"a", "b"}, 2, 10, 25).ETag("abc123").Cookie(&http.Cookie{Name: "k", Value: "v"}).Write(rec)
	if rec.Code != 200 || rec.Header().Get("ETag") != `"abc123"` || rec.Header().Get("Set-Cookie") == "" {
		t.Fatalf("paginated headers wrong: %v", rec.Header())
	}
	var env PaginatedResponse
	if err := json.Unmarshal(rec.Body.Bytes(), &env); err != nil || env.Meta.TotalPages != 3 {
		t.Fatalf("paginated body = %s err=%v", rec.Body.String(), err)
	}

	// Download & Stream & JSONP
	recDL := httptest.NewRecorder()
	DownloadResponse("../report.csv", "text/csv", []byte("a,b")).Write(recDL)
	if !strings.Contains(recDL.Header().Get("Content-Disposition"), "report.csv") {
		t.Fatalf("Content-Disposition = %q", recDL.Header().Get("Content-Disposition"))
	}

	recSt := httptest.NewRecorder()
	StreamResponse("text/plain", func(w io.Writer) error {
		_, _ = io.WriteString(w, "chunk1-")
		_, _ = io.WriteString(w, "chunk2")
		return nil
	}).Write(recSt)
	if recSt.Body.String() != "chunk1-chunk2" {
		t.Fatalf("stream body = %q", recSt.Body.String())
	}

	recJP := httptest.NewRecorder()
	Respond().JSONP("cbFn", map[string]bool{"ok": true}).Write(recJP)
	if !strings.HasPrefix(recJP.Body.String(), "cbFn(") {
		t.Fatalf("jsonp body = %q", recJP.Body.String())
	}

	// Safe Back redirect (rejects off-origin Referer)
	r := httptest.NewRequest(http.MethodPost, "https://app.example.com/save", nil)
	r.Host = "app.example.com"
	r.Header.Set("Referer", "https://evil.example/phish")
	recBack := httptest.NewRecorder()
	Back(Wrap(r, nil), "/home").Write(recBack)
	if recBack.Header().Get("Location") != "/home" {
		t.Fatalf("Back location = %q, want /home", recBack.Header().Get("Location"))
	}
}

func TestBaseControllerScopedMiddlewareAndHForm(t *testing.T) {
	var c BaseController
	tag := func(name string) Middleware {
		return func(next http.Handler) http.Handler {
			return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				w.Header().Add("X-MW", name)
				next.ServeHTTP(w, r)
			})
		}
	}
	c.Use(tag("all"))
	c.UseOnly([]Middleware{tag("only-store")}, "store")
	c.UseExcept([]Middleware{tag("except-index")}, "index")

	if got := len(c.ActionMiddleware("index")); got != 1 {
		t.Fatalf("index mw len = %d, want 1", got)
	}
	if got := len(c.ActionMiddleware("store")); got != 3 {
		t.Fatalf("store mw len = %d, want 3", got)
	}
	if c.AbortIf(false, 400, "no") != nil || c.AbortUnless(false, 403, "deny") == nil {
		t.Fatal("AbortIf/AbortUnless mismatch")
	}

	r := NewRouter()
	r.HandleInvokable(http.MethodGet, "/invoke", pingAction{})
	rec := httptest.NewRecorder()
	r.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/invoke", nil))
	if rec.Body.String() != "invoked" {
		t.Fatalf("invokable body = %q", rec.Body.String())
	}

	r.Post("/form", HForm(func(_ *Request, in *sampleFormReq) (any, error) {
		return map[string]string{"name": in.Name}, nil
	}))
	recForm := httptest.NewRecorder()
	reqForm := httptest.NewRequest(http.MethodPost, "/form", bytes.NewBufferString(`{"name":"Bob"}`))
	reqForm.Header.Set("Content-Type", "application/json")
	r.ServeHTTP(recForm, reqForm)
	if recForm.Code != 200 || !strings.Contains(recForm.Body.String(), `"Bob"`) {
		t.Fatalf("HForm JSON = %d %s", recForm.Code, recForm.Body.String())
	}
}
