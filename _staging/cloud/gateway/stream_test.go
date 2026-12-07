package gateway

import (
	"bufio"
	"context"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

// A workload's SSE stream must outlive the server's WriteTimeout as long as
// it keeps sending events.
func TestRouter_StreamOutlivesServerWriteTimeout(t *testing.T) {
	const events = 4
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/event-stream")
		flusher := w.(http.Flusher)
		for i := 1; i <= events; i++ {
			time.Sleep(350 * time.Millisecond) // each gap exceeds WriteTimeout
			fmt.Fprintf(w, "data: event %d\n\n", i)
			flusher.Flush()
		}
	}))
	defer upstream.Close()

	r := NewRouterWithOptions(RouterOptions{BaseDomain: "krewire.dev", DisableRateLimit: true})
	defer r.Close()
	r.Register("stream.krewire.dev", upstream.Listener.Addr().(*net.TCPAddr).Port)

	edge := httptest.NewUnstartedServer(r)
	edge.Config.WriteTimeout = 300 * time.Millisecond
	edge.Start()
	defer edge.Close()

	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	req, _ := http.NewRequestWithContext(ctx, "GET", edge.URL+"/events", nil)
	req.Host = "stream.krewire.dev"
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatalf("request: %v", err)
	}
	defer resp.Body.Close()

	var got []string
	sc := bufio.NewScanner(resp.Body)
	for sc.Scan() {
		if line, ok := strings.CutPrefix(sc.Text(), "data: "); ok {
			got = append(got, line)
		}
	}
	if len(got) != events || got[events-1] != fmt.Sprintf("event %d", events) {
		t.Fatalf("stream was cut after %d of %d events: %v (err %v)", len(got), events, got, sc.Err())
	}
}

// A long download that keeps making progress is not cut either, and the
// wrapper keeps the body intact.
func TestRouter_LongDownloadOutlivesServerWriteTimeout(t *testing.T) {
	chunk := strings.Repeat("x", 64<<10)
	const chunks = 8
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/octet-stream")
		for i := 0; i < chunks; i++ {
			_, _ = io.WriteString(w, chunk)
			w.(http.Flusher).Flush()
			time.Sleep(100 * time.Millisecond)
		}
	}))
	defer upstream.Close()

	r := NewRouterWithOptions(RouterOptions{BaseDomain: "krewire.dev", DisableRateLimit: true})
	defer r.Close()
	r.Register("files.krewire.dev", upstream.Listener.Addr().(*net.TCPAddr).Port)

	edge := httptest.NewUnstartedServer(r)
	edge.Config.WriteTimeout = 250 * time.Millisecond
	edge.Start()
	defer edge.Close()

	req, _ := http.NewRequest("GET", edge.URL+"/big.bin", nil)
	req.Host = "files.krewire.dev"
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatalf("request: %v", err)
	}
	defer resp.Body.Close()
	n, err := io.Copy(io.Discard, resp.Body)
	if err != nil || n != int64(len(chunk)*chunks) {
		t.Fatalf("download cut: got %d of %d bytes (err %v)", n, len(chunk)*chunks, err)
	}
}

// With a negative StreamWriteTimeout the router leaves the server's
// WriteTimeout alone, which cuts the same stream.
func TestRouter_StreamWriteTimeoutCanBeDisabled(t *testing.T) {
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		for i := 1; i <= 4; i++ {
			time.Sleep(200 * time.Millisecond)
			fmt.Fprintf(w, "data: event %d\n\n", i)
			w.(http.Flusher).Flush()
		}
	}))
	defer upstream.Close()

	r := NewRouterWithOptions(RouterOptions{BaseDomain: "krewire.dev", DisableRateLimit: true, StreamWriteTimeout: -1})
	defer r.Close()
	r.Register("stream.krewire.dev", upstream.Listener.Addr().(*net.TCPAddr).Port)

	edge := httptest.NewUnstartedServer(r)
	edge.Config.WriteTimeout = 300 * time.Millisecond
	edge.Start()
	defer edge.Close()

	req, _ := http.NewRequest("GET", edge.URL+"/", nil)
	req.Host = "stream.krewire.dev"
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		return // cut before the headers: also the expected outcome
	}
	defer resp.Body.Close()
	body, _ := io.ReadAll(resp.Body)
	if strings.Count(string(body), "data: ") == 4 {
		t.Fatalf("expected the server WriteTimeout to cut the stream, got the full body")
	}
}
