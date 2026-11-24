package supervisor

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"syscall"
	"testing"
	"time"
)

func buildDummyServer(t *testing.T, tmpDir, code string) string {
	t.Helper()
	_ = os.WriteFile(filepath.Join(tmpDir, "go.mod"), []byte("module dummyserver\n\ngo 1.27.1\n"), 0644)
	_ = os.WriteFile(filepath.Join(tmpDir, "main.go"), []byte(code), 0644)

	binaryPath := filepath.Join(tmpDir, "server")
	buildCmd := exec.Command("go", "build", "-o", binaryPath, ".")
	buildCmd.Dir = tmpDir
	buildCmd.Env = append(os.Environ(), "CGO_ENABLED=0")
	if out, err := buildCmd.CombinedOutput(); err != nil {
		t.Fatalf("failed to compile dummy server: %v, out: %s", err, string(out))
	}
	return binaryPath
}

func TestSupervisor_Lifecycle(t *testing.T) {
	tmpDir := t.TempDir()
	mainContent := `package main

import (
	"fmt"
	"net/http"
	"os"
)

func main() {
	port := os.Getenv("PORT")
	if port == "" {
		port = "8080"
	}
	http.HandleFunc("/", func(w http.ResponseWriter, r *http.Request) {
		fmt.Fprintf(w, "OK from port %s", port)
	})
	_ = http.ListenAndServe("127.0.0.1:"+port, nil)
}
`
	binaryPath := buildDummyServer(t, tmpDir, mainContent)

	sup := NewSupervisor(15000)
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()

	inst, err := sup.Start(ctx, "inst-1", "prj-1", binaryPath, nil)
	if err != nil {
		t.Fatalf("failed to start instance: %v", err)
	}
	defer func() {
		_ = sup.Stop(inst.ID)
	}()

	if inst.Port < 15000 {
		t.Fatalf("unexpected port: %d", inst.Port)
	}

	// Verify server answers on allocated port
	targetURL := fmt.Sprintf("http://127.0.0.1:%d/", inst.Port)
	client := &http.Client{Timeout: 1 * time.Second}
	resp, err := client.Get(targetURL)
	if err != nil {
		t.Fatalf("failed to GET app on port %d: %v", inst.Port, err)
	}
	body, _ := io.ReadAll(resp.Body)
	_ = resp.Body.Close()

	expectedStr := fmt.Sprintf("OK from port %d", inst.Port)
	if !strings.Contains(string(body), expectedStr) {
		t.Fatalf("unexpected response: %s", string(body))
	}

	// Stop instance
	err = sup.Stop(inst.ID)
	if err != nil {
		t.Fatalf("failed to stop instance: %v", err)
	}

	got, err := sup.GetInstance(inst.ID)
	if err != nil || got.State != StateStopped {
		t.Fatalf("expected state stopped, got %+v", got)
	}
}

func TestSupervisor_RollingDeploySwap(t *testing.T) {
	tmpDir := t.TempDir()
	mainContent := `package main

import (
	"fmt"
	"net/http"
	"os"
)

func main() {
	port := os.Getenv("PORT")
	version := os.Getenv("VERSION")
	http.HandleFunc("/healthz", func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusOK)
		fmt.Fprint(w, "healthy")
	})
	http.HandleFunc("/", func(w http.ResponseWriter, r *http.Request) {
		fmt.Fprintf(w, "version=%s port=%s", version, port)
	})
	_ = http.ListenAndServe("127.0.0.1:"+port, nil)
}
`
	binaryPath := buildDummyServer(t, tmpDir, mainContent)

	sup := NewSupervisor(16000)
	ctx := context.Background()

	// 1. Start Blue instance (version 1)
	blue, err := sup.StartWithOptions(ctx, StartOptions{
		ID:           "dep-v1",
		ProjectID:    "proj-web",
		BinaryPath:   binaryPath,
		Env:          map[string]string{"VERSION": "v1"},
		ProbeTimeout: 5 * time.Second,
		DrainTimeout: 1 * time.Second,
	})
	if err != nil {
		t.Fatalf("failed to start blue: %v", err)
	}
	defer func() { _ = sup.Stop(blue.ID) }()

	// 2. Perform zero-downtime rolling swap to Green instance (version 2)
	var swappedPort int
	green, err := sup.Swap(ctx, StartOptions{
		ID:           "dep-v2",
		ProjectID:    "proj-web",
		BinaryPath:   binaryPath,
		Env:          map[string]string{"VERSION": "v2"},
		ProbeTimeout: 5 * time.Second,
		DrainTimeout: 500 * time.Millisecond,
	}, func(newPort int) error {
		swappedPort = newPort
		return nil
	})
	if err != nil {
		t.Fatalf("failed to swap: %v", err)
	}
	defer func() { _ = sup.Stop(green.ID) }()

	if swappedPort != green.Port {
		t.Errorf("expected callback with new port %d, got %d", green.Port, swappedPort)
	}
	if green.Port == blue.Port {
		t.Errorf("expected green on fresh port, got same port %d", green.Port)
	}

	// 3. Verify Green answers on new port
	client := &http.Client{Timeout: 1 * time.Second}
	resp, err := client.Get(fmt.Sprintf("http://127.0.0.1:%d/", green.Port))
	if err != nil {
		t.Fatalf("failed to query green: %v", err)
	}
	b, _ := io.ReadAll(resp.Body)
	_ = resp.Body.Close()
	if !strings.Contains(string(b), "version=v2") {
		t.Errorf("expected version=v2 from green, got %s", string(b))
	}

	// 4. Wait for drain of old instance
	time.Sleep(700 * time.Millisecond)
	oldGot, _ := sup.GetInstance(blue.ID)
	if oldGot.State != StateStopped {
		t.Errorf("expected old blue instance to be stopped, got %s", oldGot.State)
	}
}

func TestSupervisor_HealthProbeTimeoutFails(t *testing.T) {
	tmpDir := t.TempDir()
	// Binary that sleeps without listening on PORT
	mainContent := `package main
import "time"
func main() {
	time.Sleep(10 * time.Second)
}
`
	binaryPath := buildDummyServer(t, tmpDir, mainContent)

	sup := NewSupervisor(17000)
	ctx := context.Background()

	_, err := sup.StartWithOptions(ctx, StartOptions{
		ID:           "dep-unhealthy",
		ProjectID:    "proj-dead",
		BinaryPath:   binaryPath,
		ProbeTimeout: 1 * time.Second,
	})
	if err == nil {
		t.Fatal("expected health probe timeout error")
	}
	if !errors.Is(err, ErrHealthCheckFail) {
		t.Errorf("expected ErrHealthCheckFail, got: %v", err)
	}
}

func TestSupervisor_CrashAndAutoRestart(t *testing.T) {
	tmpDir := t.TempDir()
	mainContent := `package main

import (
	"fmt"
	"net/http"
	"os"
)

func main() {
	port := os.Getenv("PORT")
	http.HandleFunc("/healthz", func(w http.ResponseWriter, r *http.Request) {
		fmt.Fprint(w, "ok")
	})
	_ = http.ListenAndServe("127.0.0.1:"+port, nil)
}
`
	binaryPath := buildDummyServer(t, tmpDir, mainContent)

	sup := NewSupervisor(18000)
	ctx := context.Background()

	inst, err := sup.StartWithOptions(ctx, StartOptions{
		ID:           "dep-restartable",
		ProjectID:    "proj-crash",
		BinaryPath:   binaryPath,
		ProbeTimeout: 3 * time.Second,
		AutoRestart:  true,
	})
	if err != nil {
		t.Fatalf("start failed: %v", err)
	}
	defer func() { _ = sup.Stop(inst.ID) }()

	originalPID := inst.PID
	if originalPID <= 0 {
		t.Fatalf("invalid PID: %d", originalPID)
	}

	// Simulate unexpected crash by killing the process
	_ = syscall.Kill(originalPID, syscall.SIGKILL)

	// Wait for supervisor to detect crash and restart
	deadline := time.Now().Add(3 * time.Second)
	restarted := false
	for time.Now().Before(deadline) {
		time.Sleep(150 * time.Millisecond)
		got, _ := sup.GetInstance(inst.ID)
		if got.Restarts > 0 && got.PID != originalPID && got.State == StateHealthy {
			restarted = true
			break
		}
	}

	if !restarted {
		t.Fatalf("expected instance to be auto-restarted, state: %s, restarts: %d", inst.State, inst.Restarts)
	}
}

func TestSupervisor_MemoryMonitoring(t *testing.T) {
	currentPID := os.Getpid()
	rssMB, err := ReadProcessMemoryMB(currentPID)
	if err != nil {
		t.Logf("ReadProcessMemoryMB note: %v (likely outside Linux /proc)", err)
		return
	}
	if rssMB < 0 {
		t.Errorf("unexpected negative memory RSS: %dMB", rssMB)
	}
}

func TestSupervisor_GracefulDrainSIGTERM(t *testing.T) {
	tmpDir := t.TempDir()
	drainedFile := filepath.Join(tmpDir, "drained.txt")
	mainContent := fmt.Sprintf(`package main

import (
	"fmt"
	"net/http"
	"os"
	"os/signal"
	"syscall"
	"time"
)

func main() {
	port := os.Getenv("PORT")
	sig := make(chan os.Signal, 1)
	signal.Notify(sig, syscall.SIGTERM)

	http.HandleFunc("/healthz", func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusOK)
		fmt.Fprint(w, "ok")
	})

	server := &http.Server{Addr: "127.0.0.1:" + port}
	go func() {
		_ = server.ListenAndServe()
	}()

	<-sig
	// Simulate clean graceful drain work
	time.Sleep(50 * time.Millisecond)
	_ = os.WriteFile(%q, []byte("drained-ok"), 0644)
	_ = server.Close()
}
`, drainedFile)
	binaryPath := buildDummyServer(t, tmpDir, mainContent)

	sup := NewSupervisor(19000)
	ctx := context.Background()

	inst, err := sup.StartWithOptions(ctx, StartOptions{
		ID:           "dep-graceful",
		ProjectID:    "proj-drain",
		BinaryPath:   binaryPath,
		ProbeTimeout: 3 * time.Second,
		DrainTimeout: 2 * time.Second,
	})
	if err != nil {
		t.Fatalf("failed to start: %v", err)
	}

	// Stop gracefully with SIGTERM
	if err := sup.Stop(inst.ID); err != nil {
		t.Fatalf("failed to stop: %v", err)
	}

	got, err := sup.GetInstance(inst.ID)
	if err != nil || got.State != StateStopped {
		t.Fatalf("expected state stopped, got: %+v (err: %v)", got, err)
	}

	content, err := os.ReadFile(drainedFile)
	if err != nil {
		t.Fatalf("expected drained.txt to be created during graceful shutdown: %v", err)
	}
	if string(content) != "drained-ok" {
		t.Fatalf("unexpected drained content: %s", string(content))
	}
}

func TestSupervisor_SIGTERMEscalatesToSIGKILL(t *testing.T) {
	tmpDir := t.TempDir()
	mainContent := `package main

import (
	"fmt"
	"net/http"
	"os"
	"os/signal"
	"syscall"
	"time"
)

func main() {
	port := os.Getenv("PORT")
	// Ignore SIGTERM so supervisor must escalate to SIGKILL
	signal.Ignore(syscall.SIGTERM)

	http.HandleFunc("/healthz", func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusOK)
		fmt.Fprint(w, "ok")
	})

	go func() {
		_ = http.ListenAndServe("127.0.0.1:"+port, nil)
	}()

	for {
		time.Sleep(1 * time.Second)
	}
}
`
	binaryPath := buildDummyServer(t, tmpDir, mainContent)

	sup := NewSupervisor(20000)
	ctx := context.Background()

	inst, err := sup.StartWithOptions(ctx, StartOptions{
		ID:           "dep-stubborn",
		ProjectID:    "proj-drain",
		BinaryPath:   binaryPath,
		ProbeTimeout: 3 * time.Second,
		DrainTimeout: 200 * time.Millisecond,
	})
	if err != nil {
		t.Fatalf("failed to start: %v", err)
	}

	start := time.Now()
	if err := sup.StopWithTimeout(inst.ID, 200*time.Millisecond); err != nil {
		t.Fatalf("stop failed: %v", err)
	}
	duration := time.Since(start)

	if duration < 150*time.Millisecond {
		t.Fatalf("expected stop to wait for drain timeout before killing, took only %v", duration)
	}

	got, err := sup.GetInstance(inst.ID)
	if err != nil || got.State != StateStopped {
		t.Fatalf("expected state stopped, got: %+v (err: %v)", got, err)
	}
}

func TestSupervisor_ConcurrentStopNoRace(t *testing.T) {
	tmpDir := t.TempDir()
	mainContent := `package main

import (
	"fmt"
	"net/http"
	"os"
)

func main() {
	port := os.Getenv("PORT")
	http.HandleFunc("/healthz", func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusOK)
		fmt.Fprint(w, "ok")
	})
	_ = http.ListenAndServe("127.0.0.1:"+port, nil)
}
`
	binaryPath := buildDummyServer(t, tmpDir, mainContent)

	sup := NewSupervisor(21000)
	ctx := context.Background()

	inst, err := sup.StartWithOptions(ctx, StartOptions{
		ID:           "dep-concurrent",
		ProjectID:    "proj-conc",
		BinaryPath:   binaryPath,
		ProbeTimeout: 3 * time.Second,
		DrainTimeout: 1 * time.Second,
	})
	if err != nil {
		t.Fatalf("failed to start: %v", err)
	}

	// 10 concurrent Stop calls
	errCh := make(chan error, 10)
	for i := 0; i < 10; i++ {
		go func() {
			errCh <- sup.Stop(inst.ID)
		}()
	}

	for i := 0; i < 10; i++ {
		if err := <-errCh; err != nil {
			t.Errorf("concurrent stop returned error: %v", err)
		}
	}

	got, err := sup.GetInstance(inst.ID)
	if err != nil || got.State != StateStopped {
		t.Fatalf("expected state stopped, got: %+v (err: %v)", got, err)
	}
}

func TestSupervisor_DrainAll(t *testing.T) {
	tmpDir := t.TempDir()
	mainContent := `package main

import (
	"fmt"
	"net/http"
	"os"
)

func main() {
	port := os.Getenv("PORT")
	http.HandleFunc("/healthz", func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusOK)
		fmt.Fprint(w, "ok")
	})
	_ = http.ListenAndServe("127.0.0.1:"+port, nil)
}
`
	binaryPath := buildDummyServer(t, tmpDir, mainContent)

	sup := NewSupervisor(22000)
	ctx := context.Background()

	inst1, err := sup.StartWithOptions(ctx, StartOptions{
		ID:           "dep-drain-1",
		ProjectID:    "proj-all",
		BinaryPath:   binaryPath,
		ProbeTimeout: 3 * time.Second,
	})
	if err != nil {
		t.Fatalf("start inst1 failed: %v", err)
	}

	inst2, err := sup.StartWithOptions(ctx, StartOptions{
		ID:           "dep-drain-2",
		ProjectID:    "proj-all",
		BinaryPath:   binaryPath,
		ProbeTimeout: 3 * time.Second,
	})
	if err != nil {
		t.Fatalf("start inst2 failed: %v", err)
	}

	sup.DrainAll(1 * time.Second)

	got1, err := sup.GetInstance(inst1.ID)
	if err != nil || got1.State != StateStopped {
		t.Errorf("expected inst1 stopped, got %+v (err: %v)", got1, err)
	}
	got2, err := sup.GetInstance(inst2.ID)
	if err != nil || got2.State != StateStopped {
		t.Errorf("expected inst2 stopped, got %+v (err: %v)", got2, err)
	}
}

func TestSupervisor_DrainAllParallel(t *testing.T) {
	tmpDir := t.TempDir()
	mainContent := `package main

import (
	"net/http"
	"os"
	"os/signal"
	"syscall"
	"time"
)

func main() {
	port := os.Getenv("PORT")
	// Ignore SIGTERM so every instance must consume the full drain budget.
	signal.Ignore(syscall.SIGTERM)
	http.HandleFunc("/healthz", func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusOK)
	})
	go func() { _ = http.ListenAndServe("127.0.0.1:"+port, nil) }()
	for {
		time.Sleep(1 * time.Second)
	}
}
`
	binaryPath := buildDummyServer(t, tmpDir, mainContent)

	sup := NewSupervisor(23000)
	ctx := context.Background()

	for _, id := range []string{"dep-par-1", "dep-par-2", "dep-par-3"} {
		if _, err := sup.StartWithOptions(ctx, StartOptions{
			ID:           id,
			ProjectID:    "proj-par",
			BinaryPath:   binaryPath,
			ProbeTimeout: 3 * time.Second,
		}); err != nil {
			t.Fatalf("start %s failed: %v", id, err)
		}
	}

	start := time.Now()
	sup.DrainAll(300 * time.Millisecond)
	elapsed := time.Since(start)

	// Sequential draining of 3 stubborn instances would take ~900ms.
	if elapsed > 700*time.Millisecond {
		t.Errorf("expected parallel drain of 3 instances, took %v", elapsed)
	}

	for _, inst := range sup.ListInstances() {
		if inst.State != StateStopped {
			t.Errorf("expected %s stopped, got %s", inst.ID, inst.State)
		}
	}
}

func TestSupervisor_StopUnknownInstance(t *testing.T) {
	sup := NewSupervisor(24000)
	if err := sup.Stop("missing"); !errors.Is(err, ErrProcessNotFound) {
		t.Fatalf("expected ErrProcessNotFound, got %v", err)
	}
	sup.DrainAll(time.Second) // must be a no-op
}
