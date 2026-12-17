package handoff

import (
	"context"
	"errors"
	"net"
	"net/http"
	"time"
)

// HTTPServer serves an http.Server on a handoff listener and drains it
// without losing connections accepted during the handoff.
type HTTPServer struct {
	*http.Server
	ln   net.Listener
	done chan error
}

// ServeHTTP starts srv.Serve(ln) in a goroutine.
func ServeHTTP(srv *http.Server, ln net.Listener) *HTTPServer {
	s := &HTTPServer{Server: srv, ln: ln, done: make(chan error, 1)}
	go func() { s.done <- srv.Serve(ln) }()
	return s
}

// acceptSettle bounds the wait for an accept loop to observe the close.
const acceptSettle = time.Second

// Drain stops accepting and shuts down gracefully (HAND-4). It closes the
// listener first and waits for Serve to return, so every connection the
// accept loop already took is tracked before Shutdown counts active
// connections; calling Shutdown directly can exit while a just-accepted
// connection is still untracked, which the client sees as EOF.
func (s *HTTPServer) Drain(ctx context.Context) error {
	s.ln.Close()
	select {
	case <-s.done:
	case <-time.After(acceptSettle):
	case <-ctx.Done():
	}
	err := s.Shutdown(ctx)
	if errors.Is(err, http.ErrServerClosed) {
		return nil
	}
	return err
}
