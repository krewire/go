//go:build unix

package feasibility

import (
	"bufio"
	"context"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/http/httptrace"
	"os"
	"os/exec"
	"os/signal"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"syscall"
	"testing"
	"time"
)

const helperEnv = "KREWIRE_FEAS_HELPER"

func TestMain(m *testing.M) {
	switch os.Getenv(helperEnv) {
	case "inherit":
		f := os.NewFile(3, "listener")
		ln, err := net.FileListener(f)
		if err != nil {
			fmt.Fprintln(os.Stderr, err)
			os.Exit(2)
		}
		serve(ln, f, os.NewFile(4, "ready"))
		os.Exit(0)
	case "scm":
		serve(receiveListener(os.NewFile(3, "unix")), nil, os.NewFile(4, "ready"))
		os.Exit(0)
	}
	os.Exit(m.Run())
}

// receiveListener reads one listener descriptor sent with SCM_RIGHTS.
func receiveListener(f *os.File) net.Listener {
	c, err := net.FileConn(f)
	f.Close()
	if err != nil {
		panic(err)
	}
	defer c.Close()
	oob := make([]byte, syscall.CmsgSpace(4))
	_, oobn, _, _, err := c.(*net.UnixConn).ReadMsgUnix(make([]byte, 1), oob)
	if err != nil {
		panic(err)
	}
	msgs, err := syscall.ParseSocketControlMessage(oob[:oobn])
	if err != nil || len(msgs) != 1 {
		panic(fmt.Sprint("control message: ", err))
	}
	fds, err := syscall.ParseUnixRights(&msgs[0])
	if err != nil || len(fds) != 1 {
		panic(fmt.Sprint("unix rights: ", err))
	}
	lf := os.NewFile(uintptr(fds[0]), "listener")
	ln, err := net.FileListener(lf)
	lf.Close()
	if err != nil {
		panic(err)
	}
	return ln
}

// serve runs the prototype HTTP server. On SIGHUP it re-executes itself with
// the listener inherited (fd 3) and a readiness pipe (fd 4), waits for the
// successor to report ready, then drains and exits.
func serve(ln net.Listener, lf, ready *os.File) {
	pid := strconv.Itoa(os.Getpid())
	srv := &http.Server{Handler: http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		io.WriteString(w, pid)
	})}
	go srv.Serve(ln)
	sig := make(chan os.Signal, 1)
	signal.Notify(sig, syscall.SIGHUP, syscall.SIGTERM)
	ready.WriteString("ready\n")
	ready.Close()
	for s := range sig {
		if s == syscall.SIGHUP && lf != nil {
			if err := spawn("inherit", lf); err != nil {
				fmt.Fprintln(os.Stderr, "handoff failed:", err)
				continue
			}
		}
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		srv.Shutdown(ctx)
		cancel()
		return
	}
}

// spawn starts a helper with the given descriptor as fd 3 and blocks until it
// writes its readiness line on fd 4.
func spawn(mode string, fd3 *os.File) error {
	_, err := start(mode, fd3)
	return err
}

func start(mode string, fd3 *os.File) (*exec.Cmd, error) {
	r, w, err := os.Pipe()
	if err != nil {
		return nil, err
	}
	defer r.Close()
	cmd := exec.Command(os.Args[0], "-test.run=^$")
	cmd.Env = append(os.Environ(), helperEnv+"="+mode)
	cmd.Stderr = os.Stderr
	cmd.ExtraFiles = []*os.File{fd3, w}
	err = cmd.Start()
	w.Close()
	if err != nil {
		return nil, err
	}
	line := make(chan string, 1)
	go func() {
		s, _ := bufio.NewReader(r).ReadString('\n')
		line <- s
	}()
	select {
	case s := <-line:
		if s != "ready\n" {
			cmd.Process.Kill()
			return nil, errors.New("helper exited before ready")
		}
		return cmd, nil
	case <-time.After(10 * time.Second):
		cmd.Process.Kill()
		return nil, errors.New("readiness timeout")
	}
}

func listenFile(t *testing.T) (string, *os.File) {
	t.Helper()
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	f, err := ln.(*net.TCPListener).File()
	if err != nil {
		t.Fatal(err)
	}
	addr := ln.Addr().String()
	ln.Close() // the dup in f keeps the socket open
	return addr, f
}

type loadResult struct {
	ok, failed, reused, fresh atomic.Int64
	mu                        sync.Mutex
	pids                      map[string]int
}

// load issues keep-alive GET requests from c concurrent clients: n requests,
// or, when until is non-nil, at least n and then until it is closed.
func load(addr string, n, c int, lastPID func(string), until <-chan struct{}) *loadResult {
	res := &loadResult{pids: map[string]int{}}
	tr := &http.Transport{MaxIdleConnsPerHost: c}
	defer tr.CloseIdleConnections()
	client := &http.Client{Transport: tr, Timeout: 10 * time.Second}
	more := func(i int64) bool {
		if i <= int64(n) {
			return true
		}
		if until == nil {
			return false
		}
		select {
		case <-until:
			return false
		default:
			return true
		}
	}
	var next atomic.Int64
	var wg sync.WaitGroup
	for range c {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for more(next.Add(1)) {
				trace := &httptrace.ClientTrace{GotConn: func(i httptrace.GotConnInfo) {
					if i.Reused {
						res.reused.Add(1)
					} else {
						res.fresh.Add(1)
					}
				}}
				req, _ := http.NewRequestWithContext(httptrace.WithClientTrace(context.Background(), trace), "GET", "http://"+addr+"/", nil)
				resp, err := client.Do(req)
				if err != nil {
					res.failed.Add(1)
					continue
				}
				body, err := io.ReadAll(resp.Body)
				resp.Body.Close()
				if err != nil || resp.StatusCode != 200 {
					res.failed.Add(1)
					continue
				}
				res.ok.Add(1)
				res.mu.Lock()
				res.pids[string(body)]++
				res.mu.Unlock()
				if lastPID != nil {
					lastPID(string(body))
				}
			}
		}()
	}
	wg.Wait()
	return res
}

// TestInheritedListenerHandoff replaces the serving process three times
// while keep-alive clients send requests, and requires zero failures.
func TestInheritedListenerHandoff(t *testing.T) {
	addr, lf := listenFile(t)
	if _, err := start("inherit", lf); err != nil {
		t.Fatal(err)
	}
	lf.Close() // only the helper owns the socket now
	var current atomic.Value
	current.Store("")
	stop := make(chan struct{})
	reloads := make(chan time.Duration, 8)
	go func() { // reload three times, 150 ms apart, then stop the load
		defer close(stop)
		defer close(reloads)
		for range 3 {
			time.Sleep(150 * time.Millisecond)
			old := current.Load().(string)
			pid, _ := strconv.Atoi(old)
			if pid == 0 {
				continue
			}
			begin := time.Now()
			syscall.Kill(pid, syscall.SIGHUP)
			for current.Load().(string) == old && time.Since(begin) < 5*time.Second {
				time.Sleep(time.Millisecond)
			}
			reloads <- time.Since(begin)
		}
	}()
	res := load(addr, 4000, 4, func(p string) { current.Store(p) }, stop)
	last, _ := strconv.Atoi(current.Load().(string))
	syscall.Kill(last, syscall.SIGTERM)
	var lat []string
	for d := range reloads {
		lat = append(lat, d.Round(100*time.Microsecond).String())
	}
	t.Logf("ok=%d failed=%d conn-reuses=%d new-conns=%d generations=%d first-response-from-successor=[%s]",
		res.ok.Load(), res.failed.Load(), res.reused.Load(), res.fresh.Load(), len(res.pids), strings.Join(lat, " "))
	if res.failed.Load() != 0 {
		t.Fatalf("%d requests failed during handoff", res.failed.Load())
	}
	if len(res.pids) < 4 {
		t.Fatalf("no process replacement observed: %v", res.pids)
	}
}

// TestSCMRightsHandoff sends the listening socket to an unrelated process
// over a Unix domain socket (SCM_RIGHTS) instead of fork/exec inheritance.
func TestSCMRightsHandoff(t *testing.T) {
	addr, lf := listenFile(t)
	defer lf.Close()
	fds, err := syscall.Socketpair(syscall.AF_UNIX, syscall.SOCK_STREAM, 0)
	if err != nil {
		t.Fatal(err)
	}
	mine, theirs := os.NewFile(uintptr(fds[0]), "mine"), os.NewFile(uintptr(fds[1]), "theirs")
	done := make(chan error, 1)
	go func() {
		c, err := net.FileConn(mine)
		mine.Close()
		if err == nil {
			_, _, err = c.(*net.UnixConn).WriteMsgUnix([]byte{0}, syscall.UnixRights(int(lf.Fd())), nil)
			c.Close()
		}
		done <- err
	}()
	cmd, err := start("scm", theirs)
	theirs.Close()
	if err != nil {
		t.Fatal(err)
	}
	if err := <-done; err != nil {
		t.Fatal(err)
	}
	lf.Close()
	res := load(addr, 200, 2, nil, nil)
	cmd.Process.Signal(syscall.SIGTERM)
	cmd.Wait()
	if res.failed.Load() != 0 || res.pids[strconv.Itoa(cmd.Process.Pid)] != 200 {
		t.Fatalf("failed=%d pids=%v", res.failed.Load(), res.pids)
	}
}

// TestSteadyStateRSS samples the resident set of a plain net/http helper
// under steady keep-alive load (#170 baseline: 10-30 MB).
func TestSteadyStateRSS(t *testing.T) {
	if testing.Short() {
		t.Skip("measurement test")
	}
	addr, lf := listenFile(t)
	cmd, err := start("inherit", lf)
	lf.Close()
	if err != nil {
		t.Fatal(err)
	}
	defer func() { cmd.Process.Signal(syscall.SIGTERM); cmd.Wait() }()
	stop := make(chan struct{})
	go load(addr, 0, 8, nil, stop)
	time.Sleep(time.Second) // warm-up
	var samples []float64
	for range 12 {
		out, err := exec.Command("ps", "-o", "rss=", "-p", strconv.Itoa(cmd.Process.Pid)).Output()
		if err != nil {
			t.Fatal(err)
		}
		kb, _ := strconv.ParseFloat(strings.TrimSpace(string(out)), 64)
		samples = append(samples, kb/1024)
		time.Sleep(250 * time.Millisecond)
	}
	close(stop)
	lo, hi, sum := samples[0], samples[0], 0.0
	for _, s := range samples {
		lo, hi, sum = min(lo, s), max(hi, s), sum+s
	}
	t.Logf("steady-state RSS MiB: min=%.1f avg=%.1f max=%.1f (n=%d)", lo, sum/float64(len(samples)), hi, len(samples))
}
