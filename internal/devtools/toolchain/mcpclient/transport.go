package mcpclient

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os/exec"
	"strings"
	"sync"
	"time"

	"pkg.krewire.com/go/internal/devtools/toolchain/sandbox"
)

// message is a JSON-RPC 2.0 request, notification, or response.
type message struct {
	JSONRPC string          `json:"jsonrpc"`
	ID      json.RawMessage `json:"id,omitempty"`
	Method  string          `json:"method,omitempty"`
	Params  json.RawMessage `json:"params,omitempty"`
	Result  json.RawMessage `json:"result,omitempty"`
	Error   *rpcError       `json:"error,omitempty"`
}

type rpcError struct {
	Code    int    `json:"code"`
	Message string `json:"message"`
}

// transport moves JSON-RPC messages. send delivers one message; incoming
// messages (responses and server notifications) go to the deliver callback
// given at construction. done is closed when the transport is unusable.
type transport interface {
	send(ctx context.Context, msg []byte) error
	setProtocolVersion(v string)
	close() error
	done() <-chan struct{}
	err() error
}

// ---- stdio ----

type stdioTransport struct {
	cmd     *exec.Cmd
	stdin   io.WriteCloser
	wmu     sync.Mutex
	doneCh  chan struct{}
	exited  chan struct{} // closed once the process is reaped and its group killed
	once    sync.Once
	failure error
	stderr  *boundedBuffer
}

func newStdio(ctx context.Context, s ServerConfig, env []string, maxMsg int, deliver func([]byte)) (*stdioTransport, error) {
	cmd := exec.Command(s.Command, s.Args...)
	cmd.Dir, cmd.Env = s.Dir, env
	stdin, err := cmd.StdinPipe()
	if err != nil {
		return nil, err
	}
	stdout, err := cmd.StdoutPipe()
	if err != nil {
		return nil, err
	}
	t := &stdioTransport{cmd: cmd, stdin: stdin, doneCh: make(chan struct{}), exited: make(chan struct{}), stderr: &boundedBuffer{max: 8 << 10}}
	cmd.Stderr = t.stderr
	// A descendant holding stderr open must not block Wait after the leader exits.
	cmd.WaitDelay = stdioGrace
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	if err := sandbox.StartGroup(cmd); err != nil {
		return nil, err
	}
	go func() {
		r := bufio.NewReaderSize(stdout, 64<<10)
		for {
			line, err := readLine(r, maxMsg)
			if err != nil {
				t.fail(err)
				return
			}
			if len(bytes.TrimSpace(line)) > 0 {
				deliver(line)
			}
		}
	}()
	go func() {
		werr := cmd.Wait()
		sandbox.KillGroup(cmd) // descendants must not outlive the server
		t.fail(fmt.Errorf("server process exited: %v", werr))
		close(t.exited)
	}()
	return t, nil
}

var errTooLarge = errors.New("message exceeds max_response_bytes")

func readLine(r *bufio.Reader, max int) ([]byte, error) {
	var buf []byte
	for {
		chunk, err := r.ReadSlice('\n')
		buf = append(buf, chunk...)
		if len(buf) > max {
			return nil, errTooLarge
		}
		if err == nil {
			return buf, nil
		}
		if !errors.Is(err, bufio.ErrBufferFull) {
			return nil, err
		}
	}
}

func (t *stdioTransport) fail(err error) {
	t.once.Do(func() { t.failure = err; close(t.doneCh) })
}

func (t *stdioTransport) send(_ context.Context, msg []byte) error {
	select {
	case <-t.doneCh:
		return t.failure
	default:
	}
	t.wmu.Lock()
	defer t.wmu.Unlock()
	_, err := t.stdin.Write(append(msg, '\n'))
	return err
}

func (t *stdioTransport) setProtocolVersion(string) {}
func (t *stdioTransport) done() <-chan struct{}     { return t.doneCh }
func (t *stdioTransport) err() error                { <-t.doneCh; return t.failure }

// stdioGrace bounds each step of the stdio shutdown sequence.
const stdioGrace = 2 * time.Second

// close follows the MCP stdio shutdown sequence: close stdin, wait, then
// SIGTERM and finally SIGKILL the process group if the server does not exit.
func (t *stdioTransport) close() error {
	t.stdin.Close()
	select {
	case <-t.exited:
	case <-time.After(stdioGrace):
		sandbox.TerminateGroup(t.cmd)
		select {
		case <-t.exited:
		case <-time.After(stdioGrace):
			sandbox.KillGroup(t.cmd)
			<-t.exited
		}
	}
	t.fail(errors.New("closed"))
	return nil
}

type boundedBuffer struct {
	mu  sync.Mutex
	buf []byte
	max int
}

func (b *boundedBuffer) Write(p []byte) (int, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	b.buf = append(b.buf, p...)
	if len(b.buf) > b.max {
		b.buf = b.buf[len(b.buf)-b.max:]
	}
	return len(p), nil
}

func (b *boundedBuffer) String() string {
	b.mu.Lock()
	defer b.mu.Unlock()
	return string(b.buf)
}

// ---- Streamable HTTP ----

type httpTransport struct {
	url     string
	headers map[string]string
	client  *http.Client
	maxMsg  int
	deliver func([]byte)

	mu      sync.Mutex
	session string
	version string
	doneCh  chan struct{}
	once    sync.Once
	failure error
}

func newHTTP(s ServerConfig, headers map[string]string, maxMsg int, deliver func([]byte)) *httpTransport {
	return &httpTransport{url: s.URL, headers: headers, maxMsg: maxMsg, deliver: deliver, doneCh: make(chan struct{}),
		client: &http.Client{CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}}
}

func (t *httpTransport) setProtocolVersion(v string) { t.mu.Lock(); t.version = v; t.mu.Unlock() }
func (t *httpTransport) done() <-chan struct{}       { return t.doneCh }
func (t *httpTransport) err() error                  { <-t.doneCh; return t.failure }

func (t *httpTransport) fail(err error) {
	t.once.Do(func() { t.failure = err; close(t.doneCh) })
}

func (t *httpTransport) send(ctx context.Context, msg []byte) error {
	select {
	case <-t.doneCh:
		return t.failure
	default:
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, t.url, bytes.NewReader(msg))
	if err != nil {
		return err
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Accept", "application/json, text/event-stream")
	for k, v := range t.headers {
		req.Header.Set(k, v)
	}
	t.mu.Lock()
	if t.session != "" {
		req.Header.Set("Mcp-Session-Id", t.session)
	}
	if t.version != "" {
		req.Header.Set("MCP-Protocol-Version", t.version)
	}
	t.mu.Unlock()
	resp, err := t.client.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	if sid := resp.Header.Get("Mcp-Session-Id"); sid != "" {
		t.mu.Lock()
		t.session = sid
		t.mu.Unlock()
	}
	switch {
	case resp.StatusCode == http.StatusAccepted:
		return nil // notification or response accepted, no body
	case resp.StatusCode == http.StatusNotFound && t.session != "":
		t.fail(errors.New("session expired (HTTP 404)"))
		return t.failure
	case resp.StatusCode < 200 || resp.StatusCode > 299:
		body, _ := io.ReadAll(io.LimitReader(resp.Body, 512))
		return fmt.Errorf("HTTP %d: %s", resp.StatusCode, strings.TrimSpace(string(body)))
	}
	ct := resp.Header.Get("Content-Type")
	switch {
	case strings.HasPrefix(ct, "application/json"):
		body, err := io.ReadAll(io.LimitReader(resp.Body, int64(t.maxMsg)+1))
		if err != nil {
			return err
		}
		if len(body) > t.maxMsg {
			return errTooLarge
		}
		t.deliver(body)
		return nil
	case strings.HasPrefix(ct, "text/event-stream"):
		return t.readSSE(resp.Body)
	default:
		return fmt.Errorf("unexpected Content-Type %q", ct)
	}
}

// readSSE delivers every "message" event of a response stream until the
// server closes it.
func (t *httpTransport) readSSE(body io.Reader) error {
	r := bufio.NewReaderSize(body, 64<<10)
	var data []byte
	event := ""
	for {
		line, err := readLine(r, t.maxMsg)
		if err != nil {
			if errors.Is(err, io.EOF) {
				return nil
			}
			return err
		}
		s := strings.TrimRight(string(line), "\r\n")
		switch {
		case s == "":
			if len(data) > 0 && (event == "" || event == "message") {
				t.deliver(data)
			}
			data, event = nil, ""
		case strings.HasPrefix(s, "data:"):
			if len(data) > 0 {
				data = append(data, '\n')
			}
			data = append(data, strings.TrimPrefix(strings.TrimPrefix(s, "data:"), " ")...)
			if len(data) > t.maxMsg {
				return errTooLarge
			}
		case strings.HasPrefix(s, "event:"):
			event = strings.TrimSpace(strings.TrimPrefix(s, "event:"))
		}
	}
}

// close ends the session with HTTP DELETE when one was assigned.
func (t *httpTransport) close() error {
	t.mu.Lock()
	sid := t.session
	t.mu.Unlock()
	if sid != "" {
		ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
		defer cancel()
		if req, err := http.NewRequestWithContext(ctx, http.MethodDelete, t.url, nil); err == nil {
			req.Header.Set("Mcp-Session-Id", sid)
			for k, v := range t.headers {
				req.Header.Set(k, v)
			}
			if resp, err := t.client.Do(req); err == nil {
				resp.Body.Close()
			}
		}
	}
	t.fail(errors.New("closed"))
	return nil
}
