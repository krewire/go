package builder

import (
	"context"
	"os"
	"path/filepath"
	"testing"
	"time"
)

func TestBuilder_Build(t *testing.T) {
	// Create temporary source directory with a minimal main.go
	tmpDir, err := os.MkdirTemp("", "cloud-builder-test-*")
	if err != nil {
		t.Fatalf("failed to create temp dir: %v", err)
	}
	defer os.RemoveAll(tmpDir)

	goModContent := "module testapp\n\ngo 1.27.1\n"
	if err := os.WriteFile(filepath.Join(tmpDir, "go.mod"), []byte(goModContent), 0644); err != nil {
		t.Fatalf("failed to write go.mod: %v", err)
	}

	mainGoContent := `package main

import "fmt"

func main() {
	fmt.Println("hello from cloud runner")
}
`
	if err := os.WriteFile(filepath.Join(tmpDir, "main.go"), []byte(mainGoContent), 0644); err != nil {
		t.Fatalf("failed to write main.go: %v", err)
	}

	builder := NewBuilder()
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()

	outDir := filepath.Join(tmpDir, "dist")
	res, err := builder.Build(ctx, BuildOptions{
		SourceDir:  tmpDir,
		OutputDir:  outDir,
		BinaryName: "testapp",
		TargetOS:   "linux",
		TargetArch: "amd64",
	})
	if err != nil {
		t.Fatalf("build returned error: %v", err)
	}

	if !res.Success {
		t.Fatalf("build failed: %s\nLogs: %s", res.ErrorMessage, res.OutputLogs)
	}

	if _, err := os.Stat(res.BinaryPath); os.IsNotExist(err) {
		t.Fatalf("expected binary at %s, but not found", res.BinaryPath)
	}
}
