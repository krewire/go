package sandbox

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// The test binary doubles as the child program: SANDBOX_HELPER selects a
// behaviour. Run passes it explicitly through Spec.Env, so the helper also
// proves that explicit injection works.
func TestMain(m *testing.M) {
	if mode := os.Getenv("SANDBOX_HELPER"); mode != "" {
		helper(mode)
		return
	}
	os.Exit(m.Run())
}

func helper(mode string) {
	switch mode {
	case "env":
		for _, kv := range os.Environ() {
			fmt.Println(kv)
		}
	case "sleep":
		time.Sleep(time.Minute)
	case "flood":
		chunk := strings.Repeat("x", 1024)
		for i := 0; i < 1024; i++ {
			fmt.Print(chunk)
		}
	case "exit3":
		os.Exit(3)
	case "pwd":
		wd, _ := os.Getwd()
		fmt.Print(wd)
	case "leak":
		v := os.Getenv("CHILD_SECRET")
		fmt.Print("token=" + v[:3])
		os.Stdout.Sync()
		time.Sleep(50 * time.Millisecond)
		fmt.Println(v[3:] + " done")
		fmt.Fprintln(os.Stderr, "stderr "+v)
	case "spawn":
		spawnGrandchild()
	}
}

func spec(t *testing.T, mode string) Spec {
	t.Helper()
	root, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	return Spec{Argv: []string{os.Args[0]}, Root: root, Env: map[string]string{"SANDBOX_HELPER": mode},
		Timeout: 20 * time.Second, KillGrace: 200 * time.Millisecond}
}

func TestInheritedSentinelIsNotPassed(t *testing.T) {
	s := spec(t, "env")
	s.ParentEnv = append(os.Environ(), "KREW_SENTINEL=leak-me-1234", "MY_API_TOKEN=tok-5678", "HOME=/home/x")
	s.Env["EXPLICIT_VALUE"] = "declared"
	r := Run(context.Background(), s)
	if r.Reason != ReasonExited || r.ExitCode != 0 {
		t.Fatalf("run: %+v", r)
	}
	for _, leak := range []string{"leak-me-1234", "tok-5678", "KREW_SENTINEL"} {
		if strings.Contains(r.Output, leak) {
			t.Errorf("child saw %q", leak)
		}
	}
	for _, want := range []string{"EXPLICIT_VALUE=declared", "HOME=/home/x", "PATH="} {
		if !strings.Contains(r.Output, want) {
			t.Errorf("child env lacks %q", want)
		}
	}
}

func TestExplicitSecretLikeOverrideRejected(t *testing.T) {
	s := spec(t, "env")
	s.Env["DB_PASSWORD"] = "x"
	if r := Run(context.Background(), s); r.Reason != ReasonStartError || !errors.Is(r.Err, ErrInvalidSpec) {
		t.Fatalf("secret-like override accepted: %+v", r)
	}
}

func TestTimeoutAndCancellation(t *testing.T) {
	s := spec(t, "sleep")
	s.Timeout = 300 * time.Millisecond
	start := time.Now()
	if r := Run(context.Background(), s); r.Reason != ReasonTimeout || r.ExitCode != -1 {
		t.Fatalf("timeout: %+v", r)
	}
	ctx, cancel := context.WithCancel(context.Background())
	time.AfterFunc(200*time.Millisecond, cancel)
	if r := Run(ctx, spec(t, "sleep")); r.Reason != ReasonCancelled {
		t.Fatalf("cancel: %+v", r)
	}
	if d := time.Since(start); d > 10*time.Second {
		t.Fatalf("termination took %v", d)
	}
}

func TestExitCodeAndOutputBound(t *testing.T) {
	if r := Run(context.Background(), spec(t, "exit3")); r.Reason != ReasonExited || r.ExitCode != 3 {
		t.Fatalf("exit: %+v", r)
	}
	s := spec(t, "flood")
	s.MaxOutput = 1000
	r := Run(context.Background(), s)
	if len(r.Output) != 1000 || !r.Truncated || r.Bytes != 1<<20 {
		t.Fatalf("bound: len=%d truncated=%v bytes=%d", len(r.Output), r.Truncated, r.Bytes)
	}
}

func TestWorkingDirectoryIsConfined(t *testing.T) {
	s := spec(t, "pwd")
	if err := os.Mkdir(filepath.Join(s.Root, "sub"), 0o755); err != nil {
		t.Fatal(err)
	}
	s.Dir = "sub"
	if r := Run(context.Background(), s); r.Output != filepath.Join(s.Root, "sub") {
		t.Fatalf("pwd: %+v", r)
	}
	for _, dir := range []string{"..", "../..", "/", "missing", "sub/../../x"} {
		s.Dir = dir
		if r := Run(context.Background(), s); r.Reason != ReasonStartError || !errors.Is(r.Err, ErrInvalidSpec) {
			t.Errorf("dir %q accepted: %+v", dir, r)
		}
	}
	s.Root = ""
	if r := Run(context.Background(), s); r.Reason != ReasonStartError {
		t.Errorf("empty root accepted")
	}
}

func TestArgvIsNotShellInterpreted(t *testing.T) {
	s := spec(t, "")
	s.Argv = []string{"echo hi; touch pwned"}
	if r := Run(context.Background(), s); r.Reason != ReasonStartError {
		t.Fatalf("shell string executed: %+v", r)
	}
	if _, err := os.Stat(filepath.Join(s.Root, "pwned")); !os.IsNotExist(err) {
		t.Fatal("shell interpretation happened")
	}
	if r := Run(context.Background(), Spec{Root: s.Root}); !errors.Is(r.Err, ErrInvalidSpec) {
		t.Fatalf("empty argv: %+v", r)
	}
}

func TestRepeatedStartStop(t *testing.T) {
	for i := 0; i < 10; i++ {
		ctx, cancel := context.WithCancel(context.Background())
		time.AfterFunc(20*time.Millisecond, cancel)
		if r := Run(ctx, spec(t, "sleep")); r.Reason != ReasonCancelled {
			t.Fatalf("iteration %d: %+v", i, r)
		}
	}
}

// TestDeclaredSecretIsInjectedAndMaskedInEverySink resolves a declared
// reference, has the child print it split across two writes on stdout and
// once on stderr, and checks that neither the capture nor the streamed sink
// ever sees the value (#165).
func TestDeclaredSecretIsInjectedAndMaskedInEverySink(t *testing.T) {
	const value = "sentinel-secret-9f8e7d"
	s := spec(t, "leak")
	s.ParentEnv = append(os.Environ(), "HOST_SECRET="+value)
	s.Lookup = func(k string) (string, bool) {
		if k == "HOST_SECRET" {
			return value, true
		}
		return "", false
	}
	s.Secrets = map[string]string{"CHILD_SECRET": "${env:HOST_SECRET}"}
	var streamed strings.Builder
	s.Output = &streamed
	r := Run(context.Background(), s)
	if r.Reason != ReasonExited || r.ExitCode != 0 {
		t.Fatalf("run: %+v", r)
	}
	for name, got := range map[string]string{"capture": r.Output, "stream": streamed.String(), "result": fmt.Sprintf("%+v", r)} {
		if strings.Contains(got, value) || strings.Contains(got, value[3:]) {
			t.Errorf("%s leaked the secret: %q", name, got)
		}
	}
	if !strings.Contains(r.Output, "token=[REDACTED] done") || !strings.Contains(r.Output, "stderr [REDACTED]") {
		t.Errorf("unexpected masked output %q", r.Output)
	}

	s.Secrets = map[string]string{"CHILD_SECRET": "${env:NOT_DECLARED_ON_HOST}"}
	if r := Run(context.Background(), s); r.Reason != ReasonStartError || strings.Contains(r.Err.Error(), value) {
		t.Fatalf("missing reference did not fail closed: %+v", r)
	}
}
