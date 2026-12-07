package supervisor

import (
	"context"
	"fmt"
	"io"
	"net/http"
	"slices"
	"strings"
	"testing"
	"time"
)

func TestWorkloadEnv_Minimal(t *testing.T) {
	host := []string{"PATH=/usr/bin", "HOME=/root", "TZ=UTC", "CLOUD_WEBHOOK_SECRET=whsec", "OPENAI_API_KEY=sk-x"}
	env := WorkloadEnv(host, map[string]string{"APP_MODE": "prod", "PORT": "1"}, 20001, "")
	want := []string{"PATH=/usr/bin", "HOME=/root", "TZ=UTC", "APP_MODE=prod", "PORT=20001"}
	if !slices.Equal(env, want) {
		t.Fatalf("env = %v, want %v", env, want)
	}

	env = WorkloadEnv(host, nil, 20002, "/var/empty")
	if !slices.Contains(env, "HOME=/var/empty") || slices.Contains(env, "HOME=/root") {
		t.Fatalf("expected HOME override, got %v", env)
	}
}

func TestSupervisor_WorkloadDoesNotInheritServerEnv(t *testing.T) {
	t.Setenv("CLOUD_WEBHOOK_SECRET", "server-only-secret")
	t.Setenv("KREWIRE_TEST_API_KEY", "server-only-key")

	code := `package main

import (
	"net/http"
	"os"
	"strings"
)

func main() {
	http.HandleFunc("/", func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte(strings.Join(os.Environ(), "\n")))
	})
	_ = http.ListenAndServe("127.0.0.1:"+os.Getenv("PORT"), nil)
}
`
	bin := buildDummyServer(t, t.TempDir(), code)
	sup := NewSupervisor(26500)
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()

	inst, err := sup.StartWithOptions(ctx, StartOptions{
		ID: "env-1", ProjectID: "prj-env", BinaryPath: bin,
		Env: map[string]string{"APP_GREETING": "hello"},
	})
	if err != nil {
		t.Fatalf("start: %v", err)
	}
	defer func() { _ = sup.Stop(inst.ID) }()

	resp, err := http.Get(fmt.Sprintf("http://127.0.0.1:%d/", inst.Port))
	if err != nil {
		t.Fatalf("get: %v", err)
	}
	body, _ := io.ReadAll(resp.Body)
	_ = resp.Body.Close()
	env := string(body)

	if strings.Contains(env, "server-only-secret") || strings.Contains(env, "server-only-key") {
		t.Fatalf("workload inherited server secrets:\n%s", env)
	}
	if !strings.Contains(env, "APP_GREETING=hello") || !strings.Contains(env, fmt.Sprintf("PORT=%d", inst.Port)) {
		t.Fatalf("workload missing its own variables:\n%s", env)
	}
}
