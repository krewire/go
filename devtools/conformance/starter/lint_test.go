package starter

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

func TestArtifactsRejectsEmptyFile(t *testing.T) {
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "app"), nil, 0o755); err != nil {
		t.Fatal(err)
	}
	if _, err := Artifacts(dir); err == nil || !strings.Contains(err.Error(), "app is empty") {
		t.Errorf("err = %v", err)
	}
}

func TestLintIgnore(t *testing.T) {
	for _, tc := range []struct{ rules, want string }{
		{"# comment\n/bin/\n/data\n", ""},
		{"/bin/\n*.log\n", `"*.log" is not anchored`},
		{"/internal/uploads\n", `drops source path internal/uploads/`}, // anchored, still wrong
		{"/internal/*\n!/internal/uploads/\n", "drops source path internal/app.go"},
	} {
		dir := t.TempDir()
		for name, body := range map[string]string{".gitignore": tc.rules, "main.go": "package main\n",
			"internal/app.go": "package internal\n", "internal/uploads/store.go": "package uploads\n"} {
			p := filepath.Join(dir, name)
			if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(p, []byte(body), 0o644); err != nil {
				t.Fatal(err)
			}
		}
		cmd := exec.Command("git", "init", "-q")
		cmd.Dir, cmd.Env = dir, gitEnv()
		if out, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("git init: %v %s", err, out)
		}
		err := LintIgnore(t.Context(), dir)
		if tc.want == "" && err != nil || tc.want != "" && (err == nil || !strings.Contains(err.Error(), tc.want)) {
			t.Errorf("%q: err = %v, want %q", tc.rules, err, tc.want)
		}
	}
}

func TestLintSecrets(t *testing.T) {
	for _, tc := range []struct{ file, body, want string }{
		{"main.go", "package main\n", ""},
		{"key.go", "const k = \"AKIA" + strings.Repeat("A", 16) + "\"\n", "key.go:1 looks like a credential"},
		{"k.pem", "\n-----BEGIN RSA " + "PRIVATE KEY-----\n", "k.pem:2 looks like a credential"},
		{".env.example", "DOKU_SECRET_KEY=hunter2\n", "DOKU_SECRET_KEY must be empty"},
		{".env.example", "# note\nDOKU_SECRET_KEY=sandbox-placeholder\nSMTP_PASSWORD=\nADDR=x\n", ""},
	} {
		dir := t.TempDir()
		for name, body := range map[string]string{".env.example": "", tc.file: tc.body} {
			if name == ".env.example" && tc.file == name {
				body = tc.body
			}
			if err := os.WriteFile(filepath.Join(dir, name), []byte(body), 0o644); err != nil {
				t.Fatal(err)
			}
		}
		err := LintSecrets(dir)
		if tc.want == "" && err != nil || tc.want != "" && (err == nil || !strings.Contains(err.Error(), tc.want)) {
			t.Errorf("%s %q: err = %v, want %q", tc.file, tc.body, err, tc.want)
		}
	}
}
