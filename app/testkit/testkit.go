package testkit

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"pkg.krewire.com/go/app"
	krewtest "pkg.krewire.com/go/devtools/krewtest"
)

// Client wraps a booted Krewire Framework Application for testing with Krewire Test.
type Client struct {
	t       *testing.T
	app     *krewire.Application
	headers map[string]string
}

// New boots app (failing t on boot error) and returns a test Client.
func New(t *testing.T, app *krewire.Application) *Client {
	t.Helper()
	if err := app.Boot(context.Background()); err != nil {
		t.Fatalf("boot framework app: %v", err)
	}
	return &Client{t: t, app: app, headers: make(map[string]string)}
}

// Describe delegates to krewtest.Describe for BDD-style test grouping.
func Describe(t *testing.T, name string, fn func(s *krewtest.Suite)) {
	t.Helper()
	krewtest.Describe(t, name, fn)
}

// WithHeader returns a shallow copy of Client with an extra default request header.
func (c *Client) WithHeader(k, v string) *Client {
	next := make(map[string]string, len(c.headers)+1)
	for hk, hv := range c.headers {
		next[hk] = hv
	}
	next[k] = v
	return &Client{t: c.t, app: c.app, headers: next}
}

// Get performs an HTTP GET against path on the application and returns the recorder.
func (c *Client) Get(path string) *httptest.ResponseRecorder {
	c.t.Helper()
	return c.Do(http.MethodGet, path, nil)
}

// PostJSON performs an HTTP POST with JSON payload against path.
func (c *Client) PostJSON(path string, payload any) *httptest.ResponseRecorder {
	c.t.Helper()
	raw, err := json.Marshal(payload)
	if err != nil {
		c.t.Fatalf("marshal json: %v", err)
	}
	req := httptest.NewRequest(http.MethodPost, path, bytes.NewReader(raw))
	req.Header.Set("Content-Type", "application/json")
	for k, v := range c.headers {
		req.Header.Set(k, v)
	}
	rec := httptest.NewRecorder()
	c.app.ServeHTTP(rec, req)
	return rec
}

// Do executes an arbitrary HTTP request against the Framework application.
func (c *Client) Do(method, path string, body []byte) *httptest.ResponseRecorder {
	c.t.Helper()
	var rdr *bytes.Reader
	if body != nil {
		rdr = bytes.NewReader(body)
	} else {
		rdr = bytes.NewReader(nil)
	}
	req := httptest.NewRequest(method, path, rdr)
	for k, v := range c.headers {
		req.Header.Set(k, v)
	}
	rec := httptest.NewRecorder()
	c.app.ServeHTTP(rec, req)
	return rec
}

// AssertStatus asserts the HTTP status code using Krewire Test expectations.
func (c *Client) AssertStatus(rec *httptest.ResponseRecorder, want int) {
	c.t.Helper()
	krewtest.Expect(c.t, rec.Code).ToEqual(want)
}

// AssertContains asserts the response body contains substr using Krewire Test expectations.
func (c *Client) AssertContains(rec *httptest.ResponseRecorder, substr string) {
	c.t.Helper()
	krewtest.Expect(c.t, strings.Contains(rec.Body.String(), substr)).ToBeTrue()
}
