// Package build produces a Krewire WASM module plus optional JS glue and gzip
// pre-compression from a Go or TinyGo entry point. It supports both browser
// (GOOS=js GOARCH=wasm) and WASI (GOOS=wasip1 GOARCH=wasm) targets with
// content-hashing and actionable diagnostics.
package build

import (
	"bytes"
	"compress/gzip"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
)

// Artifacts holds the paths, sizes, and digest of a WASM build.
type Artifacts struct {
	WASM          string // path to the compiled .wasm module
	JS            string // path to the JS glue (wasm_exec.js), empty for WASI
	Gzip          string // path to pre-compressed .wasm.gz, empty when Gzip is false
	Digest        string // sha256 of the .wasm file, hex-encoded
	Target        string // resolved target: "js" or "wasi"
	Compiler      string // resolved compiler: "go" or "tinygo"
	SizeBytes     int64  // raw .wasm size in bytes
	GzipSizeBytes int64  // compressed .wasm.gz size in bytes
}

// Config drives a WASM build.
type Config struct {
	// Entry is the main package path to build (e.g. "./wasm").
	Entry string
	// OutDir receives the .wasm module, optional wasm_exec.js, and optional .wasm.gz.
	OutDir string
	// Name is the output module name (default "runtime").
	Name string
	// WorkDir sets the working directory for compilation (empty = current dir).
	WorkDir string
	// Target selects "js" (GOOS=js GOARCH=wasm, default) or "wasi" (GOOS=wasip1 GOARCH=wasm).
	Target string
	// Compiler selects "go" (default), "tinygo", or "auto" (TinyGo if available, else Go).
	Compiler string
	// Tags passes optional Go/TinyGo build tags.
	Tags []string
	// Gzip emits a BestCompression .wasm.gz artifact alongside .wasm.
	Gzip bool
	// GoRoot overrides the Go toolchain location (empty = lookup).
	GoRoot string
}

// BuildWASM compiles the entry package to WASM and returns the artifacts.
func BuildWASM(config Config) (Artifacts, error) {
	if config.Entry == "" {
		return Artifacts{}, usageError("entry package path is required")
	}
	if config.OutDir == "" {
		return Artifacts{}, usageError("output directory is required")
	}
	name := config.Name
	if name == "" {
		name = "runtime"
	}

	target := strings.ToLower(strings.TrimSpace(config.Target))
	if target == "" {
		target = "js"
	}
	if target != "js" && target != "wasi" {
		return Artifacts{}, usageError(fmt.Sprintf("unsupported wasm target %q (supported: js, wasi)", target))
	}

	compiler, err := resolveCompiler(config.Compiler)
	if err != nil {
		return Artifacts{}, err
	}

	if err := os.MkdirAll(config.OutDir, 0o755); err != nil {
		return Artifacts{}, fmt.Errorf("build: create output dir: %w", err)
	}

	wasmPath := filepath.Join(config.OutDir, name+".wasm")
	var goRoot string
	var logBuf bytes.Buffer
	var cmd *exec.Cmd

	if compiler == "tinygo" {
		tinyTarget := "wasm"
		if target == "wasi" {
			tinyTarget = "wasi"
		}
		args := []string{"build", "-target=" + tinyTarget, "-no-debug", "-o", wasmPath}
		if len(config.Tags) > 0 {
			args = append(args, "-tags="+strings.Join(config.Tags, ","))
		}
		args = append(args, config.Entry)
		cmd = exec.Command("tinygo", args...)
	} else {
		goRoot, err = resolveGoRoot(config.GoRoot)
		if err != nil {
			return Artifacts{}, err
		}
		args := []string{"build", "-trimpath", "-ldflags=-s -w"}
		if len(config.Tags) > 0 {
			args = append(args, "-tags", strings.Join(config.Tags, ","))
		}
		args = append(args, "-o", wasmPath, config.Entry)
		cmd = exec.Command(filepath.Join(goRoot, "bin", "go"), args...)
		goos := "js"
		if target == "wasi" {
			goos = "wasip1"
		}
		cmd.Env = append(os.Environ(), "GOOS="+goos, "GOARCH=wasm")
	}

	if config.WorkDir != "" {
		cmd.Dir = config.WorkDir
	}
	cmd.Stdout = &logBuf
	cmd.Stderr = &logBuf
	if err := cmd.Run(); err != nil {
		return Artifacts{}, diagnoseBuildFailure(goRoot, compiler, logBuf.String(), err)
	}

	data, err := os.ReadFile(wasmPath)
	if err != nil {
		return Artifacts{}, fmt.Errorf("build: read wasm: %w", err)
	}
	sum := sha256.Sum256(data)
	digest := hex.EncodeToString(sum[:])

	var jsPath string
	if target == "js" {
		if compiler == "tinygo" {
			jsPath, err = copyTinyGoJSGlue(config.OutDir)
		} else {
			jsPath, err = copyJSGlue(goRoot, config.OutDir)
		}
		if err != nil {
			return Artifacts{}, err
		}
	}

	var gzipPath string
	var gzipSize int64
	if config.Gzip {
		gzipPath = wasmPath + ".gz"
		gzipSize, err = writeGzip(gzipPath, data)
		if err != nil {
			return Artifacts{}, err
		}
	}

	return Artifacts{
		WASM:          wasmPath,
		JS:            jsPath,
		Gzip:          gzipPath,
		Digest:        digest,
		Target:        target,
		Compiler:      compiler,
		SizeBytes:     int64(len(data)),
		GzipSizeBytes: gzipSize,
	}, nil
}

// Fingerprint returns a short, URL-safe digest prefix for cache-busting.
func Fingerprint(digest string) string {
	if len(digest) < 8 {
		return digest
	}
	return digest[:8]
}

func resolveCompiler(requested string) (string, error) {
	c := strings.ToLower(strings.TrimSpace(requested))
	switch c {
	case "", "go":
		return "go", nil
	case "tinygo":
		if _, err := exec.LookPath("tinygo"); err != nil {
			return "", usageError("tinygo compiler not found in PATH")
		}
		return "tinygo", nil
	case "auto":
		if _, err := exec.LookPath("tinygo"); err == nil {
			return "tinygo", nil
		}
		return "go", nil
	default:
		return "", usageError(fmt.Sprintf("unsupported wasm compiler %q (supported: go, tinygo, auto)", requested))
	}
}

func resolveGoRoot(override string) (string, error) {
	if override != "" {
		if _, err := os.Stat(filepath.Join(override, "bin", "go")); err != nil {
			return "", usageError("go toolchain not found at " + override + "/bin/go")
		}
		return override, nil
	}
	cmd := exec.Command("go", "env", "GOROOT")
	out, err := cmd.Output()
	if err != nil {
		return "", fmt.Errorf("build: locate go toolchain: %w (set GoRoot explicitly)", err)
	}
	return strings.TrimSpace(string(out)), nil
}

func copyJSGlue(goRoot, outDir string) (string, error) {
	src := filepath.Join(goRoot, "lib", "wasm", "wasm_exec.js")
	data, err := os.ReadFile(src)
	if err != nil {
		src = filepath.Join(goRoot, "misc", "wasm", "wasm_exec.js")
		data, err = os.ReadFile(src)
		if err != nil {
			return "", fmt.Errorf("build: read wasm_exec.js: %w (go version may be incompatible)", err)
		}
	}
	dst := filepath.Join(outDir, "wasm_exec.js")
	if err := os.WriteFile(dst, data, 0o644); err != nil {
		return "", fmt.Errorf("build: write wasm_exec.js: %w", err)
	}
	return dst, nil
}

func copyTinyGoJSGlue(outDir string) (string, error) {
	cmd := exec.Command("tinygo", "env", "TINYGOROOT")
	out, err := cmd.Output()
	if err != nil {
		return "", fmt.Errorf("build: locate tinygo root: %w", err)
	}
	src := filepath.Join(strings.TrimSpace(string(out)), "targets", "wasm_exec.js")
	data, err := os.ReadFile(src)
	if err != nil {
		return "", fmt.Errorf("build: read tinygo wasm_exec.js: %w", err)
	}
	dst := filepath.Join(outDir, "wasm_exec.js")
	if err := os.WriteFile(dst, data, 0o644); err != nil {
		return "", fmt.Errorf("build: write wasm_exec.js: %w", err)
	}
	return dst, nil
}

func writeGzip(dst string, data []byte) (int64, error) {
	var buf bytes.Buffer
	gw, err := gzip.NewWriterLevel(&buf, gzip.BestCompression)
	if err != nil {
		return 0, fmt.Errorf("build: init gzip: %w", err)
	}
	if _, err := gw.Write(data); err != nil {
		return 0, fmt.Errorf("build: gzip write: %w", err)
	}
	if err := gw.Close(); err != nil {
		return 0, fmt.Errorf("build: gzip close: %w", err)
	}
	if err := os.WriteFile(dst, buf.Bytes(), 0o644); err != nil {
		return 0, fmt.Errorf("build: write %s: %w", dst, err)
	}
	return int64(buf.Len()), nil
}

func diagnoseBuildFailure(goRoot, compiler, logs string, err error) error {
	if compiler == "go" && strings.Contains(logs, "GOOS=js GOARCH=wasm") && strings.Contains(logs, "not recognized") {
		return fmt.Errorf("build: wasm target not supported by go %s: upgrade to go 1.21+ (details: %s)", goShortVersion(goRoot), logs)
	}
	if strings.Contains(logs, "missing go.sum entry") || strings.Contains(logs, "cannot find module") {
		return fmt.Errorf("build: module resolution failed: run \"go mod tidy\" in the entry package (details: %s)", logs)
	}
	return fmt.Errorf("build: wasm compile failed (%s): %w (logs: %s)", compiler, err, logs)
}

func goShortVersion(goRoot string) string {
	cmd := exec.Command(filepath.Join(goRoot, "bin", "go"), "version")
	out, err := cmd.Output()
	if err != nil {
		return "unknown"
	}
	return strings.TrimSpace(string(out))
}

func usageError(msg string) error {
	return fmt.Errorf("build: %s (exit 2)", msg)
}
