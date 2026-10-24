package supervisor

import (
	"context"
	"fmt"
	"io"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestSupervisor_Lifecycle(t *testing.T) {
	tmpDir, err := os.MkdirTemp("", "cloud-supervisor-test-*")
	if err != nil {
		t.Fatalf("failed to create temp dir: %v", err)
	}
	defer os.RemoveAll(tmpDir)

	goModContent := "module dummyserver\n\ngo 1.27.1\n"
	_ = os.WriteFile(filepath.Join(tmpDir, "go.mod"), []byte(goModContent), 0644)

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
	_ = os.WriteFile(filepath.Join(tmpDir, "main.go"), []byte(mainContent), 0644)

	binaryPath := filepath.Join(tmpDir, "server")
	buildCmd := exec.Command("go", "build", "-o", binaryPath, ".")
	buildCmd.Dir = tmpDir
	buildCmd.Env = append(os.Environ(), "CGO_ENABLED=0")
	if out, err := buildCmd.CombinedOutput(); err != nil {
		t.Fatalf("failed to compile dummy server: %v, out: %s", err, string(out))
	}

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
