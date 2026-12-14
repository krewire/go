package httpclient

import (
	"context"
	"io"
	"net/http"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/krewire/krewire/resilience"
)

func TestFakeClientAndJSON(t *testing.T) {
	client, fake := NewFake(
		WithBaseURL("https://api.example.com"),
		WithBearerToken("tok-123"),
	)
	fake.StubJSON(http.MethodPost, "/users", http.StatusCreated, map[string]any{"id": 9, "name": "Ada"})

	resp, err := client.Post(context.Background(), "/users", map[string]string{"name": "Ada"})
	if err != nil {
		t.Fatalf("Post: %v", err)
	}
	if !resp.Successful() || resp.StatusCode != http.StatusCreated {
		t.Fatalf("status = %d", resp.StatusCode)
	}
	var out struct {
		ID   int    `json:"id"`
		Name string `json:"name"`
	}
	if err := resp.JSON(&out); err != nil {
		t.Fatalf("JSON: %v", err)
	}
	if out.ID != 9 || out.Name != "Ada" {
		t.Fatalf("out = %+v", out)
	}
	reqs := fake.Requests()
	if len(reqs) != 1 || reqs[0].Header.Get("Authorization") != "Bearer tok-123" {
		t.Fatalf("unexpected recorded requests: %+v", reqs)
	}
}

func TestRetryOn5xx(t *testing.T) {
	var attempts atomic.Int32
	client, fake := NewFake(
		WithBaseURL("https://api.example.com"),
		WithRetry(resilience.RetryOptions{MaxAttempts: 3}),
	)
	fake.StubFunc(http.MethodGet, "/health", func(req *http.Request) (*http.Response, error) {
		n := attempts.Add(1)
		status := http.StatusServiceUnavailable
		body := "down"
		if n >= 3 {
			status = http.StatusOK
			body = "ok"
		}
		return &http.Response{
			StatusCode: status,
			Header:     make(http.Header),
			Body:       io.NopCloser(strings.NewReader(body)),
			Request:    req,
		}, nil
	})

	resp, err := client.Get(context.Background(), "/health")
	if err != nil {
		t.Fatalf("Get: %v", err)
	}
	if !resp.OK() || resp.String() != "ok" {
		t.Fatalf("resp = (%d, %q)", resp.StatusCode, resp.String())
	}
	if attempts.Load() != 3 {
		t.Fatalf("attempts = %d, want 3", attempts.Load())
	}
}
