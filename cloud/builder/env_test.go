package builder

import (
	"context"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"
)

func TestBuildEnv_OnlyAllowListedHostVars(t *testing.T) {
	host := []string{
		"PATH=/usr/bin", "HOME=/root", "GOCACHE=/cache",
		"CLOUD_WEBHOOK_SECRET=whsec", "AWS_SECRET_ACCESS_KEY=aws", "DATABASE_URL=postgres://x",
	}
	env, dropped := BuildEnv(host, map[string]string{
		"APP_MODE":    "prod",
		"GOFLAGS":     "-toolexec=/tmp/evil",
		"GOPROXY":     "https://evil.example",
		"CGO_ENABLED": "1",
		"LD_PRELOAD":  "/tmp/evil.so",
		"PATH":        "/tmp/evil",
	}, "linux", "arm64")

	for _, want := range []string{"PATH=/usr/bin", "HOME=/root", "GOCACHE=/cache", "APP_MODE=prod", "CGO_ENABLED=0", "GOOS=linux", "GOARCH=arm64"} {
		if !slices.Contains(env, want) {
			t.Errorf("expected %q in build env %v", want, env)
		}
	}
	for _, kv := range env {
		for _, banned := range []string{"CLOUD_WEBHOOK_SECRET", "AWS_SECRET_ACCESS_KEY", "DATABASE_URL", "LD_PRELOAD"} {
			if strings.HasPrefix(kv, banned+"=") {
				t.Errorf("server or reserved variable leaked into build env: %q", kv)
			}
		}
		if kv == "GOFLAGS=-toolexec=/tmp/evil" || kv == "PATH=/tmp/evil" || kv == "CGO_ENABLED=1" {
			t.Errorf("project variable overrode a reserved variable: %q", kv)
		}
	}
	wantDropped := []string{"CGO_ENABLED", "GOFLAGS", "GOPROXY", "LD_PRELOAD", "PATH"}
	if !slices.Equal(dropped, wantDropped) {
		t.Errorf("dropped = %v, want %v", dropped, wantDropped)
	}
}

func TestBuilder_IgnoresReservedProjectEnv(t *testing.T) {
	src := t.TempDir()
	_ = os.WriteFile(filepath.Join(src, "go.mod"), []byte("module envcheck\n\ngo 1.27.1\n"), 0o644)
	// If the project GOFLAGS reached the toolchain, -toolexec would point at a
	// missing program and the build would fail.
	_ = os.WriteFile(filepath.Join(src, "main.go"), []byte("package main\nfunc main() {}\n"), 0o644)

	var logs strings.Builder
	ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
	defer cancel()
	res, err := NewBuilder().Build(ctx, BuildOptions{
		SourceDir: src,
		Env:       map[string]string{"GOFLAGS": "-toolexec=/nonexistent"},
		LogWriter: &logs,
	})
	if err != nil {
		t.Fatalf("build error: %v", err)
	}
	if !res.Success {
		t.Fatalf("build failed (a project GOFLAGS must be ignored): %s\n%s", res.ErrorMessage, res.OutputLogs)
	}
	if !strings.Contains(logs.String(), `ignoring reserved build environment variable "GOFLAGS"`) {
		t.Errorf("expected dropped-variable notice in build log, got %q", logs.String())
	}
}

func TestBuilder_TargetDefaults(t *testing.T) {
	src := t.TempDir()
	_ = os.WriteFile(filepath.Join(src, "go.mod"), []byte("module target\n\ngo 1.27.1\n"), 0o644)
	// Fails to compile for any GOOS other than the one the build targets.
	_ = os.WriteFile(filepath.Join(src, "main.go"), []byte("package main\nfunc main() {}\n"), 0o644)
	_ = os.WriteFile(filepath.Join(src, "guard_plan9.go"), []byte("package main\nvar _ int = \"plan9 build\"\n"), 0o644)

	ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
	defer cancel()

	res, err := NewBuilder().Build(ctx, BuildOptions{SourceDir: src, OutputDir: t.TempDir()})
	if err != nil || !res.Success {
		t.Fatalf("host-target build failed: %v %+v", err, res)
	}

	res, err = NewBuilderForTarget("plan9", "amd64").Build(ctx, BuildOptions{SourceDir: src, OutputDir: t.TempDir()})
	if err != nil {
		t.Fatal(err)
	}
	if res.Success || !strings.Contains(res.OutputLogs, "plan9 build") {
		t.Fatalf("builder target was not applied: success=%v logs=%s", res.Success, res.OutputLogs)
	}
}
