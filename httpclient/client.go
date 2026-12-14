// Package httpclient provides a fluent, resilient, pure-Go HTTP client with
// retry, circuit breaker, middleware, and fake/stub testing support.
package httpclient

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
	"sync"
	"time"

	"github.com/krewire/krewire/resilience"
)

// Middleware wraps an http.RoundTripper.
type Middleware func(http.RoundTripper) http.RoundTripper

// Option configures a Client.
type Option func(*Client)

// Client is a fluent HTTP client built over net/http.
type Client struct {
	baseURL     string
	httpClient  *http.Client
	headers     http.Header
	retryOpts   *resilience.RetryOptions
	breaker     *resilience.CircuitBreaker
	middlewares []Middleware
}

// New constructs a Client with the given options.
func New(opts ...Option) *Client {
	c := &Client{
		httpClient: &http.Client{Timeout: 30 * time.Second},
		headers:    make(http.Header),
	}
	for _, opt := range opts {
		if opt != nil {
			opt(c)
		}
	}
	if c.httpClient.Transport == nil {
		c.httpClient.Transport = http.DefaultTransport
	}
	rt := c.httpClient.Transport
	for i := len(c.middlewares) - 1; i >= 0; i-- {
		rt = c.middlewares[i](rt)
	}
	c.httpClient.Transport = rt
	return c
}

// WithBaseURL sets a base URL prepended to relative request paths.
func WithBaseURL(base string) Option {
	return func(c *Client) { c.baseURL = strings.TrimRight(base, "/") }
}

// WithTimeout sets the underlying http.Client timeout.
func WithTimeout(d time.Duration) Option {
	return func(c *Client) { c.httpClient.Timeout = d }
}

// WithHeader sets a default header sent with every request.
func WithHeader(key, value string) Option {
	return func(c *Client) { c.headers.Set(key, value) }
}

// WithBearerToken sets the Authorization: Bearer <token> header.
func WithBearerToken(token string) Option {
	return WithHeader("Authorization", "Bearer "+token)
}

// WithTransport sets a custom http.RoundTripper (e.g. sec.NewSafeTransport or observe.Transport).
func WithTransport(rt http.RoundTripper) Option {
	return func(c *Client) { c.httpClient.Transport = rt }
}

// WithRetry enables automatic retries on transport errors and 5xx responses.
func WithRetry(opts resilience.RetryOptions) Option {
	return func(c *Client) { c.retryOpts = &opts }
}

// WithCircuitBreaker wraps requests in a resilience.CircuitBreaker.
func WithCircuitBreaker(cb *resilience.CircuitBreaker) Option {
	return func(c *Client) { c.breaker = cb }
}

// WithMiddleware appends a RoundTripper middleware.
func WithMiddleware(mw Middleware) Option {
	return func(c *Client) {
		if mw != nil {
			c.middlewares = append(c.middlewares, mw)
		}
	}
}

// Request builds an HTTP request fluently.
type Request struct {
	client  *Client
	method  string
	path    string
	headers http.Header
	query   url.Values
	body    []byte
	err     error
}

// R starts a new fluent Request builder.
func (c *Client) R() *Request {
	return &Request{
		client:  c,
		headers: c.headers.Clone(),
		query:   make(url.Values),
	}
}

// Method sets the HTTP method and path.
func (r *Request) Method(method, path string) *Request {
	r.method = method
	r.path = path
	return r
}

// WithHeader sets a header on this request.
func (r *Request) WithHeader(key, value string) *Request {
	r.headers.Set(key, value)
	return r
}

// WithQuery adds a query parameter to this request.
func (r *Request) WithQuery(key, value string) *Request {
	r.query.Add(key, value)
	return r
}

// WithBody sets raw request body bytes.
func (r *Request) WithBody(contentType string, body []byte) *Request {
	r.body = body
	if contentType != "" {
		r.headers.Set("Content-Type", contentType)
	}
	return r
}

// WithJSON marshals v as JSON and sets Content-Type: application/json.
func (r *Request) WithJSON(v any) *Request {
	b, err := json.Marshal(v)
	if err != nil {
		r.err = fmt.Errorf("httpclient: marshal json: %w", err)
		return r
	}
	return r.WithBody("application/json", b)
}

// Send executes the built request.
func (r *Request) Send(ctx context.Context) (*Response, error) {
	if r.err != nil {
		return nil, r.err
	}
	target := r.path
	if r.client.baseURL != "" && !strings.HasPrefix(target, "http://") && !strings.HasPrefix(target, "https://") {
		if !strings.HasPrefix(target, "/") {
			target = "/" + target
		}
		target = r.client.baseURL + target
	}
	if len(r.query) > 0 {
		sep := "?"
		if strings.Contains(target, "?") {
			sep = "&"
		}
		target += sep + r.query.Encode()
	}

	execOnce := func() (*Response, error) {
		var bodyReader io.Reader
		if r.body != nil {
			bodyReader = bytes.NewReader(r.body)
		}
		req, err := http.NewRequestWithContext(ctx, r.method, target, bodyReader)
		if err != nil {
			return nil, fmt.Errorf("httpclient: new request: %w", err)
		}
		req.Header = r.headers.Clone()

		resp, err := r.client.httpClient.Do(req)
		if err != nil {
			return nil, err
		}
		defer resp.Body.Close()

		data, err := io.ReadAll(resp.Body)
		if err != nil {
			return nil, fmt.Errorf("httpclient: read body: %w", err)
		}
		out := &Response{
			StatusCode: resp.StatusCode,
			Header:     resp.Header.Clone(),
			Body:       data,
		}
		return out, nil
	}

	var lastResp *Response
	run := func(runCtx context.Context) error {
		resp, err := execOnce()
		if err != nil {
			return err
		}
		lastResp = resp
		if r.client.retryOpts != nil && resp.StatusCode >= 500 {
			return fmt.Errorf("httpclient: server status %d", resp.StatusCode)
		}
		return nil
	}

	var callErr error
	if r.client.breaker != nil {
		callErr = r.client.breaker.Do(ctx, func(cbCtx context.Context) error {
			if r.client.retryOpts != nil {
				return resilience.Retry(cbCtx, *r.client.retryOpts, run)
			}
			return run(cbCtx)
		})
	} else if r.client.retryOpts != nil {
		callErr = resilience.Retry(ctx, *r.client.retryOpts, run)
	} else {
		callErr = run(ctx)
	}

	// If retries were exhausted on 5xx, return the last response alongside no transport error
	// when a response was actually received, or return the error if none.
	if callErr != nil && lastResp == nil {
		return nil, callErr
	}
	return lastResp, nil
}

// Get sends a GET request.
func (c *Client) Get(ctx context.Context, path string) (*Response, error) {
	return c.R().Method(http.MethodGet, path).Send(ctx)
}

// Post sends a POST request with an optional JSON payload.
func (c *Client) Post(ctx context.Context, path string, jsonBody any) (*Response, error) {
	req := c.R().Method(http.MethodPost, path)
	if jsonBody != nil {
		req.WithJSON(jsonBody)
	}
	return req.Send(ctx)
}

// Put sends a PUT request with an optional JSON payload.
func (c *Client) Put(ctx context.Context, path string, jsonBody any) (*Response, error) {
	req := c.R().Method(http.MethodPut, path)
	if jsonBody != nil {
		req.WithJSON(jsonBody)
	}
	return req.Send(ctx)
}

// Patch sends a PATCH request with an optional JSON payload.
func (c *Client) Patch(ctx context.Context, path string, jsonBody any) (*Response, error) {
	req := c.R().Method(http.MethodPatch, path)
	if jsonBody != nil {
		req.WithJSON(jsonBody)
	}
	return req.Send(ctx)
}

// Delete sends a DELETE request.
func (c *Client) Delete(ctx context.Context, path string) (*Response, error) {
	return c.R().Method(http.MethodDelete, path).Send(ctx)
}

// Response wraps an HTTP response with convenience helpers.
type Response struct {
	StatusCode int
	Header     http.Header
	Body       []byte
}

// OK reports whether StatusCode is 200.
func (r *Response) OK() bool { return r.StatusCode == http.StatusOK }

// Successful reports whether StatusCode is in [200, 300).
func (r *Response) Successful() bool { return r.StatusCode >= 200 && r.StatusCode < 300 }

// Failed reports whether StatusCode >= 400.
func (r *Response) Failed() bool { return r.StatusCode >= 400 }

// String returns the response body as a string.
func (r *Response) String() string { return string(r.Body) }

// JSON unmarshals the response body into dst.
func (r *Response) JSON(dst any) error {
	return json.Unmarshal(r.Body, dst)
}

// FakeTransport is an in-memory http.RoundTripper for unit testing.
type FakeTransport struct {
	mu       sync.Mutex
	stubs    []stubRule
	requests []*http.Request
}

type stubRule struct {
	method string
	path   string
	fn     func(*http.Request) (*http.Response, error)
}

// NewFake creates a Client backed by a FakeTransport for testing.
func NewFake(opts ...Option) (*Client, *FakeTransport) {
	ft := &FakeTransport{}
	allOpts := append([]Option{WithTransport(ft)}, opts...)
	return New(allOpts...), ft
}

// Stub registers a static response for method + path substring match.
func (f *FakeTransport) Stub(method, pathMatch string, status int, body string) {
	f.StubFunc(method, pathMatch, func(req *http.Request) (*http.Response, error) {
		return &http.Response{
			StatusCode: status,
			Header:     make(http.Header),
			Body:       io.NopCloser(strings.NewReader(body)),
			Request:    req,
		}, nil
	})
}

// StubJSON registers a JSON response for method + path substring match.
func (f *FakeTransport) StubJSON(method, pathMatch string, status int, payload any) {
	b, _ := json.Marshal(payload)
	f.StubFunc(method, pathMatch, func(req *http.Request) (*http.Response, error) {
		h := make(http.Header)
		h.Set("Content-Type", "application/json")
		return &http.Response{
			StatusCode: status,
			Header:     h,
			Body:       io.NopCloser(bytes.NewReader(b)),
			Request:    req,
		}, nil
	})
}

// StubFunc registers a custom responder for method + path substring match.
func (f *FakeTransport) StubFunc(method, pathMatch string, fn func(*http.Request) (*http.Response, error)) {
	f.mu.Lock()
	f.stubs = append(f.stubs, stubRule{method: method, path: pathMatch, fn: fn})
	f.mu.Unlock()
}

// Requests returns all recorded *http.Request values.
func (f *FakeTransport) Requests() []*http.Request {
	f.mu.Lock()
	defer f.mu.Unlock()
	out := make([]*http.Request, len(f.requests))
	copy(out, f.requests)
	return out
}

// RoundTrip implements http.RoundTripper.
func (f *FakeTransport) RoundTrip(req *http.Request) (*http.Response, error) {
	f.mu.Lock()
	f.requests = append(f.requests, req)
	stubs := append([]stubRule(nil), f.stubs...)
	f.mu.Unlock()

	for _, s := range stubs {
		if (s.method == "" || strings.EqualFold(s.method, req.Method)) &&
			(s.path == "" || strings.Contains(req.URL.String(), s.path)) {
			return s.fn(req)
		}
	}
	return &http.Response{
		StatusCode: http.StatusNotFound,
		Header:     make(http.Header),
		Body:       io.NopCloser(strings.NewReader("not stubbed")),
		Request:    req,
	}, nil
}
