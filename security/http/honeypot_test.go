package sec

import (
	"bytes"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
	"time"
)

func TestHoneypot_FormFieldModes(t *testing.T) {
	var logBuf bytes.Buffer
	logger := slog.New(slog.NewTextHandler(&logBuf, nil))

	for _, tc := range []struct {
		name       string
		action     BotAction
		wantCode   int
		wantCalled bool
	}{
		{"block", BotActionBlock, http.StatusForbidden, false},
		{"silent", BotActionSilent, http.StatusOK, false},
		{"log", BotActionLog, http.StatusCreated, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			called := false
			mw := Honeypot(WithHoneypotAction(tc.action), WithHoneypotLogger(logger))
			h := mw(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				called = true
				if tc.action == BotActionLog {
					if _, ok := BotEventFrom(r.Context()); !ok {
						t.Error("expected BotEvent in context for BotActionLog")
					}
				}
				w.WriteHeader(http.StatusCreated)
			}))

			form := url.Values{DefaultHoneypotField: {"https://spam.example"}, "name": {"Bot"}}
			req := httptest.NewRequest(http.MethodPost, "/contact", strings.NewReader(form.Encode()))
			req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
			rec := httptest.NewRecorder()
			h.ServeHTTP(rec, req)

			if rec.Code != tc.wantCode || called != tc.wantCalled {
				t.Errorf("code=%d want=%d, called=%v want=%v", rec.Code, tc.wantCode, called, tc.wantCalled)
			}
		})
	}
}

func TestHoneypot_JSONPreservesBody(t *testing.T) {
	mw := Honeypot(WithHoneypotField("hp"), WithHoneypotAction(BotActionBlock))
	var gotBody string
	h := mw(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		b, _ := io.ReadAll(r.Body)
		gotBody = string(b)
		w.WriteHeader(http.StatusOK)
	}))

	clean := `{"email":"user@example.com","hp":""}`
	req := httptest.NewRequest(http.MethodPost, "/api/signup", strings.NewReader(clean))
	req.Header.Set("Content-Type", "application/json")
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK || gotBody != clean {
		t.Fatalf("clean JSON failed: code=%d body=%q", rec.Code, gotBody)
	}

	spam := `{"email":"bot@example.com","hp":"filled"}`
	reqSpam := httptest.NewRequest(http.MethodPost, "/api/signup", strings.NewReader(spam))
	reqSpam.Header.Set("Content-Type", "application/json")
	recSpam := httptest.NewRecorder()
	h.ServeHTTP(recSpam, reqSpam)
	if recSpam.Code != http.StatusForbidden {
		t.Fatalf("spam JSON got %d, want 403", recSpam.Code)
	}
}

func TestHoneypot_SignedTimestamp(t *testing.T) {
	secret := []byte("super-secret-honeypot-key")
	mw := Honeypot(
		WithHoneypotTimestamp("rendered", 50*time.Millisecond),
		WithHoneypotSecret(secret),
		WithHoneypotAction(BotActionBlock),
	)
	h := mw(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusOK)
	}))

	// Too fast submission
	ts := HoneypotTimestamp(secret)
	fastForm := url.Values{"rendered": {ts}}
	reqFast := httptest.NewRequest(http.MethodPost, "/submit", strings.NewReader(fastForm.Encode()))
	reqFast.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	recFast := httptest.NewRecorder()
	h.ServeHTTP(recFast, reqFast)
	if recFast.Code != http.StatusForbidden {
		t.Fatalf("too-fast submit got %d, want 403", recFast.Code)
	}

	// Tampered timestamp
	tamperedForm := url.Values{"rendered": {"1.deadbeef"}}
	reqTampered := httptest.NewRequest(http.MethodPost, "/submit", strings.NewReader(tamperedForm.Encode()))
	reqTampered.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	recTampered := httptest.NewRecorder()
	h.ServeHTTP(recTampered, reqTampered)
	if recTampered.Code != http.StatusForbidden {
		t.Fatalf("tampered timestamp got %d, want 403", recTampered.Code)
	}

	// Wait past MinSubmitTime and submit
	time.Sleep(60 * time.Millisecond)
	reqOK := httptest.NewRequest(http.MethodPost, "/submit", strings.NewReader(fastForm.Encode()))
	reqOK.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	recOK := httptest.NewRecorder()
	h.ServeHTTP(recOK, reqOK)
	if recOK.Code != http.StatusOK {
		t.Fatalf("valid delayed submit got %d, want 200", recOK.Code)
	}
}
