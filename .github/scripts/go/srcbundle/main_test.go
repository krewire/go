package main

import (
	"archive/tar"
	"bytes"
	"compress/gzip"
	"encoding/json"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func initRepo(t *testing.T, dir string, files map[string]string) {
	t.Helper()
	for name, body := range files {
		p := filepath.Join(dir, name)
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	for _, args := range [][]string{
		{"init", "-q"},
		{"add", "-A"},
		{"-c", "user.name=t", "-c", "user.email=t@example.invalid", "commit", "-q", "-m", "init"},
		{"remote", "add", "origin", "https://user:secret@example.invalid/org/repo.git"},
	} {
		cmd := exec.Command("git", append([]string{"-C", dir}, args...)...)
		if out, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("git %v: %v\n%s", args, err, out)
		}
	}
}

func workspace(t *testing.T) (core, hub string) {
	t.Helper()
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("git not available")
	}
	base := t.TempDir()
	core, hub = filepath.Join(base, "krewire"), filepath.Join(base, "hub")
	initRepo(t, core, map[string]string{
		"go.work":     "go 1.22\n\nuse (\n\t./errs // core\n\t../hub/mysql\n)\n",
		"errs/go.mod": "module example.com/errs\n",
	})
	initRepo(t, hub, map[string]string{"mysql/go.mod": "module example.com/mysql\n", "README.md": "hub\n"})
	return core, hub
}

func entries(t *testing.T, data []byte) map[string]*tar.Header {
	t.Helper()
	gz, err := gzip.NewReader(bytes.NewReader(data))
	if err != nil {
		t.Fatal(err)
	}
	if gz.Name != "" || !gz.ModTime.IsZero() {
		t.Fatalf("gzip header not normalized: %q %v", gz.Name, gz.ModTime)
	}
	tr := tar.NewReader(gz)
	got := map[string]*tar.Header{}
	for {
		h, err := tr.Next()
		if err == io.EOF {
			return got
		}
		if err != nil {
			t.Fatal(err)
		}
		got[h.Name] = h
	}
}

func TestWriteWorkspaceComplete(t *testing.T) {
	core, hub := workspace(t)
	mtime := time.Unix(1764547200, 0).UTC()
	repos := []Repo{{Name: "krewire", Dir: core, Ref: "HEAD"}, {Name: "hub", Dir: hub, Ref: "HEAD"}}

	var a, b bytes.Buffer
	m, err := Write(&a, "v9.9.9", mtime, repos)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := Write(&b, "v9.9.9", mtime, repos); err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(a.Bytes(), b.Bytes()) {
		t.Fatal("bundle is not reproducible")
	}

	got := entries(t, a.Bytes())
	for _, want := range []string{
		"krewire-v9.9.9/SOURCE-WORKSPACE.json",
		"krewire-v9.9.9/krewire/go.work",
		"krewire-v9.9.9/krewire/errs/go.mod",
		"krewire-v9.9.9/hub/mysql/go.mod",
	} {
		h, ok := got[want]
		if !ok {
			t.Fatalf("missing %s", want)
		}
		if !h.ModTime.Equal(mtime) || h.Uid != 0 || h.Gid != 0 || h.Uname != "" {
			t.Fatalf("%s: header not normalized: %+v", want, h)
		}
	}
	if want := []string{"hub/mysql", "krewire/errs"}; strings.Join(m.Workspace, ",") != strings.Join(want, ",") {
		t.Fatalf("workspace members = %v, want %v", m.Workspace, want)
	}
	raw, _ := json.Marshal(m)
	if strings.Contains(string(raw), "secret") {
		t.Fatalf("manifest leaks credentials: %s", raw)
	}
	if m.Repositories[0].Commit == "" || m.Contract != "workspace-complete" {
		t.Fatalf("manifest incomplete: %+v", m)
	}
}

func TestWriteRejectsMissingMember(t *testing.T) {
	core, _ := workspace(t)
	_, err := Write(io.Discard, "v1", time.Unix(0, 0), []Repo{{Name: "krewire", Dir: core, Ref: "HEAD"}})
	if err == nil || !strings.Contains(err.Error(), "hub/mysql") {
		t.Fatalf("want missing-member error naming hub/mysql, got %v", err)
	}
}

func TestWorkUses(t *testing.T) {
	uses, err := WorkUses([]byte("go 1.22\nuse ./a\nuse (\n  \"./b\" // c\n  ../x/y\n)\n"))
	if err != nil {
		t.Fatal(err)
	}
	if got := strings.Join(uses, " "); got != "../x/y a b" {
		t.Fatalf("uses = %q", got)
	}
	if _, err := WorkUses([]byte("use (\n./a\n")); err == nil {
		t.Fatal("want error for unterminated block")
	}
}

func TestStripCredentials(t *testing.T) {
	for in, want := range map[string]string{
		"https://u:p@github.com/krewire/hub.git": "https://github.com/krewire/hub.git",
		"https://github.com/a@b/c":               "https://github.com/a@b/c",
		"git@github.com:krewire/hub.git":         "git@github.com:krewire/hub.git",
	} {
		if got := stripCredentials(in); got != want {
			t.Errorf("stripCredentials(%q) = %q, want %q", in, got, want)
		}
	}
}
