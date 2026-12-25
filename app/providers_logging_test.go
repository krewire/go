package app

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"pkg.krewire.com/go/core/log"
)

type stubErrorHandler struct {
	called bool
	status int
}

func (s *stubErrorHandler) Handle(w http.ResponseWriter, _ *http.Request, status int, _ error, _ string) {
	s.called = true
	s.status = status
	w.WriteHeader(status)
}

func TestLoggingServiceProviderAutoWiringAndReportError(t *testing.T) {
	logDir := t.TempDir()
	a := New(Config{
		Name:        "orders",
		Environment: "staging",
		LogDir:      logDir,
		Debug:       true,
		DisableCSRF: true,
	})
	if err := a.Boot(context.Background()); err != nil {
		t.Fatalf("Boot: %v", err)
	}
	for _, key := range []string{"logger", "log_dir", "error_handler"} {
		if _, ok := a.Resolve(key); !ok {
			t.Fatalf("expected DI binding %q", key)
		}
	}

	ctx := log.WithCorrelation(context.Background(), "req-42", "trc-99")
	logID := a.ReportError(ctx, "payment failed", errors.New("gateway timeout"), "order_id", "ord-7")
	if logID == "" {
		t.Fatal("expected non-empty logID")
	}
	files, err := os.ReadDir(logDir)
	if err != nil || len(files) != 1 {
		t.Fatalf("expected 1 persisted log file, got %v (err=%v)", files, err)
	}
	raw, _ := os.ReadFile(filepath.Join(logDir, files[0].Name()))
	text := string(raw)
	if !strings.Contains(text, "log_id="+logID) || !strings.Contains(text, "request_id=req-42") || !strings.Contains(text, "order_id=ord-7") {
		t.Fatalf("unexpected persisted error log:\n%s", text)
	}

	custom := &stubErrorHandler{}
	a.SetErrorHandler(custom)
	rec := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodGet, "/test", nil)
	a.HandleError(rec, req, http.StatusBadGateway, errors.New("upstream down"))
	if !custom.called || custom.status != http.StatusBadGateway {
		t.Fatalf("expected custom error handler called with 502, got %+v", custom)
	}
}
