package webauth

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"sync"
	"testing"
	"time"

	"pkg.krewire.com/go/security/auth/audit"
	"pkg.krewire.com/go/security/auth/identity"
)

type recordingLogger struct {
	mu    sync.Mutex
	lines []string
}

func (l *recordingLogger) Warn(msg string, args ...any)  { l.add("WARN", msg, args) }
func (l *recordingLogger) Error(msg string, args ...any) { l.add("ERROR", msg, args) }
func (l *recordingLogger) add(level, msg string, args []any) {
	l.mu.Lock()
	defer l.mu.Unlock()
	l.lines = append(l.lines, level+" "+msg+" "+fmt.Sprint(args...))
}

func (l *recordingLogger) has(substrs ...string) bool {
	l.mu.Lock()
	defer l.mu.Unlock()
	for _, line := range l.lines {
		ok := true
		for _, s := range substrs {
			ok = ok && strings.Contains(line, s)
		}
		if ok {
			return true
		}
	}
	return false
}

type brokenResetStore struct{}

func (brokenResetStore) CreateToken(context.Context, string, string, time.Duration) (string, error) {
	return "", errors.New("dial tcp 10.0.0.5:5432: connection refused")
}
func (brokenResetStore) VerifyToken(context.Context, string) (*identity.ResetToken, error) {
	return nil, errors.New("dial tcp 10.0.0.5:5432: connection refused")
}
func (brokenResetStore) ConsumeToken(context.Context, string) (*identity.ResetToken, error) {
	return nil, errors.New("dial tcp 10.0.0.5:5432: connection refused")
}

type brokenLedger struct{ audit.Ledger }

func (brokenLedger) Record(context.Context, *audit.Event) error { return errors.New("disk full") }

// TestStoreOutages_FailClosedWithDiagnostics: a reset token store outage
// is answered with 503 rather than "invalid token", and the operator log
// names the failing store and what to check.
func TestStoreOutages_FailClosedWithDiagnostics(t *testing.T) {
	log := &recordingLogger{}
	users := identity.NewMemoryUserStore()
	h := NewHandler(Config{UserStore: users, SessionStore: identity.NewMemorySessionStore(),
		ResetTokenStore: brokenResetStore{}, Logger: log, Audit: brokenLedger{}})
	mux := http.NewServeMux()
	h.RegisterRoutes(mux)

	rec := httptest.NewRecorder()
	mux.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/reset-password?token=abc", nil))
	if rec.Code != http.StatusServiceUnavailable || rec.Header().Get("Retry-After") == "" {
		t.Fatalf("GET /reset-password with the token store down: %d", rec.Code)
	}
	resp := postFrom(mux, "192.0.2.7:1", "/reset-password", url.Values{"token": {"abc"}, "password": {"NewPassword1!"}, "password_confirm": {"NewPassword1!"}})
	if resp.StatusCode != http.StatusServiceUnavailable {
		t.Fatalf("POST /reset-password with the token store down: %d", resp.StatusCode)
	}
	if !log.has("ERROR", "unavailable (failing closed)", "connection refused", "AUTH_STATE_STORE", "/readyz") {
		t.Fatalf("no actionable diagnostic logged: %q", log.lines)
	}
	if !log.has("ERROR", "audit event not persisted", "disk full", "audit verify") {
		t.Fatalf("audit write failure not logged: %q", log.lines)
	}
}

// TestAuditEvents_CarrySourceAndOutcome checks the fields the durable
// audit trail relies on.
func TestAuditEvents_CarrySourceAndOutcome(t *testing.T) {
	ledger := audit.NewMemoryLedger()
	h := NewHandler(Config{UserStore: identity.NewMemoryUserStore(), SessionStore: identity.NewMemorySessionStore(),
		ResetTokenStore: identity.NewMemoryResetTokenStore(), Audit: ledger})
	mux := http.NewServeMux()
	h.RegisterRoutes(mux)
	postFrom(mux, "192.0.2.8:1", "/login", url.Values{"email": {"nobody@example.com"}, "password": {"whatever-pass"}})
	evs, _ := ledger.Query(context.Background(), audit.Filter{})
	if len(evs) == 0 {
		t.Fatal("no audit event recorded")
	}
	ev := evs[0]
	if ev.Source != AuditSource || ev.Status != audit.OutcomeFailure || ev.Action == "" || ev.Timestamp.IsZero() || ev.IPAddress == "" || ev.Hash == "" {
		t.Fatalf("event missing fields: %+v", ev)
	}
}
