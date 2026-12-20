package sec_test

import (
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"pkg.krewire.com/go/security/http"
)

// saferootFixture creates <tmp>/ws (the workspace) and <tmp>/outside holding a
// sentinel file and directory that no workspace operation may read, change,
// or delete (#163).
func saferootFixture(t *testing.T) (*sec.SafeWorkspace, string, string) {
	t.Helper()
	base, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	ws, outside := filepath.Join(base, "ws"), filepath.Join(base, "outside")
	for _, d := range []string{ws, filepath.Join(outside, "dir")} {
		if err := os.MkdirAll(d, 0o755); err != nil {
			t.Fatal(err)
		}
	}
	for _, f := range []string{filepath.Join(outside, "sentinel"), filepath.Join(outside, "dir", "keep")} {
		if err := os.WriteFile(f, []byte("SENTINEL"), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	w, err := sec.OpenSafeWorkspace(ws)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { w.Close() })
	return w, ws, outside
}

func assertSentinels(t *testing.T, outside string) {
	t.Helper()
	for _, f := range []string{filepath.Join(outside, "sentinel"), filepath.Join(outside, "dir", "keep")} {
		data, err := os.ReadFile(f)
		if err != nil || string(data) != "SENTINEL" {
			t.Fatalf("outside sentinel %s changed: %q %v", filepath.Base(f), data, err)
		}
	}
	entries, _ := os.ReadDir(outside)
	if len(entries) != 2 {
		t.Fatalf("outside directory gained entries: %v", entries)
	}
}

func symlink(t *testing.T, target, link string) {
	t.Helper()
	if err := os.Symlink(target, link); err != nil {
		t.Skipf("symlinks unavailable: %v", err)
	}
}

func TestSafeWorkspace_RejectsHostileNames(t *testing.T) {
	w, ws, outside := saferootFixture(t)
	names := []string{"../outside/sentinel", "a/../../outside/sentinel", "..\\outside\\sentinel",
		filepath.Join(outside, "sentinel"), "/etc/passwd", `C:\Windows\win.ini`, "c:/x", `\\host\share\x`, "//host/share/x"}
	for _, n := range names {
		if _, err := w.ReadFile(n); !errors.Is(err, sec.ErrPathTraversal) {
			t.Errorf("read %q: want ErrPathTraversal, got %v", n, err)
		}
		if err := w.WriteFile(n, []byte("x"), 0o644); !errors.Is(err, sec.ErrPathTraversal) {
			t.Errorf("write %q: want ErrPathTraversal, got %v", n, err)
		}
		if err := w.Remove(n); !errors.Is(err, sec.ErrPathTraversal) {
			t.Errorf("remove %q: want ErrPathTraversal, got %v", n, err)
		}
		if err := w.RemoveAll(n); !errors.Is(err, sec.ErrPathTraversal) {
			t.Errorf("removeall %q: want ErrPathTraversal, got %v", n, err)
		}
	}
	if err := w.WriteFile(filepath.Join(ws, "inside.txt"), []byte("ok"), 0o644); err != nil {
		t.Errorf("absolute path inside the workspace rejected: %v", err)
	}
	assertSentinels(t, outside)
}

func TestSafeWorkspace_SymlinkEscapes(t *testing.T) {
	w, ws, outside := saferootFixture(t)
	symlink(t, "../outside", filepath.Join(ws, "dirlink"))                   // relative, escaping directory
	symlink(t, "../outside/sentinel", filepath.Join(ws, "filelink"))         // relative, escaping file
	symlink(t, filepath.Join(outside, "sentinel"), filepath.Join(ws, "abs")) // absolute
	symlink(t, "../outside/missing", filepath.Join(ws, "dangling"))          // dangling, escaping
	if err := os.MkdirAll(filepath.Join(ws, "nested", "deep"), 0o755); err != nil {
		t.Fatal(err)
	}
	symlink(t, "../../../outside/dir", filepath.Join(ws, "nested", "deep", "up"))

	for _, n := range []string{"dirlink/sentinel", "filelink", "abs", "nested/deep/up/keep"} {
		if data, err := w.ReadFile(n); err == nil {
			t.Errorf("read %q through escaping symlink returned %q", n, data)
		}
	}
	for _, n := range []string{"dirlink/sentinel", "dirlink/new", "nested/deep/up/keep", "dirlink/sub/new"} {
		if err := w.WriteFile(n, []byte("PWNED"), 0o644); err == nil {
			t.Errorf("write %q through escaping symlink succeeded", n)
		}
	}
	for _, n := range []string{"dirlink/sentinel", "nested/deep/up/keep"} {
		if err := w.Remove(n); err == nil {
			t.Errorf("remove %q through escaping symlink succeeded", n)
		}
		if err := w.RemoveAll(n); err == nil && !strings.Contains(n, "nested") {
			t.Errorf("removeall %q through escaping symlink succeeded", n)
		}
	}
	// Replacing or removing the link itself is confined: the target survives
	// and a dangling escaping link is replaced, not followed.
	if err := w.WriteFile("dangling", []byte("inside"), 0o644); err != nil {
		t.Fatalf("replacing a dangling symlink: %v", err)
	}
	if _, err := os.Lstat(filepath.Join(outside, "missing")); !os.IsNotExist(err) {
		t.Fatal("write through a dangling symlink created a file outside the workspace")
	}
	if err := w.WriteFile("filelink", []byte("replaced"), 0o644); err != nil {
		t.Fatalf("replacing a symlink with a file: %v", err)
	}
	if err := w.RemoveAll("nested"); err != nil {
		t.Fatalf("removeall of a tree containing an escaping link: %v", err)
	}
	if err := w.Remove("dirlink"); err != nil {
		t.Fatalf("removing the link itself: %v", err)
	}
	assertSentinels(t, outside)
}

func TestSafeWorkspace_AtomicWrite(t *testing.T) {
	w, ws, _ := saferootFixture(t)
	if err := w.WriteFile("a/target.txt", []byte("v1"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := w.WriteFileAtomic("a/target.txt", []byte("v2"), 0o600); err != nil {
		t.Fatal(err)
	}
	if data, _ := w.ReadFile("a/target.txt"); string(data) != "v2" {
		t.Fatalf("got %q", data)
	}
	// Failure: the target is a non-empty directory, so the rename fails. The
	// previous target stays intact and no temporary file is left behind.
	if err := w.WriteFile("a/dir/keep", []byte("keep"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := w.WriteFileAtomic("a/dir", []byte("clobber"), 0o644); err == nil {
		t.Fatal("rename over a non-empty directory succeeded")
	}
	if data, err := w.ReadFile("a/dir/keep"); err != nil || string(data) != "keep" {
		t.Fatalf("previous target damaged: %q %v", data, err)
	}
	entries, _ := os.ReadDir(filepath.Join(ws, "a"))
	for _, e := range entries {
		if strings.Contains(e.Name(), "krewire-tmp") {
			t.Fatalf("temporary file left behind: %s", e.Name())
		}
	}
	if err := w.WriteFileAtomic(".", []byte("x"), 0o644); !errors.Is(err, sec.ErrInvalidPath) {
		t.Fatalf("writing the root: %v", err)
	}
}

func TestSafeWorkspace_ErrorsAreTypedAndRelative(t *testing.T) {
	w, ws, outside := saferootFixture(t)
	_, err := w.ReadFile("missing/file.txt")
	if !errors.Is(err, fs.ErrNotExist) {
		t.Fatalf("missing file: want fs.ErrNotExist, got %v", err)
	}
	symlink(t, "../outside", filepath.Join(ws, "esc"))
	errs := []error{err, w.WriteFile("esc/x", nil, 0o644), w.Remove("esc/sentinel"), w.WriteFile("../x", nil, 0o644)}
	for _, e := range errs {
		if e == nil {
			t.Fatal("expected an error")
		}
		if msg := e.Error(); strings.Contains(msg, ws) || strings.Contains(msg, outside) || strings.Contains(msg, filepath.Dir(ws)) {
			t.Errorf("error discloses a host path: %s", msg)
		}
	}
}

// TestSafeWorkspace_RelativeSymlinkSwapRace flips a relative link between an
// inside directory and an escaping one while writing through it. Some writes
// must land inside (the test is not vacuous); none may land outside.
func TestSafeWorkspace_RelativeSymlinkSwapRace(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("relative directory symlinks need privileges on Windows")
	}
	w, ws, outside := saferootFixture(t)
	if err := os.MkdirAll(filepath.Join(ws, "real"), 0o755); err != nil {
		t.Fatal(err)
	}
	link := filepath.Join(ws, "swap")
	symlink(t, "real", link)
	stop, done := make(chan struct{}), make(chan struct{})
	go func() {
		defer close(done)
		for {
			select {
			case <-stop:
				return
			default:
				_ = os.Remove(link)
				_ = os.Symlink("../outside", link)
				_ = os.Remove(link)
				_ = os.Symlink("real", link)
			}
		}
	}()
	ok := 0
	for i := 0; i < 500; i++ {
		if w.WriteFile("swap/pwned", []byte("PWNED"), 0o644) == nil {
			ok++
		}
	}
	close(stop)
	<-done
	if _, err := os.Stat(filepath.Join(outside, "pwned")); !os.IsNotExist(err) {
		t.Fatal("symlink swap redirected a write outside the workspace")
	}
	assertSentinels(t, outside)
	t.Logf("%d/500 writes landed inside the workspace", ok)
}
