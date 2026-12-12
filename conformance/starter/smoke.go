package starter

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"github.com/krewire/krewire/model"
)

const smokeTimeout = 30 * time.Second

// shopClient talks to the running starter. Every host name resolves to it, so
// the test needs no DNS.
type shopClient struct {
	ctx  context.Context
	port string
	http *http.Client
}

type response struct {
	status int
	body   []byte
}

func newClient(ctx context.Context, addr string) *shopClient {
	_, port, _ := net.SplitHostPort(addr)
	dial := func(ctx context.Context, network, _ string) (net.Conn, error) {
		return (&net.Dialer{}).DialContext(ctx, network, addr)
	}
	return &shopClient{ctx: ctx, port: port, http: &http.Client{Timeout: 10 * time.Second,
		Transport:     &http.Transport{DialContext: dial},
		CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}}
}

func (c *shopClient) do(method, host, path, token string, body []byte) (response, error) {
	req, err := http.NewRequestWithContext(c.ctx, method, "http://"+host+":"+c.port+path, bytes.NewReader(body))
	if err != nil {
		return response{}, err
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Accept", "application/json, text/html;q=0.9")
	if token != "" {
		req.Header.Set("Authorization", "Bearer "+token)
	}
	res, err := c.http.Do(req)
	if err != nil {
		return response{}, err
	}
	defer res.Body.Close()
	b, err := io.ReadAll(io.LimitReader(res.Body, 4<<20))
	return response{res.StatusCode, b}, err
}

// expect calls do and checks the status and a fragment of the body.
func (c *shopClient) expect(method, host, path, token string, body []byte, status int, fragment string) (response, error) {
	res, err := c.do(method, host, path, token, body)
	if err == nil && (res.status != status || !bytes.Contains(res.body, []byte(fragment))) {
		err = fmt.Errorf("%s %s%s = %d %.200q, want %d containing %q", method, host, path, res.status, res.body, status, fragment)
	}
	return res, err
}

func (c *shopClient) token(user string) (string, error) {
	res, err := c.expect("POST", site, "/dev/token/"+user, "", nil, 200, "token")
	if err != nil {
		return "", err
	}
	var out struct{ Token string }
	if err := json.Unmarshal(res.body, &out); err != nil || out.Token == "" {
		return "", fmt.Errorf("no token for %s: %v", user, err)
	}
	return out.Token, nil
}

// Hosts of the probes.
const (
	site  = "localhost"
	store = "demo.localhost"
)

// smoke starts the built binary and walks through a purchase.
func (r *run) smoke() {
	var (
		c    *shopClient
		cmd  *exec.Cmd
		logs = &syncBuffer{}
		done = make(chan error, 1)
	)
	r.gate("start", model.GateTypeTest, "the binary starts with no external service", "GET /healthz", func() (string, error) {
		addr, err := freeAddr()
		if err != nil {
			return "", err
		}
		_, port, _ := net.SplitHostPort(addr)
		cmd = exec.CommandContext(r.ctx, filepath.Join(r.out, Project))
		cmd.Dir = r.o.Dir // not the source tree: everything it needs is embedded
		cmd.Env = append(append([]string{}, r.offlineEnv...), "APP_ENV=local", "ADDR="+addr, "PUBLIC_URL=http://localhost:"+port,
			"PAYMENT_PROVIDER=fake", "UPLOAD_DIR="+filepath.Join(r.o.Dir, "uploads"))
		cmd.Stdout, cmd.Stderr = logs, logs
		if err := cmd.Start(); err != nil {
			return "", err
		}
		go func() { done <- cmd.Wait() }()
		c = newClient(r.ctx, addr)
		for deadline := time.Now().Add(smokeTimeout); ; time.Sleep(50 * time.Millisecond) {
			res, err := c.do("GET", site, "/healthz", "", nil)
			if err == nil && res.status == 200 && bytes.Contains(res.body, []byte(`"fake"`)) {
				return "", nil
			}
			select {
			case werr := <-done:
				return logs.String(), fmt.Errorf("exited during start-up: %v", werr)
			default:
			}
			if time.Now().After(deadline) {
				return logs.String(), fmt.Errorf("not healthy after %s: %v", smokeTimeout, err)
			}
		}
	})
	if cmd != nil && cmd.Process != nil {
		defer func() { _ = cmd.Process.Kill() }()
	}
	for _, p := range r.probes() {
		r.gate("probe."+p.id, model.GateTypeTest, p.desc, "HTTP", func() (string, error) { return "", p.run(c) })
	}
	r.gate("shutdown", model.GateTypeTest, "an interrupt stops the server cleanly", "SIGINT", func() (string, error) {
		if err := cmd.Process.Signal(os.Interrupt); err != nil {
			return "", err
		}
		select {
		case err := <-done:
			if err == nil && !strings.Contains(logs.String(), "stopped cleanly") {
				err = errors.New("exited without a clean shutdown")
			}
			if err != nil {
				return logs.String(), err
			}
			return "", nil
		case <-time.After(15 * time.Second):
			return logs.String(), errors.New("still running 15s after an interrupt")
		}
	})
}

type syncBuffer struct {
	mu sync.Mutex
	b  bytes.Buffer
}

func (s *syncBuffer) Write(p []byte) (int, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.b.Write(p)
}

func (s *syncBuffer) String() string {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.b.String()
}

func freeAddr() (string, error) {
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		return "", err
	}
	defer ln.Close()
	return ln.Addr().String(), nil
}
