//go:build unix

package sandbox

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"
	"testing"
	"time"
)

// spawnGrandchild starts a sleeping grandchild, records its pid in
// $PIDFILE, and then sleeps or exits depending on $LEADER.
func spawnGrandchild() {
	cmd := exec.Command(os.Args[0])
	cmd.Env = append(os.Environ(), "SANDBOX_HELPER=sleep")
	if err := cmd.Start(); err != nil {
		os.Exit(2)
	}
	_ = os.WriteFile(os.Getenv("PIDFILE"), []byte(strconv.Itoa(cmd.Process.Pid)), 0o644)
	if os.Getenv("LEADER") == "exit" {
		os.Exit(0)
	}
	time.Sleep(time.Minute)
}

func alive(pid int) bool { return syscall.Kill(pid, 0) == nil }

func waitGone(t *testing.T, pid int) {
	t.Helper()
	deadline := time.Now().Add(5 * time.Second)
	for time.Now().Before(deadline) {
		if !alive(pid) {
			return
		}
		time.Sleep(20 * time.Millisecond)
	}
	_ = syscall.Kill(pid, syscall.SIGKILL)
	t.Fatalf("grandchild %d survived the run", pid)
}

func grandchildPid(t *testing.T, pidfile string) int {
	t.Helper()
	data, err := os.ReadFile(pidfile)
	if err != nil {
		t.Fatalf("grandchild did not start: %v", err)
	}
	pid, _ := strconv.Atoi(strings.TrimSpace(string(data)))
	return pid
}

// TestGrandchildTerminatedOnTimeout and on a clean leader exit: no
// descendant outlives Run (#160 TM7).
func TestGrandchildTerminated(t *testing.T) {
	for _, leader := range []string{"sleep", "exit"} {
		t.Run(leader, func(t *testing.T) {
			s := spec(t, "spawn")
			pidfile := filepath.Join(s.Root, "pid")
			s.Env["PIDFILE"], s.Env["LEADER"] = pidfile, leader
			// Long enough for a loaded machine to start the grandchild and
			// write the pid file before the deadline fires.
			s.Timeout = 3 * time.Second
			r := Run(context.Background(), s)
			want := ReasonTimeout
			if leader == "exit" {
				want = ReasonExited
			}
			if r.Reason != want {
				t.Fatalf("reason %s, want %s (%+v)", r.Reason, want, r)
			}
			waitGone(t, grandchildPid(t, pidfile))
		})
	}
}
