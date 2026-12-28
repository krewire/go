package web

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"pkg.krewire.com/go/data/storage"
	ftest "pkg.krewire.com/go/testing"
)

func headerValues(h http.Header, key string) []string { return h.Values(key) }

func TestSecurityHeaders_DefaultsAndOverrides(t *testing.T) {
	r := NewRouter()
	r.Use(SecurityHeaders(func(o *SecurityOptions) {
		o.HSTS = 63072000
		o.Frame = "SAMEORIGIN"
	}))
	r.Get("/", func(w http.ResponseWriter, req *http.Request, p Params) { w.WriteHeader(200) })

	rec := httptest.NewRecorder()
	r.ServeHTTP(rec, ftest.NewRequest(t, http.MethodGet, "/", nil))

	for k, want := range map[string]string{
		"X-Content-Type-Options":    "nosniff",
		"X-Frame-Options":           "SAMEORIGIN",
		"Referrer-Policy":           "strict-origin-when-cross-origin",
		"Content-Security-Policy":   "default-src 'self'",
		"Strict-Transport-Security": "max-age=63072000; includeSubDomains",
	} {
		if got := rec.Header().Get(k); got != want {
			t.Errorf("%s = %q want %q", k, got, want)
		}
	}
}

func TestStripTags(t *testing.T) {
	ftest.Equal(t, "hello world", StripTags("<b>hello</b> <i>world</i>"))
	ftest.Equal(t, "no tags", StripTags("  no tags  "))
}

// csrfStack builds router with security+session+csrf and a probe handler that
// records session state.
type probe struct {
	gotSession bool
	token      string
	sessID     string
}

type seenIn struct{}

func csrfStack(t *testing.T, store SessionStore) (*Router, *probe, *CSRFOptions) {
	t.Helper()
	o := &CSRFOptions{}
	r := NewRouter()
	r.Use(SecurityHeaders())
	r.Use(Sessions(store))
	r.Use(CSRF(func(c *CSRFOptions) { *o = *c }))
	return r, &probe{}, o
}

type submitBody struct {
	Name string `json:"name"`
}

func TestCSRF_FlowWithSession(t *testing.T) {
	store := NewMemorySessionStore()
	r, p, _ := csrfStack(t, store)
	r.Post("/submit", H(func(req *Request, in *submitBody) (any, error) {
		p.gotSession = req.Session() != nil
		p.token = req.CSRFToken()
		req.Session().Set("seen", true)
		return map[string]string{"ok": "1"}, nil
	}))

	// Step 1: GET issues both cookies (session + csrf token)
	get1 := httptest.NewRecorder()
	r.ServeHTTP(get1, ftest.NewRequest(t, http.MethodGet, "/submit", nil))
	csrfCookie := findCookie(get1, "XSRF-TOKEN")
	if csrfCookie == nil {
		t.Fatal("no csrf cookie issued")
	}
	sessCookie := findCookie(get1, "krw_session")
	if sessCookie == nil {
		t.Fatal("no session cookie issued")
	}

	// Step 2: POST without token -> 403
	post := ftest.NewRequest(t, http.MethodPost, "/submit", strings.NewReader(`{}`))
	post.Header.Set("Content-Type", "application/json")
	post.AddCookie(csrfCookie)
	post.AddCookie(sessCookie)
	post2 := httptest.NewRecorder()
	r.ServeHTTP(post2, post)
	ftest.EqualStatus(t, post2, http.StatusForbidden)

	// Step 3: POST with token in header -> 200, session bound token visible
	post3 := ftest.NewRequest(t, http.MethodPost, "/submit", strings.NewReader(`{"name":"a"}`))
	post3.Header.Set("Content-Type", "application/json")
	post3.AddCookie(csrfCookie)
	post3.AddCookie(sessCookie)
	post3.Header.Set("X-CSRF-Token", csrfCookie.Value)
	rec3 := httptest.NewRecorder()
	r.ServeHTTP(rec3, post3)
	ftest.EqualStatus(t, rec3, http.StatusOK)
	if !p.gotSession || p.token == "" {
		t.Errorf("probe session=%v token=%q", p.gotSession, p.token)
	}

	// Step 4: API-style request with Authorization skips CSRF
	post4 := ftest.NewRequest(t, http.MethodPost, "/submit", strings.NewReader(`{"name":"x"}`))
	post4.Header.Set("Authorization", "Bearer z")
	post4.Header.Set("Content-Type", "application/json")
	rec4 := httptest.NewRecorder()
	r.ServeHTTP(rec4, post4)
	ftest.EqualStatus(t, rec4, http.StatusOK)
}

func TestSession_Rotate_KV_vs_Memory(t *testing.T) {
	kvStore := NewKVSessionStore(storage.NewMemoryKV())
	memStore := NewMemorySessionStore()
	for name, store := range map[string]SessionStore{"kv": kvStore, "memory": memStore} {
		t.Run(name, func(t *testing.T) {
			r := NewRouter()
			r.Use(Sessions(store))
			var firstID string
			r.Get("/start", func(w http.ResponseWriter, req *http.Request, p Params) {
				s := SessionFrom(req.Context())
				s.Set("user", "kiw")
				firstID = s.ID
			})
			r.Get("/rotate", func(w http.ResponseWriter, req *http.Request, p Params) {
				SessionFrom(req.Context()).Rotate()
			})
			r.Get("/who", func(w http.ResponseWriter, req *http.Request, p Params) {
				s := SessionFrom(req.Context())
				if v, ok := s.Get("user"); ok {
					w.Write([]byte(v.(string)))
				}
			})

			c1 := httptest.NewRecorder()
			r.ServeHTTP(c1, ftest.NewRequest(t, http.MethodGet, "/start", nil))
			sc := findCookie(c1, "krw_session")
			if sc == nil || sc.Value != firstID {
				t.Fatalf("session cookie missing/mismatched: %v", sc)
			}

			c2 := httptest.NewRecorder()
			req2, _ := http.NewRequest(http.MethodGet, "/rotate", nil)
			req2.Header.Set("Cookie", "krw_session="+sc.Value)
			r.ServeHTTP(c2, req2)
			newSc := findCookie(c2, "krw_session")
			if newSc == nil || newSc.Value == sc.Value {
				t.Fatalf("rotate did not issue new id: %v", newSc)
			}

			c3 := httptest.NewRecorder()
			req3, _ := http.NewRequest(http.MethodGet, "/who", nil)
			req3.Header.Set("Cookie", "krw_session="+newSc.Value)
			r.ServeHTTP(c3, req3)
			if c3.Body.String() != "kiw" {
				t.Errorf("data lost across rotate: %q", c3.Body.String())
			}

			// old id must be dead
			c4 := httptest.NewRecorder()
			req4, _ := http.NewRequest(http.MethodGet, "/who", nil)
			req4.Header.Set("Cookie", "krw_session="+sc.Value)
			r.ServeHTTP(c4, req4)
			if c4.Body.String() != "" {
				t.Errorf("old id still alive after rotate: %q", c4.Body.String())
			}
		})
	}

}

func TestSession_ExpiryLazy(t *testing.T) {
	store := NewMemorySessionStore()
	id := "expiring-id"
	_ = store.Save(id, &sessionRecord{
		Data: map[string]any{"k": "v"},
		Exp:  time.Now().Add(-time.Minute),
	})
	if _, ok, _ := store.Load(id); ok {
		t.Fatal("expired record must be absent")
	}
}

func TestCachePolicies(t *testing.T) {
	cases := []struct {
		name string
		mw   Middleware
		want string
	}{
		{"nostore", NoStore(), "no-store, private"},
		{"maxage-private", MaxAge(60, false), "private, max-age=60"},
		{"maxage-public", MaxAge(300, true), "public, max-age=300"},
		{"immutable", Immutable(31536000), "public, max-age=31536000, immutable"},
		{"raw", CacheControl("no-cache"), "no-cache"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			r := NewRouter()
			r.Use(tc.mw)
			r.Get("/", func(w http.ResponseWriter, req *http.Request, p Params) {})
			rec := httptest.NewRecorder()
			r.ServeHTTP(rec, ftest.NewRequest(t, http.MethodGet, "/", nil))
			if got := rec.Header().Get("Cache-Control"); got != tc.want {
				t.Errorf("Cache-Control = %q want %q", got, tc.want)
			}
		})
	}
}

func TestCookieBuilderAndVal(t *testing.T) {
	r := NewRouter()
	r.Get("/set", func(w http.ResponseWriter, req *http.Request, p Params) {
		Cookie("theme", "dark").Path("/").MaxAge(86400).Secure().HTTPOnly().SameSite(http.SameSiteStrictMode).Write(w)
	})
	r.Get("/read", func(w http.ResponseWriter, req *http.Request, p Params) {
		w.Write([]byte(Wrap(req, p).CookieVal("theme")))
	})
	r.Get("/clear", func(w http.ResponseWriter, req *http.Request, p Params) {
		DeleteCookie(w, "theme", "/")
	})

	rec := httptest.NewRecorder()
	r.ServeHTTP(rec, ftest.NewRequest(t, http.MethodGet, "/set", nil))
	sc := findCookie(rec, "theme")
	if sc == nil || sc.Value != "dark" || !sc.Secure || !sc.HttpOnly || sc.MaxAge != 86400 || sc.SameSite != http.SameSiteStrictMode {
		t.Fatalf("cookie attrs wrong: %+v", sc)
	}

	rec2 := httptest.NewRecorder()
	req2, _ := http.NewRequest(http.MethodGet, "/read", nil)
	req2.AddCookie(sc)
	r.ServeHTTP(rec2, req2)
	ftest.Equal(t, "dark", rec2.Body.String())

	rec3 := httptest.NewRecorder()
	r.ServeHTTP(rec3, ftest.NewRequest(t, http.MethodGet, "/clear", nil))
	dc := findCookie(rec3, "theme")
	if dc == nil || dc.MaxAge != -1 {
		t.Errorf("delete cookie wrong: %+v", dc)
	}
}

func findCookie(rec *httptest.ResponseRecorder, name string) *http.Cookie {
	for _, c := range rec.Result().Cookies() {
		if c.Name == name {
			return c
		}
	}
	return nil
}

func cookieLine(c *http.Cookie) string { return c.Name + "=" + c.Value }

func TestMaxBodySize_RejectsOversizedPayload(t *testing.T) {
	r := NewRouter()
	r.Use(MaxBodySize(10)) // 10 bytes limit
	r.Post("/upload", func(w http.ResponseWriter, req *http.Request, p Params) {
		buf := make([]byte, 20)
		_, err := req.Body.Read(buf)
		if err != nil {
			http.Error(w, "payload too large", http.StatusRequestEntityTooLarge)
			return
		}
		w.WriteHeader(http.StatusOK)
	})

	// 5 bytes: allowed
	rec1 := httptest.NewRecorder()
	req1 := httptest.NewRequest(http.MethodPost, "/upload", strings.NewReader("short"))
	r.ServeHTTP(rec1, req1)
	if rec1.Code != http.StatusOK {
		t.Fatalf("expected 200 for 5 bytes, got %d", rec1.Code)
	}

	// 25 bytes: rejected
	rec2 := httptest.NewRecorder()
	req2 := httptest.NewRequest(http.MethodPost, "/upload", strings.NewReader("this payload exceeds the limit"))
	r.ServeHTTP(rec2, req2)
	if rec2.Code != http.StatusRequestEntityTooLarge {
		t.Fatalf("expected 413 for oversized body, got %d", rec2.Code)
	}
}

func TestCSRF_ModernSPAAndFetchMetadata(t *testing.T) {
	store := NewMemorySessionStore()
	r, _, _ := csrfStack(t, store)
	r.Get("/token", func(w http.ResponseWriter, req *http.Request, p Params) {
		w.WriteHeader(http.StatusOK)
	})
	r.Post("/submit", func(w http.ResponseWriter, req *http.Request, p Params) {
		w.WriteHeader(http.StatusOK)
	})

	// Safe GET echoes X-CSRF-Token header.
	getRec := httptest.NewRecorder()
	r.ServeHTTP(getRec, httptest.NewRequest(http.MethodGet, "/token", nil))
	hdrTok := getRec.Header().Get("X-CSRF-Token")
	if hdrTok == "" {
		t.Fatal("expected X-CSRF-Token response header on safe GET")
	}

	// X-XSRF-Token header accepted on POST.
	reqXSRF := httptest.NewRequest(http.MethodPost, "/submit", strings.NewReader(`{}`))
	reqXSRF.AddCookie(&http.Cookie{Name: "XSRF-TOKEN", Value: hdrTok})
	reqXSRF.Header.Set("X-XSRF-Token", hdrTok)
	recXSRF := httptest.NewRecorder()
	r.ServeHTTP(recXSRF, reqXSRF)
	if recXSRF.Code != http.StatusOK {
		t.Fatalf("X-XSRF-Token POST = %d, want 200", recXSRF.Code)
	}

	// X-API-Key skips cookie-based CSRF.
	reqKey := httptest.NewRequest(http.MethodPost, "/submit", strings.NewReader(`{}`))
	reqKey.Header.Set("X-API-Key", "krw_test_key")
	recKey := httptest.NewRecorder()
	r.ServeHTTP(recKey, reqKey)
	if recKey.Code != http.StatusOK {
		t.Fatalf("X-API-Key POST = %d, want 200", recKey.Code)
	}

	// Cross-site request blocked even with matching token.
	reqCross := httptest.NewRequest(http.MethodPost, "/submit", strings.NewReader(`{}`))
	reqCross.AddCookie(&http.Cookie{Name: "XSRF-TOKEN", Value: hdrTok})
	reqCross.Header.Set("X-CSRF-Token", hdrTok)
	reqCross.Header.Set("Sec-Fetch-Site", "cross-site")
	recCross := httptest.NewRecorder()
	r.ServeHTTP(recCross, reqCross)
	if recCross.Code != http.StatusForbidden {
		t.Fatalf("cross-site POST = %d, want 403", recCross.Code)
	}

	// Mismatched Origin blocked.
	reqOrigin := httptest.NewRequest(http.MethodPost, "https://krewire.com/submit", strings.NewReader(`{}`))
	reqOrigin.AddCookie(&http.Cookie{Name: "XSRF-TOKEN", Value: hdrTok})
	reqOrigin.Header.Set("X-CSRF-Token", hdrTok)
	reqOrigin.Header.Set("Origin", "https://evil.example")
	recOrigin := httptest.NewRecorder()
	r.ServeHTTP(recOrigin, reqOrigin)
	if recOrigin.Code != http.StatusForbidden {
		t.Fatalf("mismatched origin POST = %d, want 403", recOrigin.Code)
	}

	// Same-origin stateless JSON fetch with no cookies allowed.
	reqSO := httptest.NewRequest(http.MethodPost, "https://krewire.com/submit", strings.NewReader(`{"ok":true}`))
	reqSO.Header.Set("Sec-Fetch-Site", "same-origin")
	reqSO.Header.Set("Content-Type", "application/json")
	reqSO.Header.Set("Origin", "https://krewire.com")
	recSO := httptest.NewRecorder()
	r.ServeHTTP(recSO, reqSO)
	if recSO.Code != http.StatusOK {
		t.Fatalf("same-origin stateless JSON POST = %d, want 200", recSO.Code)
	}

	// Same-origin JSON fetch WITH cookies but missing token still blocked.
	reqSOC := httptest.NewRequest(http.MethodPost, "https://krewire.com/submit", strings.NewReader(`{"ok":true}`))
	reqSOC.Header.Set("Sec-Fetch-Site", "same-origin")
	reqSOC.Header.Set("Content-Type", "application/json")
	reqSOC.AddCookie(&http.Cookie{Name: "XSRF-TOKEN", Value: hdrTok})
	recSOC := httptest.NewRecorder()
	r.ServeHTTP(recSOC, reqSOC)
	if recSOC.Code != http.StatusForbidden {
		t.Fatalf("cookie-bearing JSON POST without token = %d, want 403", recSOC.Code)
	}
}
