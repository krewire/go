package sec

import (
	"bytes"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestBotDetector_LogAndAllow(t *testing.T) {
	var logBuf bytes.Buffer
	logger := slog.New(slog.NewTextHandler(&logBuf, nil))

	var seenEvent BotEvent
	var hookCalled bool
	nextCalled := false

	mw := BotDetector(
		WithBotAction(BotActionLog),
		WithBotLogger(logger),
		WithBotOnDetect(func(_ *http.Request, ev BotEvent) {
			hookCalled = true
			seenEvent = ev
		}),
	)

	handler := mw(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		nextCalled = true
		ev, ok := BotEventFrom(r.Context())
		if !ok {
			t.Error("expected BotEvent on context in BotActionLog mode")
		}
		if ev.Action != BotActionLog {
			t.Errorf("context event action = %q, want %q", ev.Action, BotActionLog)
		}
		w.WriteHeader(http.StatusOK)
	}))

	req := httptest.NewRequest(http.MethodGet, "/pricing", nil)
	req.Header.Set("User-Agent", "curl/8.4.0")
	req.RemoteAddr = "203.0.113.5:1234"
	rec := httptest.NewRecorder()
	handler.ServeHTTP(rec, req)

	if rec.Code != http.StatusOK || !nextCalled {
		t.Fatalf("BotActionLog must allow request through: code=%d nextCalled=%v", rec.Code, nextCalled)
	}
	if !hookCalled || !strings.Contains(seenEvent.Reason, "user-agent:curl/") {
		t.Errorf("unexpected hook event: called=%v ev=%+v", hookCalled, seenEvent)
	}
	if !strings.Contains(logBuf.String(), "bot detected") || !strings.Contains(logBuf.String(), "action=log") {
		t.Errorf("expected structured warning log, got: %s", logBuf.String())
	}
}

func TestBotDetector_Block(t *testing.T) {
	var logBuf bytes.Buffer
	logger := slog.New(slog.NewTextHandler(&logBuf, nil))

	nextCalled := false
	mw := BotDetector(
		WithBotAction(BotActionBlock),
		WithBotBlockStatus(http.StatusTooManyRequests),
		WithBotLogger(logger),
		WithBotTrapPaths("/.env", "/wp-admin"),
		WithBotSkipPaths("/healthz"),
		WithBotAllowUserAgents("Googlebot"),
	)

	handler := mw(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		nextCalled = true
		w.WriteHeader(http.StatusOK)
	}))

	// Blocked User-Agent
	req := httptest.NewRequest(http.MethodGet, "/docs", nil)
	req.Header.Set("User-Agent", "python-requests/2.31.0")
	rec := httptest.NewRecorder()
	handler.ServeHTTP(rec, req)
	if rec.Code != http.StatusTooManyRequests || nextCalled {
		t.Fatalf("BotActionBlock failed: code=%d nextCalled=%v", rec.Code, nextCalled)
	}

	// Trap path with normal browser UA
	nextCalled = false
	reqTrap := httptest.NewRequest(http.MethodGet, "/.env", nil)
	reqTrap.Header.Set("User-Agent", "Mozilla/5.0")
	recTrap := httptest.NewRecorder()
	handler.ServeHTTP(recTrap, reqTrap)
	if recTrap.Code != http.StatusTooManyRequests || nextCalled {
		t.Fatalf("trap path must be blocked: code=%d nextCalled=%v", recTrap.Code, nextCalled)
	}

	// Allowlisted crawler passes
	nextCalled = false
	reqAllow := httptest.NewRequest(http.MethodGet, "/docs", nil)
	reqAllow.Header.Set("User-Agent", "Mozilla/5.0 (compatible; Googlebot/2.1)")
	recAllow := httptest.NewRecorder()
	handler.ServeHTTP(recAllow, reqAllow)
	if recAllow.Code != http.StatusOK || !nextCalled {
		t.Fatalf("allowlisted bot must pass: code=%d nextCalled=%v", recAllow.Code, nextCalled)
	}

	// Skipped path passes even with empty UA
	nextCalled = false
	reqSkip := httptest.NewRequest(http.MethodGet, "/healthz", nil)
	recSkip := httptest.NewRecorder()
	handler.ServeHTTP(recSkip, reqSkip)
	if recSkip.Code != http.StatusOK || !nextCalled {
		t.Fatalf("skip path must pass: code=%d nextCalled=%v", recSkip.Code, nextCalled)
	}
}

func TestBotDetector_NormalBrowserAndCustomDetector(t *testing.T) {
	mw := BotDetector(
		WithBotAction(BotActionBlock),
		WithBotThreshold(80),
		WithBotCustomDetector(func(r *http.Request) (int, string) {
			if r.Header.Get("X-Suspicious") == "1" {
				return 90, "custom-header"
			}
			return 0, ""
		}),
	)

	handler := mw(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if _, ok := BotEventFrom(r.Context()); ok {
			t.Error("normal browser must not carry BotEvent")
		}
		w.WriteHeader(http.StatusOK)
	}))

	reqOK := httptest.NewRequest(http.MethodGet, "/", nil)
	reqOK.Header.Set("User-Agent", "Mozilla/5.0 (X11; Linux x86_64) AppleWebKit/537.36")
	recOK := httptest.NewRecorder()
	handler.ServeHTTP(recOK, reqOK)
	if recOK.Code != http.StatusOK {
		t.Fatalf("normal browser got %d, want 200", recOK.Code)
	}

	reqSus := httptest.NewRequest(http.MethodGet, "/", nil)
	reqSus.Header.Set("User-Agent", "Mozilla/5.0")
	reqSus.Header.Set("X-Suspicious", "1")
	recSus := httptest.NewRecorder()
	handler.ServeHTTP(recSus, reqSus)
	if recSus.Code != http.StatusForbidden {
		t.Fatalf("custom detector hit got %d, want 403", recSus.Code)
	}
}
