//go:build linux

package supervisor

import (
	"context"
	"fmt"
	"io"
	"net/http"
	"testing"
	"time"
)

func TestSupervisor_AppliesRlimitsOnLinux(t *testing.T) {
	code := `package main

import (
	"fmt"
	"net/http"
	"os"
	"syscall"
)

func main() {
	http.HandleFunc("/", func(w http.ResponseWriter, r *http.Request) {
		var lim syscall.Rlimit
		_ = syscall.Getrlimit(syscall.RLIMIT_NOFILE, &lim)
		fmt.Fprintf(w, "%d", lim.Cur)
	})
	_ = http.ListenAndServe("127.0.0.1:"+os.Getenv("PORT"), nil)
}
`
	bin := buildDummyServer(t, t.TempDir(), code)
	sup := NewSupervisor(26900)
	if err := sup.SetIsolation(Isolation{Limits: ResourceLimits{NoFile: 321}}); err != nil {
		t.Fatalf("set isolation: %v", err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	inst, err := sup.StartWithOptions(ctx, StartOptions{ID: "rl-1", ProjectID: "prj-rl", BinaryPath: bin})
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
	if string(raw) != "321" {
		t.Fatalf("RLIMIT_NOFILE inside workload = %s, want 321", raw)
	}
}
