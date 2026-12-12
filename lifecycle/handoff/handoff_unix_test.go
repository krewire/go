//go:build unix

package handoff

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"os/signal"
	"strconv"
	"sync"
	"sync/atomic"
	"syscall"
	"testing"
	"time"
)

const helperEnv = "KREWIRE_HANDOFF_TEST_HELPER"

func TestMain(m *testing.M) {
	switch os.Getenv(helperEnv) {
	case "app":
		app()
		os.Exit(0)
	case "crash":
		os.Exit(3)
	case "scm":
		c, _ := net.FileConn(os.NewFile(3, "unix"))
		files, err := ReceiveFiles(c.(*net.UnixConn), 1)
		if err != nil || len(files) != 1 {
			os.Exit(4)
		}
		ln, _ := net.FileListener(files[0])
		files[0].Close()
		serveUntilSignal(ln)
		os.Exit(0)
	}
	os.Exit(m.Run())
}

// app is a server that inherits "http", reports ready, re-executes itself
// on SIGHUP (self-upgrade) and drains on SIGTERM.
func app() {
	ln, err := Listen("http", "tcp", "127.0.0.1:0")
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(2)
	}
	serveUntilSignal(ln)
}

func serveUntilSignal(ln net.Listener) {
	pid := strconv.Itoa(os.Getpid())
	srv := ServeHTTP(&http.Server{Handler: http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { io.WriteString(w, pid) })}, ln)
	sig := make(chan os.Signal, 1)
	signal.Notify(sig, syscall.SIGHUP, syscall.SIGTERM)
	if err := Ready(); err != nil {
		fmt.Fprintln(os.Stderr, err)
	}
	for s := range sig {
		if s == syscall.SIGHUP {
			ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
			_, err := Upgrade(ctx)
			cancel()
			if err != nil {
				fmt.Fprintln(os.Stderr, "upgrade failed, still serving:", err)
				continue
			}
		}
		ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		srv.Drain(ctx)
		cancel()
		return
	}
}

func helper(mode string) *exec.Cmd {
	cmd := exec.Command(os.Args[0], "-test.run=^$")
	cmd.Env = append(os.Environ(), helperEnv+"="+mode)
	cmd.Stderr = os.Stderr
	return cmd
}

func listener(t testing.TB) (string, Listener) {
	t.Helper()
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	l, err := FileOf("http", ln)
	if err != nil {
		t.Fatal(err)
	}
	addr := ln.Addr().String()
	ln.Close()
	return addr, l
}

// loadResult counts outcomes of a keep-alive request stream.
type loadResult struct {
	ok, failed atomic.Int64
	mu         sync.Mutex
	pids       map[string]int
	last       atomic.Value
	lastErr    atomic.Value
}

// load sends at least min requests from c clients, and keeps going until
// until is closed.
func load(addr string, min, c int, until <-chan struct{}) *loadResult {
	res := &loadResult{pids: map[string]int{}}
	res.last.Store("")
	tr := &http.Transport{MaxIdleConnsPerHost: c}
	defer tr.CloseIdleConnections()
	client := &http.Client{Transport: tr, Timeout: 10 * time.Second}
	var n atomic.Int64
	more := func() bool {
		if n.Add(1) <= int64(min) {
			return true
		}
		select {
		case <-until:
			return false
		default:
			return until != nil
		}
	}
	var wg sync.WaitGroup
	for range c {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for more() {
				resp, err := client.Get("http://" + addr + "/")
				if err != nil {
					res.lastErr.Store(err.Error())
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
				res.last.Store(string(body))
				res.mu.Lock()
				res.pids[string(body)]++
				res.mu.Unlock()
			}
		}()
	}
	wg.Wait()
	return res
}

func TestRunnerReloadKeepsServing(t *testing.T) {
	addr, l := listener(t)
	r := &Runner{Listeners: []Listener{l}, Grace: 5 * time.Second}
	defer r.Stop()
	var events []Event
	r.OnEvent = func(e Event) { events = append(events, e) }
	ctx := context.Background()
	if err := r.Reload(ctx, helper("app")); err != nil {
		t.Fatal(err)
	}
	stop := make(chan struct{})
	go func() {
		defer close(stop)
		for range 3 {
			time.Sleep(50 * time.Millisecond)
			if err := r.Reload(ctx, helper("app")); err != nil {
				t.Error(err)
			}
		}
	}()
	res := load(addr, 500, 4, stop)
	if res.failed.Load() != 0 || len(res.pids) < 2 {
		t.Fatalf("ok=%d failed=%d pids=%v", res.ok.Load(), res.failed.Load(), res.pids)
	}
	if s := r.Stats(); s.Reloads != 4 || s.Failures != 0 || s.SuccessRate() != 1 || len(events) != 4 {
		t.Fatalf("stats %+v events %d", s, len(events))
	}
}

func TestFailedSuccessorLeavesPredecessorServing(t *testing.T) {
	addr, l := listener(t)
	r := &Runner{Listeners: []Listener{l}, Grace: time.Second}
	defer r.Stop()
	if err := r.Reload(context.Background(), helper("app")); err != nil {
		t.Fatal(err)
	}
	pid := r.Current().Cmd.Process.Pid
	if err := r.Reload(context.Background(), helper("crash")); !errors.Is(err, ErrNotReady) {
		t.Fatalf("err = %v", err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 50*time.Millisecond)
	defer cancel()
	if err := r.Reload(ctx, exec.Command("sleep", "5")); err == nil {
		t.Fatal("reload of a never-ready process succeeded")
	}
	res := load(addr, 50, 2, nil)
	if res.failed.Load() != 0 || res.pids[strconv.Itoa(pid)] != 50 {
		t.Fatalf("predecessor not serving: %+v %v", res.failed.Load(), res.pids)
	}
	if s := r.Stats(); s.Failures != 2 || s.Reloads != 1 {
		t.Fatalf("stats %+v", s)
	}
	rec := httptest.NewRecorder()
	r.HealthHandler().ServeHTTP(rec, httptest.NewRequest("GET", "/", nil))
	var h map[string]any
	if err := json.Unmarshal(rec.Body.Bytes(), &h); err != nil || h["failures"] != 2.0 || h["success_rate"].(float64) > 0.34 {
		t.Fatalf("health %s", rec.Body.String())
	}
}

func TestSelfUpgradeOnSIGHUP(t *testing.T) {
	addr, l := listener(t)
	child, err := Start(context.Background(), helper("app"), []Listener{l})
	l.File.Close()
	if err != nil {
		t.Fatal(err)
	}
	stop := make(chan struct{})
	var res *loadResult
	done := make(chan struct{})
	go func() { res = load(addr, 200, 4, stop); close(done) }()
	time.Sleep(30 * time.Millisecond)
	pid := child.Cmd.Process.Pid
	for range 2 {
		syscall.Kill(pid, syscall.SIGHUP)
		deadline := time.Now().Add(5 * time.Second)
		for time.Now().Before(deadline) {
			if p, _ := strconv.Atoi(currentPID(addr)); p != 0 && p != pid {
				pid = p
				break
			}
			time.Sleep(5 * time.Millisecond)
		}
	}
	close(stop)
	<-done
	syscall.Kill(pid, syscall.SIGTERM)
	if res.failed.Load() != 0 || len(res.pids) != 3 {
		t.Fatalf("ok=%d failed=%d pids=%v err=%v", res.ok.Load(), res.failed.Load(), res.pids, res.lastErr.Load())
	}
}

func currentPID(addr string) string {
	resp, err := http.Get("http://" + addr + "/")
	if err != nil {
		return ""
	}
	defer resp.Body.Close()
	b, _ := io.ReadAll(resp.Body)
	return string(b)
}

func TestSCMRightsTransfer(t *testing.T) {
	addr, l := listener(t)
	defer l.File.Close()
	fds, err := syscall.Socketpair(syscall.AF_UNIX, syscall.SOCK_STREAM, 0)
	if err != nil {
		t.Fatal(err)
	}
	mine, theirs := os.NewFile(uintptr(fds[0]), "a"), os.NewFile(uintptr(fds[1]), "b")
	cmd := helper("scm")
	cmd.ExtraFiles = []*os.File{theirs}
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	theirs.Close()
	c, _ := net.FileConn(mine)
	mine.Close()
	if err := SendFiles(c.(*net.UnixConn), l.File); err != nil {
		t.Fatal(err)
	}
	c.Close()
	l.File.Close()
	deadline := time.Now().Add(5 * time.Second)
	for currentPID(addr) == "" && time.Now().Before(deadline) {
		time.Sleep(5 * time.Millisecond)
	}
	res := load(addr, 100, 2, nil)
	cmd.Process.Signal(syscall.SIGTERM)
	werr := cmd.Wait()
	if res.failed.Load() != 0 || res.pids[strconv.Itoa(cmd.Process.Pid)] != 100 {
		t.Fatalf("failed=%d pids=%v helper=%v err=%v", res.failed.Load(), res.pids, werr, res.lastErr.Load())
	}
}
