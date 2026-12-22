//go:build linux

package supervisor

import (
	"bufio"
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"net/http"
	"os"
	"strconv"
	"strings"
	"syscall"
	"time"

	"pkg.krewire.com/go/cloud/supervisor/internal/unix"
)

// The sandbox tests run this test binary itself as the workload. These
// environment variables switch it into workload mode; the sandbox init
// passes them through as project variables.
const (
	testWorkloadEnv = "KREWIRE_SANDBOX_TEST_WORKLOAD"
	testSleeperEnv  = "KREWIRE_SANDBOX_TEST_SLEEP"
)

func init() {
	switch {
	case os.Getenv(testSleeperEnv) == "1":
		time.Sleep(time.Hour)
		os.Exit(0)
	case os.Getenv(testWorkloadEnv) == "1":
		runTestWorkload()
		os.Exit(0)
	}
}

type probeResult struct {
	OK   bool   `json:"ok"`
	Err  string `json:"err,omitempty"`
	Data string `json:"data,omitempty"`
}

func probeReply(w http.ResponseWriter, data string, err error) {
	res := probeResult{OK: err == nil, Data: data}
	if err != nil {
		res.Err = err.Error()
	}
	_ = json.NewEncoder(w).Encode(res)
}

// runTestWorkload serves probes that try to cross the sandbox boundary and
// exhaust its limits, and report what happened.
func runTestWorkload() {
	mux := http.NewServeMux()
	mux.HandleFunc("/healthz", func(w http.ResponseWriter, _ *http.Request) { _, _ = w.Write([]byte("ok")) })
	mux.HandleFunc("/read", func(w http.ResponseWriter, r *http.Request) {
		b, err := os.ReadFile(r.URL.Query().Get("path"))
		probeReply(w, string(b), err)
	})
	mux.HandleFunc("/readlink", func(w http.ResponseWriter, r *http.Request) {
		s, err := os.Readlink(r.URL.Query().Get("path"))
		probeReply(w, s, err)
	})
	mux.HandleFunc("/write", func(w http.ResponseWriter, r *http.Request) {
		probeReply(w, "", os.WriteFile(r.URL.Query().Get("path"), []byte(r.URL.Query().Get("data")), 0o644))
	})
	mux.HandleFunc("/env", func(w http.ResponseWriter, _ *http.Request) {
		probeReply(w, strings.Join(os.Environ(), "\n"), nil)
	})
	mux.HandleFunc("/connect", func(w http.ResponseWriter, r *http.Request) {
		c, err := net.DialTimeout("tcp", r.URL.Query().Get("addr"), 2*time.Second)
		if err == nil {
			c.Close()
		}
		probeReply(w, "", err)
	})
	mux.HandleFunc("/proxy-connect", func(w http.ResponseWriter, r *http.Request) {
		proxy := strings.TrimPrefix(os.Getenv("HTTPS_PROXY"), "http://")
		if proxy == "" {
			probeReply(w, "", errors.New("no proxy configured"))
			return
		}
		c, err := net.DialTimeout("tcp", proxy, 2*time.Second)
		if err != nil {
			probeReply(w, "", err)
			return
		}
		defer c.Close()
		target := r.URL.Query().Get("target")
		fmt.Fprintf(c, "CONNECT %s HTTP/1.1\r\nHost: %s\r\n\r\n", target, target)
		resp, err := http.ReadResponse(bufio.NewReader(c), nil)
		if err != nil {
			probeReply(w, "", err)
			return
		}
		probeReply(w, strconv.Itoa(resp.StatusCode), nil)
	})
	mux.HandleFunc("/syscalls", func(w http.ResponseWriter, _ *http.Request) {
		var out []string
		check := func(name string, err error) { out = append(out, fmt.Sprintf("%s=%v", name, err)) }
		check("unshare", unix.Unshare(unix.CLONE_NEWUSER))
		check("mount", unix.Mount("tmpfs", "/tmp", "tmpfs", 0, ""))
		check("ptrace", unix.PtraceAttach(1))
		check("kill1", unix.Kill(1, unix.SIGKILL))
		check("chroot", unix.Chroot("/tmp"))
		_, err := unix.Socket(40, unix.SOCK_STREAM, 0) // AF_VSOCK
		check("vsock", err)
		probeReply(w, strings.Join(out, "\n"), nil)
	})
	mux.HandleFunc("/fill-tmp", func(w http.ResponseWriter, r *http.Request) {
		mb, _ := strconv.Atoi(r.URL.Query().Get("mb"))
		f, err := os.Create("/tmp/fill")
		if err != nil {
			probeReply(w, "", err)
			return
		}
		defer f.Close()
		chunk := make([]byte, 1<<20)
		written := 0
		for i := 0; i < mb; i++ {
			n, err := f.Write(chunk)
			written += n
			if err != nil {
				probeReply(w, strconv.Itoa(written), err)
				return
			}
		}
		probeReply(w, strconv.Itoa(written), nil)
	})
	mux.HandleFunc("/spawn", func(w http.ResponseWriter, r *http.Request) {
		n, _ := strconv.Atoi(r.URL.Query().Get("n"))
		started, failed := 0, 0
		var procs []*os.Process
		for i := 0; i < n; i++ {
			p, err := os.StartProcess("/app/workload", []string{"sleeper"}, &os.ProcAttr{Env: []string{testSleeperEnv + "=1"}})
			if err != nil {
				failed++
				continue
			}
			started++
			procs = append(procs, p)
		}
		for _, p := range procs {
			_ = p.Kill()
			_, _ = p.Wait()
		}
		probeReply(w, fmt.Sprintf("%d %d", started, failed), nil)
	})
	mux.HandleFunc("/burn", func(w http.ResponseWriter, r *http.Request) {
		d, _ := time.ParseDuration(r.URL.Query().Get("d"))
		deadline := time.Now().Add(d)
		done := make(chan struct{})
		for i := 0; i < 4; i++ {
			go func() {
				for time.Now().Before(deadline) {
				}
				done <- struct{}{}
			}()
		}
		for i := 0; i < 4; i++ {
			<-done
		}
		probeReply(w, "", nil)
	})
	mux.HandleFunc("/alloc", func(w http.ResponseWriter, r *http.Request) {
		mb, _ := strconv.Atoi(r.URL.Query().Get("mb"))
		var keep [][]byte
		for i := 0; i < mb; i++ {
			b := make([]byte, 1<<20)
			for j := range b {
				b[j] = byte(j)
			}
			keep = append(keep, b)
		}
		probeReply(w, strconv.Itoa(len(keep)), nil)
	})
	mux.HandleFunc("/crash", func(w http.ResponseWriter, _ *http.Request) {
		probeReply(w, "", nil)
		go func() { time.Sleep(50 * time.Millisecond); os.Exit(3) }()
	})
	mux.HandleFunc("/whoami", func(w http.ResponseWriter, _ *http.Request) {
		b, _ := os.ReadFile("/proc/self/status")
		probeReply(w, fmt.Sprintf("uid=%d pid=%d\n%s", syscall.Getuid(), os.Getpid(), b), nil)
	})
	srv := &http.Server{Addr: "127.0.0.1:" + os.Getenv("PORT"), Handler: mux, ReadHeaderTimeout: 5 * time.Second}
	_ = srv.ListenAndServe()
}
