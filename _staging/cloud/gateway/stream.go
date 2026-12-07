package gateway

import (
	"net/http"
	"time"
)

// DefaultStreamWriteTimeout bounds each write of a proxied workload response.
const DefaultStreamWriteTimeout = 30 * time.Second

// deadlineWriter pushes the connection's write deadline forward before every
// write and flush of a proxied response. The server's WriteTimeout is a fixed
// budget for the whole response, which cut workload SSE streams and long
// downloads; with this wrapper a response may run as long as it keeps making
// progress, while a client that stops reading still times out after
// `timeout` on a single write.
type deadlineWriter struct {
	http.ResponseWriter
	rc      *http.ResponseController
	timeout time.Duration
}

func newDeadlineWriter(w http.ResponseWriter, timeout time.Duration) *deadlineWriter {
	return &deadlineWriter{ResponseWriter: w, rc: http.NewResponseController(w), timeout: timeout}
}

// extend ignores http.ErrNotSupported (for example a ResponseRecorder).
func (d *deadlineWriter) extend() {
	_ = d.rc.SetWriteDeadline(time.Now().Add(d.timeout))
}

func (d *deadlineWriter) WriteHeader(code int) {
	d.extend()
	d.ResponseWriter.WriteHeader(code)
}

func (d *deadlineWriter) Write(p []byte) (int, error) {
	d.extend()
	return d.ResponseWriter.Write(p)
}

// FlushError lets http.ResponseController (used by httputil.ReverseProxy)
// flush through the wrapper and see flush errors.
func (d *deadlineWriter) FlushError() error {
	d.extend()
	return d.rc.Flush()
}

// Flush implements http.Flusher.
func (d *deadlineWriter) Flush() { _ = d.FlushError() }

// Unwrap exposes the underlying writer to http.ResponseController, so
// hijacking for protocol upgrades keeps working.
func (d *deadlineWriter) Unwrap() http.ResponseWriter { return d.ResponseWriter }
