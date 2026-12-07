//go:build unix

package supervisor

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"strconv"
	"strings"
	"syscall"
	"testing"
	"time"
)

// A workload's children must die with it: Stop signals the process group.
func TestSupervisor_StopKillsWorkloadProcessGroup(t *testing.T) {
	code := `package main

import (
	"net/http"
	"os"
	"os/exec"
	"strconv"
)

func main() {
	child := exec.Command("sleep", "60")
	if err := child.Start(); err != nil {
		panic(err)
	}
	pid := strconv.Itoa(child.Process.Pid)
	http.HandleFunc("/", func(w http.ResponseWriter, r *http.Request) { _, _ = w.Write([]byte(pid)) })
	_ = http.ListenAndServe("127.0.0.1:"+os.Getenv("PORT"), nil)
}
`
	bin := buildDummyServer(t, t.TempDir(), code)
	sup := NewSupervisor(26700)
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()

	inst, err := sup.StartWithOptions(ctx, StartOptions{ID: "pg-1", ProjectID: "prj-pg", BinaryPath: bin, DrainTimeout: 2 * time.Second})
	if err != nil {
		t.Fatalf("start: %v", err)
	}
	resp, err := http.Get(fmt.Sprintf("http://127.0.0.1:%d/", inst.Port))
	if err != nil {
		t.Fatalf("get: %v", err)
	}
	raw, _ := io.ReadAll(resp.Body)
	_ = resp.Body.Close()
	childPID, err := strconv.Atoi(strings.TrimSpace(string(raw)))
	if err != nil {
		t.Fatalf("bad child pid %q", raw)
	}
	if pgid, err := syscall.Getpgid(inst.PID); err != nil || pgid != inst.PID {
		t.Fatalf("workload should lead its own process group: pgid=%d err=%v pid=%d", pgid, err, inst.PID)
	}

	if err := sup.Stop(inst.ID); err != nil {
		t.Fatalf("stop: %v", err)
	}

	deadline := time.Now().Add(5 * time.Second)
	for time.Now().Before(deadline) {
		if err := syscall.Kill(childPID, 0); errors.Is(err, syscall.ESRCH) {
			return
		}
		time.Sleep(50 * time.Millisecond)
	}
	_ = syscall.Kill(childPID, syscall.SIGKILL)
	t.Fatalf("child process %d of the workload survived Stop", childPID)
}

// Runs only when the tests run as root: the workload must see the configured
// unprivileged UID/GID.
func TestSupervisor_RunsWorkloadAsConfiguredUser(t *testing.T) {
	if os.Geteuid() != 0 {
		t.Skip("requires root")
	}
	code := `package main

import (
	"fmt"
	"net/http"
	"os"
)

func main() {
	http.HandleFunc("/", func(w http.ResponseWriter, r *http.Request) { fmt.Fprintf(w, "%d:%d", os.Getuid(), os.Getgid()) })
	_ = http.ListenAndServe("127.0.0.1:"+os.Getenv("PORT"), nil)
}
`
	dir := t.TempDir()
	_ = os.Chmod(dir, 0o755)
	bin := buildDummyServer(t, dir, code)
	sup := NewSupervisor(26800)
	if err := sup.SetIsolation(Isolation{RunAs: true, UID: 65534, GID: 65534}); err != nil {
		t.Fatalf("set isolation: %v", err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	inst, err := sup.StartWithOptions(ctx, StartOptions{ID: "uid-1", ProjectID: "prj-uid", BinaryPath: bin})
	if err != nil {
		t.Fatalf("start: %v", err)
	}
	defer func() { _ = sup.Stop(inst.ID) }()
	resp, err := http.Get(fmt.Sprintf("http://127.0.0.1:%d/", inst.Port))
	if err != nil {
		t.Fatalf("get: %v", err)
	}
	raw, _ := io.ReadAll(resp.Body)
	_ = resp.Body.Close()
	if string(raw) != "65534:65534" {
		t.Fatalf("workload ran as %s, want 65534:65534", raw)
	}
}
