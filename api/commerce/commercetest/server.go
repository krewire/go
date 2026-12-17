package commercetest

import (
	"bytes"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"sync"
	"testing"
)

// Request is one request received by Server.
type Request struct {
	Method string
	Path   string
	Header http.Header
	Body   []byte
}

// Server is a fake payment-provider HTTP API for adapter tests. Point the
// adapter's API base (for example MidtransConfig.APIBase, or the
// <PROVIDER>_API_BASE variable via Setenv) at URL, register the provider's
// wire format with Handle or JSON, and inject faults with Fail.
type Server struct {
	*httptest.Server

	mu       sync.Mutex
	mux      *http.ServeMux
	handlers map[string]http.HandlerFunc
	failures map[string][]int
	requests []Request
}

// NewServer starts a Server that is closed when t finishes.
func NewServer(t testing.TB) *Server {
	s := &Server{mux: http.NewServeMux(), handlers: map[string]http.HandlerFunc{}, failures: map[string][]int{}}
	s.Server = httptest.NewServer(http.HandlerFunc(s.serve))
	t.Cleanup(s.Close)
	return s
}

func (s *Server) serve(w http.ResponseWriter, r *http.Request) {
	body, _ := io.ReadAll(r.Body)
	r.Body = io.NopCloser(bytes.NewReader(body))
	s.mu.Lock()
	s.requests = append(s.requests, Request{Method: r.Method, Path: r.URL.Path, Header: r.Header.Clone(), Body: body})
	s.mu.Unlock()
	s.mux.ServeHTTP(w, r)
}

// Handle registers h for a net/http ServeMux pattern such as
// "GET /v2/{order_id}/status". Registering a pattern again replaces h.
func (s *Server) Handle(pattern string, h http.HandlerFunc) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if _, ok := s.handlers[pattern]; !ok {
		s.mux.HandleFunc(pattern, func(w http.ResponseWriter, r *http.Request) { s.dispatch(pattern, w, r) })
	}
	s.handlers[pattern] = h
}

// JSON registers a fixed JSON response for pattern.
func (s *Server) JSON(pattern string, status int, body any) {
	s.Handle(pattern, func(w http.ResponseWriter, _ *http.Request) { WriteJSON(w, status, body) })
}

// Fail makes the next times requests matching pattern answer with status
// (for example 429 or 503) before the registered handler runs again.
func (s *Server) Fail(pattern string, status, times int) {
	s.mu.Lock()
	defer s.mu.Unlock()
	for range times {
		s.failures[pattern] = append(s.failures[pattern], status)
	}
}

func (s *Server) dispatch(pattern string, w http.ResponseWriter, r *http.Request) {
	s.mu.Lock()
	h := s.handlers[pattern]
	status := 0
	if q := s.failures[pattern]; len(q) > 0 {
		status, s.failures[pattern] = q[0], q[1:]
	}
	s.mu.Unlock()
	if status != 0 {
		WriteJSON(w, status, map[string]string{"error": http.StatusText(status)})
		return
	}
	h(w, r)
}

// Requests returns a copy of every request received so far.
func (s *Server) Requests() []Request {
	s.mu.Lock()
	defer s.mu.Unlock()
	return append([]Request(nil), s.requests...)
}

// Setenv sets the environment variable name (for example
// "MIDTRANS_API_BASE") to the server URL for the duration of t.
func (s *Server) Setenv(t testing.TB, name string) {
	t.Setenv(name, s.URL)
}

// WriteJSON writes body as a JSON response with status.
func WriteJSON(w http.ResponseWriter, status int, body any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(body)
}
