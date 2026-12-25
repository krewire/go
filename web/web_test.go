package web_test

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"

	"pkg.krewire.com/go/web"
)

func TestUnifiedMountServiceAndTypedHandler(t *testing.T) {
	type pingResp struct {
		OK bool `json:"ok"`
	}
	r := web.NewRouter()
	web.MountService(r, "dash", func(grp *web.Router) {
		grp.Get("/ping", web.H(func(_ *web.Request, _ *struct{}) (pingResp, error) {
			return pingResp{OK: true}, nil
		}))
	})

	for _, path := range []string{"/healthz", "/dash/healthz", "/ping", "/dash/ping"} {
		rec := httptest.NewRecorder()
		req := httptest.NewRequest(http.MethodGet, path, nil)
		r.ServeHTTP(rec, req)
		if rec.Code != http.StatusOK {
			t.Fatalf("GET %s = %d, want 200 (%s)", path, rec.Code, rec.Body.String())
		}
	}
}

func TestAPIKeyAuth(t *testing.T) {
	t.Setenv("KREWIRE_API_KEY", "krw_secret_123")
	r := web.NewRouter()
	r.Use(web.APIKeyAuth())
	r.Get("/secret", func(w http.ResponseWriter, _ *http.Request, _ web.Params) {
		w.WriteHeader(http.StatusOK)
	})

	// Missing key -> 401
	rec1 := httptest.NewRecorder()
	r.ServeHTTP(rec1, httptest.NewRequest(http.MethodGet, "/secret", nil))
	if rec1.Code != http.StatusUnauthorized {
		t.Fatalf("missing key = %d, want 401", rec1.Code)
	}

	// Wrong key -> 401
	req2 := httptest.NewRequest(http.MethodGet, "/secret", nil)
	req2.Header.Set("X-API-Key", "wrong")
	rec2 := httptest.NewRecorder()
	r.ServeHTTP(rec2, req2)
	if rec2.Code != http.StatusUnauthorized {
		t.Fatalf("wrong key = %d, want 401", rec2.Code)
	}

	// Valid X-API-Key -> 200
	req3 := httptest.NewRequest(http.MethodGet, "/secret", nil)
	req3.Header.Set("X-API-Key", "krw_secret_123")
	rec3 := httptest.NewRecorder()
	r.ServeHTTP(rec3, req3)
	if rec3.Code != http.StatusOK {
		t.Fatalf("valid X-API-Key = %d, want 200", rec3.Code)
	}

	// Valid Bearer token -> 200
	req4 := httptest.NewRequest(http.MethodGet, "/secret", nil)
	req4.Header.Set("Authorization", "Bearer krw_secret_123")
	rec4 := httptest.NewRecorder()
	r.ServeHTTP(rec4, req4)
	if rec4.Code != http.StatusOK {
		t.Fatalf("valid Bearer = %d, want 200", rec4.Code)
	}
}

func TestForServiceClient(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("X-API-Key") != "krw_client_key" {
			http.Error(w, "unauthorized", http.StatusUnauthorized)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(map[string]string{"service": "dash"})
	}))
	defer srv.Close()

	t.Setenv("KREWIRE_API_KEY", "krw_client_key")
	t.Setenv("DASH_API_URL", srv.URL)

	client := web.ForService("dash")
	resp, err := client.Get(context.Background(), "/info")
	if err != nil {
		t.Fatalf("ForService GET failed: %v", err)
	}
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("ForService status = %d, want 200", resp.StatusCode)
	}
}
