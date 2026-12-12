//go:build unix

package mcpclient

import (
	"context"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"
	"testing"
	"time"
)

// A stdio server's background child holds stderr open and ignores SIGTERM; it
// must be gone after close, and close must not block on it.
func TestStdioCloseKillsDescendants(t *testing.T) {
	pidFile := filepath.Join(t.TempDir(), "pid")
	s := ServerConfig{Name: "sh", Command: "/bin/sh",
		Args: []string{"-c", `(trap '' TERM; while :; do sleep 1; done) & echo $! > "$0"; cat >/dev/null`, pidFile}}
	tr, err := newStdio(context.Background(), s, []string{"PATH=" + os.Getenv("PATH")}, 1<<20, func([]byte) {})
	if err != nil {
		t.Fatal(err)
	}
	var pid int
	for deadline := time.Now().Add(10 * time.Second); pid == 0; time.Sleep(10 * time.Millisecond) {
		if b, err := os.ReadFile(pidFile); err == nil {
			pid, _ = strconv.Atoi(strings.TrimSpace(string(b)))
		}
		if time.Now().After(deadline) {
			t.Fatal("server did not start its child")
		}
	}
	closed := make(chan struct{})
	go func() { _ = tr.close(); close(closed) }()
	select {
	case <-closed:
	case <-time.After(30 * time.Second):
		t.Fatal("close blocked on a descendant")
	}
	for deadline := time.Now().Add(10 * time.Second); ; time.Sleep(10 * time.Millisecond) {
		if syscall.Kill(pid, 0) == syscall.ESRCH {
			return
		}
		if time.Now().After(deadline) {
			_ = syscall.Kill(pid, syscall.SIGKILL)
			t.Fatalf("descendant %d outlived the server", pid)
		}
	}
}

func TestStdioRequiresExplicitEnv(t *testing.T) {
	if _, err := newStdio(context.Background(), ServerConfig{Command: "/bin/sh"}, nil, 1<<20, func([]byte) {}); err == nil {
		t.Fatal("a nil environment would inherit the host environment")
	}
}
