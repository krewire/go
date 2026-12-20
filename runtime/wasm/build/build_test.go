package build

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func setupMiniWASMProject(t *testing.T) string {
	t.Helper()
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "go.mod"), []byte("module example.com/miniwasm\n\ngo 1.24\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "main.go"), []byte("package main\nfunc main() {}\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	return dir
}

func TestBuildWASM_JSAndGzip(t *testing.T) {
	dir := setupMiniWASMProject(t)
	out := filepath.Join(dir, "dist")

	art, err := BuildWASM(Config{
		Entry:   ".",
		WorkDir: dir,
		OutDir:  out,
		Name:    "app",
		Target:  "js",
		Gzip:    true,
	})
	if err != nil {
		t.Fatalf("BuildWASM(js) failed: %v", err)
	}
	if art.Target != "js" || art.Compiler != "go" {
		t.Fatalf("unexpected target/compiler: %+v", art)
	}
	if art.SizeBytes <= 0 || art.GzipSizeBytes <= 0 {
		t.Fatalf("expected positive sizes, got raw=%d gzip=%d", art.SizeBytes, art.GzipSizeBytes)
	}
	if len(Fingerprint(art.Digest)) != 8 {
		t.Fatalf("expected 8-char fingerprint, got %q", Fingerprint(art.Digest))
	}
	for _, p := range []string{art.WASM, art.JS, art.Gzip} {
		if _, err := os.Stat(p); err != nil {
			t.Errorf("expected artifact %s to exist: %v", p, err)
		}
	}
}

func TestBuildWASM_WASI(t *testing.T) {
	dir := setupMiniWASMProject(t)
	out := filepath.Join(dir, "dist")

	art, err := BuildWASM(Config{
		Entry:   ".",
		WorkDir: dir,
		OutDir:  out,
		Name:    "mod",
		Target:  "wasi",
	})
	if err != nil {
		t.Fatalf("BuildWASM(wasi) failed: %v", err)
	}
	if art.Target != "wasi" || art.JS != "" {
		t.Fatalf("unexpected wasi artifacts: %+v", art)
	}
	if _, err := os.Stat(art.WASM); err != nil {
		t.Fatalf("expected wasm artifact: %v", err)
	}
}

func TestBuildWASM_InvalidTarget(t *testing.T) {
	_, err := BuildWASM(Config{
		Entry:  ".",
		OutDir: t.TempDir(),
		Target: "invalid",
	})
	if err == nil || !strings.Contains(err.Error(), "unsupported wasm target") {
		t.Fatalf("expected unsupported target error, got %v", err)
	}
}
