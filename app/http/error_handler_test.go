package http

import (
	"bytes"
	"encoding/json"
	"errors"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"pkg.krewire.com/go/web/router"
)

func TestErrorHandlerDebugVsProduction(t *testing.T) {
	t.Run("production hides internals and persists log file", func(t *testing.T) {
		logDir := t.TempDir()
		var buf bytes.Buffer
		logger := slog.New(slog.NewJSONHandler(&buf, &slog.HandlerOptions{Level: slog.LevelDebug}))

		k := NewKernel(Options{
			AppName:       "billing",
			Environment:   "production",
			Debug:         false,
			LogDir:        logDir,
			PersistErrors: true,
			DisableCSRF:   true,
			Logger:        logger,
		})
		k.Router.Get("/boom", func(http.ResponseWriter, *http.Request, router.Params) {
			panic("secret db password=abc")
		})

		req := httptest.NewRequest(http.MethodGet, "/boom", nil)
		rec := httptest.NewRecorder()
		k.Router.ServeHTTP(rec, req)

		if rec.Code != http.StatusInternalServerError {
			t.Fatalf("status = %d, want 500", rec.Code)
		}
		if rec.Header().Get("X-Error-Id") == "" || rec.Header().Get("X-Request-Id") == "" {
			t.Fatalf("missing X-Error-Id or X-Request-Id headers: %+v", rec.Header())
		}
		var rep ErrorReport
		if err := json.Unmarshal(rec.Body.Bytes(), &rep); err != nil {
			t.Fatalf("decode JSON: %v", err)
		}
		if rep.Message != "internal server error" || rep.Stack != "" {
			t.Fatalf("production response leaked internals: %+v", rep)
		}
		entries, err := os.ReadDir(logDir)
		if err != nil || len(entries) != 1 {
			t.Fatalf("expected 1 persisted log file in %s, got %v (err=%v)", logDir, entries, err)
		}
		raw, _ := os.ReadFile(filepath.Join(logDir, entries[0].Name()))
		if !strings.Contains(string(raw), "log_id="+rep.LogID) {
			t.Fatalf("persisted log missing log_id=%s: %s", rep.LogID, string(raw))
		}
	})

	t.Run("debug HTML escapes content and includes stack", func(t *testing.T) {
		k := NewKernel(Options{
			AppName:     "portal",
			Environment: "development",
			Debug:       true,
			DisableCSRF: true,
		})
		k.Router.Get("/html-boom", func(w http.ResponseWriter, r *http.Request, _ router.Params) {
			k.HandleError(w, r, http.StatusInternalServerError, errors.New("<script>alert(1)</script>"), "goroutine 1 [running]")
		})

		req := httptest.NewRequest(http.MethodGet, "/html-boom", nil)
		req.Header.Set("Accept", "text/html")
		rec := httptest.NewRecorder()
		k.Router.ServeHTTP(rec, req)

		body := rec.Body.String()
		if rec.Code != http.StatusInternalServerError {
			t.Fatalf("status = %d, want 500", rec.Code)
		}
		if strings.Contains(body, "<script>alert(1)</script>") {
			t.Fatalf("HTML error page did not escape error message")
		}
		if !strings.Contains(body, "&lt;script&gt;alert(1)&lt;/script&gt;") || !strings.Contains(body, "goroutine 1 [running]") {
			t.Fatalf("debug HTML missing escaped error or stack: %s", body)
		}
	})
}

func TestKernelNotFoundUsesErrorHandler(t *testing.T) {
	k := NewKernel(Options{AppName: "api", Environment: "production", DisableCSRF: true})
	req := httptest.NewRequest(http.MethodGet, "/does-not-exist", nil)
	rec := httptest.NewRecorder()
	k.Router.ServeHTTP(rec, req)
	if rec.Code != http.StatusNotFound {
		t.Fatalf("status = %d, want 404", rec.Code)
	}
	if rec.Header().Get("X-Error-Id") == "" {
		t.Fatalf("expected X-Error-Id header on 404")
	}
}
