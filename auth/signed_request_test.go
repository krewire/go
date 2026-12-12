package auth

import (
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

func signed(t *testing.T, method, target, body, purpose string, keys KeySet, at time.Time) *http.Request {
	t.Helper()
	r := httptest.NewRequest(method, target, strings.NewReader(body))
	if err := SignRequest(r, []byte(body), purpose, RequestSigning{Keys: keys, Now: func() time.Time { return at }}); err != nil {
		t.Fatal(err)
	}
	return r
}

func verifyCfg(at time.Time) RequestSigning {
	return RequestSigning{Keys: KeySet{Current: keyA}, Replay: NewMemoryReplayStore(), Now: func() time.Time { return at }}
}

func TestVerifyRequest(t *testing.T) {
	body := `{"sku":"A1","qty":2}`
	k := KeySet{Current: keyA}
	cases := []struct {
		name   string
		req    func() *http.Request
		body   string
		at     time.Time
		cfg    func(RequestSigning) RequestSigning
		expect error
	}{
		{name: "valid", req: func() *http.Request { return signed(t, "POST", "/sync/products?x=1", body, "products", k, t0) }, body: body, at: t0},
		{name: "body byte changed", req: func() *http.Request { return signed(t, "POST", "/sync/products", body, "products", k, t0) }, body: strings.Replace(body, "2", "3", 1), at: t0, expect: ErrBadSignature},
		{name: "body byte appended", req: func() *http.Request { return signed(t, "POST", "/sync/products", body, "products", k, t0) }, body: body + " ", at: t0, expect: ErrBadSignature},
		{name: "path byte changed", req: func() *http.Request {
			r := signed(t, "POST", "/sync/products", body, "products", k, t0)
			r.URL.Path = "/sync/productz"
			return r
		}, body: body, at: t0, expect: ErrBadSignature},
		{name: "query changed", req: func() *http.Request {
			r := signed(t, "POST", "/sync/products?x=1", body, "products", k, t0)
			r.URL.RawQuery = "x=2"
			return r
		}, body: body, at: t0, expect: ErrBadSignature},
		{name: "method changed", req: func() *http.Request {
			r := signed(t, "POST", "/sync/products", body, "products", k, t0)
			r.Method = "PUT"
			return r
		}, body: body, at: t0, expect: ErrBadSignature},
		{name: "other purpose", req: func() *http.Request { return signed(t, "POST", "/sync/products", body, "inbound", k, t0) }, body: body, at: t0, expect: ErrWrongPurpose},
		{name: "forged purpose header", req: func() *http.Request {
			r := signed(t, "POST", "/sync/products", body, "products", k, t0)
			r.Header.Set(HeaderSignPurpose, "inbound")
			r.Header.Set(HeaderSignNonce, "other")
			return r
		}, body: body, at: t0, expect: ErrBadSignature},
		{name: "within skew", req: func() *http.Request { return signed(t, "POST", "/p", body, "products", k, t0) }, body: body, at: t0.Add(DefaultMaxSkew)},
		{name: "too old", req: func() *http.Request { return signed(t, "POST", "/p", body, "products", k, t0) }, body: body, at: t0.Add(DefaultMaxSkew + time.Second), expect: ErrStaleTimestamp},
		{name: "from the future", req: func() *http.Request { return signed(t, "POST", "/p", body, "products", k, t0) }, body: body, at: t0.Add(-DefaultMaxSkew - time.Second), expect: ErrStaleTimestamp},
		{name: "custom skew", req: func() *http.Request { return signed(t, "POST", "/p", body, "products", k, t0) }, body: body, at: t0.Add(11 * time.Second),
			cfg: func(c RequestSigning) RequestSigning { c.MaxSkew = 10 * time.Second; return c }, expect: ErrStaleTimestamp},
		{name: "missing headers", req: func() *http.Request { return httptest.NewRequest("POST", "/p", nil) }, at: t0, expect: ErrMalformed},
		{name: "not configured", req: func() *http.Request { return signed(t, "POST", "/p", body, "products", k, t0) }, body: body, at: t0,
			cfg: func(c RequestSigning) RequestSigning { c.Keys = KeySet{}; return c }, expect: ErrNotConfigured},
		{name: "no replay store", req: func() *http.Request { return signed(t, "POST", "/p", body, "products", k, t0) }, body: body, at: t0,
			cfg: func(c RequestSigning) RequestSigning { c.Replay = nil; return c }, expect: ErrNotConfigured},
		{name: "previous key in window", req: func() *http.Request { return signed(t, "POST", "/p", body, "products", KeySet{Current: keyB}, t0) }, body: body, at: t0,
			cfg: func(c RequestSigning) RequestSigning {
				c.Keys = KeySet{Current: keyA, Previous: keyB, PreviousUntil: t0.Add(time.Minute)}
				return c
			}},
		{name: "previous key after window", req: func() *http.Request { return signed(t, "POST", "/p", body, "products", KeySet{Current: keyB}, t0) }, body: body, at: t0,
			cfg: func(c RequestSigning) RequestSigning {
				c.Keys = KeySet{Current: keyA, Previous: keyB, PreviousUntil: t0}
				return c
			}, expect: ErrBadSignature},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			cfg := verifyCfg(tc.at)
			if tc.cfg != nil {
				cfg = tc.cfg(cfg)
			}
			err := VerifyRequest(tc.req(), []byte(tc.body), "products", cfg)
			if tc.expect == nil && err != nil || tc.expect != nil && !errors.Is(err, tc.expect) {
				t.Fatalf("err = %v, want %v", err, tc.expect)
			}
		})
	}
}

func TestVerifyRequestReplay(t *testing.T) {
	r := signed(t, "POST", "/inbound", "hi", "inbound", KeySet{Current: keyA}, t0)
	cfg := verifyCfg(t0)
	if err := VerifyRequest(r, []byte("hi"), "inbound", cfg); err != nil {
		t.Fatal(err)
	}
	if err := VerifyRequest(r, []byte("hi"), "inbound", cfg); !errors.Is(err, ErrReplayed) {
		t.Fatalf("replay = %v", err)
	}
}

func TestRequireSignedRequest(t *testing.T) {
	var reasons []Reason
	var mu sync.Mutex
	opts := SignedRequestOptions{MaxBody: 64, OnFailure: func(_ *http.Request, r Reason) {
		mu.Lock()
		reasons = append(reasons, r)
		mu.Unlock()
	}}
	var got string
	h := RequireSignedRequest("products", verifyCfg(t0), opts)(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		b, _ := io.ReadAll(r.Body)
		got = string(b)
	}))
	r := signed(t, "POST", "/sync", "payload", "products", KeySet{Current: keyA}, t0)
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, r)
	if rec.Code != 200 || got != "payload" {
		t.Fatalf("valid: code %d body %q", rec.Code, got)
	}

	got = ""
	r = signed(t, "POST", "/sync", "payload", "products", KeySet{Current: keyA}, t0)
	r.Body = io.NopCloser(strings.NewReader("paylOad"))
	rec = httptest.NewRecorder()
	h.ServeHTTP(rec, r)
	if rec.Code != 401 || got != "" || !strings.Contains(rec.Body.String(), `"reason":"bad_signature"`) {
		t.Fatalf("tampered: code %d handler saw %q body %s", rec.Code, got, rec.Body)
	}
	if strings.Contains(rec.Body.String(), string(keyA)) || strings.Contains(rec.Body.String(), "paylOad") {
		t.Fatal("failure body echoes secrets or payload")
	}

	big := strings.Repeat("x", 65)
	rec = httptest.NewRecorder()
	h.ServeHTTP(rec, signed(t, "POST", "/sync", big, "products", KeySet{Current: keyA}, t0))
	if rec.Code != http.StatusRequestEntityTooLarge || got != "" {
		t.Fatalf("oversized: %d", rec.Code)
	}

	rec = httptest.NewRecorder()
	RequireSignedRequest("products", RequestSigning{}, opts)(h).ServeHTTP(rec, signed(t, "POST", "/sync", "p", "products", KeySet{Current: keyA}, t0))
	if rec.Code != http.StatusServiceUnavailable || !strings.Contains(rec.Body.String(), "not_configured") {
		t.Fatalf("not configured: %d %s", rec.Code, rec.Body)
	}
	if want := []Reason{ReasonBadSignature, ReasonBodyTooLarge, ReasonNotConfigured}; len(reasons) != 3 || reasons[0] != want[0] || reasons[1] != want[1] || reasons[2] != want[2] {
		t.Fatalf("audit reasons = %v", reasons)
	}
}

func TestReplayStoreConcurrent(t *testing.T) {
	s := NewMemoryReplayStore()
	until := time.Now().Add(time.Minute)
	var fresh atomic.Int32
	var wg sync.WaitGroup
	for i := 0; i < 64; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			if !s.Seen("jti-1", until) {
				fresh.Add(1)
			}
		}()
	}
	wg.Wait()
	if fresh.Load() != 1 {
		t.Fatalf("%d goroutines saw a fresh id, want 1", fresh.Load())
	}
	if !s.Seen("", until) {
		t.Fatal("empty id must count as seen")
	}
}

func TestReplayStoreExpiryAndCapacity(t *testing.T) {
	now := t0
	s := &MemoryReplayStore{entries: map[string]time.Time{}, capacity: 2, now: clock(&now)}
	if s.Seen("a", now.Add(time.Second)) || s.Seen("b", now.Add(time.Second)) {
		t.Fatal("fresh ids reported seen")
	}
	if !s.Seen("c", now.Add(time.Second)) {
		t.Fatal("full store must fail closed")
	}
	now = now.Add(time.Second)
	if s.Seen("a", now.Add(time.Second)) || s.Len() != 1 {
		t.Fatalf("expired ids must be evicted and reusable, len %d", s.Len())
	}
}
