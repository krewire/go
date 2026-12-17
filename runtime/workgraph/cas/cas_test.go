package cas

import (
	"bytes"
	"errors"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"
)

func writeTree(t *testing.T, root string, files map[string]string) {
	t.Helper()
	for name, body := range files {
		p := filepath.Join(root, filepath.FromSlash(name))
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
	}
}

func TestHashTreeIsPathIndependentAndSensitive(t *testing.T) {
	files := map[string]string{"go.mod": "module x\n", "main.go": "package main\n", "pkg/a.go": "package pkg\n"}
	a, b := t.TempDir(), t.TempDir()
	writeTree(t, a, files)
	writeTree(t, b, files)
	writeTree(t, b, map[string]string{".git/HEAD": "ref", "node_modules/x/y.js": "1"})
	ha, err := HashTree(a)
	if err != nil {
		t.Fatal(err)
	}
	hb, _ := HashTree(b)
	if ha != hb {
		t.Fatalf("same content, different roots: %s %s", ha, hb)
	}
	writeTree(t, b, map[string]string{"pkg/a.go": "package pkg // edit\n"})
	if hc, _ := HashTree(b); hc == ha {
		t.Fatal("content change not detected")
	}
	writeTree(t, b, map[string]string{"pkg/a.go": "package pkg\n"})
	if runtime.GOOS != "windows" {
		os.Chmod(filepath.Join(b, "main.go"), 0o755)
		if hd, _ := HashTree(b); hd == ha {
			t.Fatal("mode change not detected")
		}
		os.Chmod(filepath.Join(b, "main.go"), 0o644)
		os.Symlink("main.go", filepath.Join(b, "link.go"))
		if _, err := HashTree(b); err == nil || !strings.Contains(err.Error(), "non-hermetic") {
			t.Fatalf("symlink accepted: %v", err)
		}
	}
	if Key("s", "ab", "c") == Key("s", "a", "bc") {
		t.Fatal("key parts are ambiguous")
	}
}

func TestPutRestoreLinksImmutableObjects(t *testing.T) {
	s, _ := Open(t.TempDir())
	d, n, err := s.Put(bytes.NewReader([]byte("artifact")), false)
	if err != nil || n != 8 || !s.Has(d) {
		t.Fatalf("put: %v %d", err, n)
	}
	if d2, _, _ := s.Put(bytes.NewReader([]byte("artifact")), false); d2 != d {
		t.Fatal("not content addressed")
	}
	if !strings.Contains(filepath.ToSlash(s.Path(d)), "/cas/"+string(d[:2])+"/"+string(d[2:4])+"/"+string(d)) {
		t.Fatalf("layout: %s", s.Path(d))
	}
	dst := filepath.Join(t.TempDir(), "out", "a.txt")
	if err := s.Restore(d, dst, false); err != nil {
		t.Fatal(err)
	}
	si, _ := os.Stat(s.Path(d))
	di, _ := os.Stat(dst)
	if !os.SameFile(si, di) {
		t.Fatal("restore did not hard-link")
	}
	if runtime.GOOS != "windows" && si.Mode().Perm() != 0o444 {
		t.Fatalf("object mode %v", si.Mode())
	}
	exe := filepath.Join(t.TempDir(), "bin")
	if err := s.Restore(d, exe, true); err != nil {
		t.Fatal(err)
	}
	ei, _ := os.Stat(exe)
	if os.SameFile(si, ei) || (runtime.GOOS != "windows" && ei.Mode()&0o111 == 0) {
		t.Fatal("exec restore of a non-exec object must copy with +x")
	}
	if err := s.Verify(d); err != nil {
		t.Fatal(err)
	}
}

func TestActionCacheVerifiesAndCountsHits(t *testing.T) {
	s, _ := Open(t.TempDir())
	key := Key("test", "input")
	if _, err := s.GetAction(key); !errors.Is(err, ErrMiss) {
		t.Fatal(err)
	}
	d, n, _ := s.Put(strings.NewReader("bin"), true)
	if err := s.PutAction(&Action{Key: key, Outputs: []Output{{Name: "app", Digest: d, Size: n, Exec: true}}}); err != nil {
		t.Fatal(err)
	}
	a, err := s.GetAction(key)
	if err != nil || a.Outputs[0].Digest != d {
		t.Fatalf("get: %v", err)
	}
	if h, m := s.HitRate(); h != 1 || m != 1 {
		t.Fatalf("hits=%d misses=%d", h, m)
	}
	p, _ := s.actionPath(key)
	os.WriteFile(p, bytes.Replace(mustRead(t, p), []byte(`"app"`), []byte(`"evil"`), 1), 0o644)
	if _, err := s.GetAction(key); !errors.Is(err, ErrCorrupt) {
		t.Fatalf("tampered action: %v", err)
	}
	if err := s.PutAction(&Action{Key: key, Outputs: []Output{{Name: "x", Digest: Digest(key)}}}); err == nil {
		t.Fatal("action with unstored output accepted")
	}
}

func mustRead(t *testing.T, p string) []byte {
	b, err := os.ReadFile(p)
	if err != nil {
		t.Fatal(err)
	}
	return b
}

func TestPruneEvictsLeastRecentlyUsed(t *testing.T) {
	s, _ := Open(t.TempDir())
	var ds []Digest
	for i := range 4 {
		d, _, _ := s.Put(bytes.NewReader(bytes.Repeat([]byte{byte(i)}, 1000)), false)
		old := time.Now().Add(time.Duration(i-10) * time.Hour)
		os.Chtimes(s.Path(d), old, old)
		ds = append(ds, d)
	}
	key := Key("t", "k")
	s.PutAction(&Action{Key: key, Outputs: []Output{{Name: "o", Digest: ds[0]}}})
	r, err := s.Prune(2500)
	if err != nil {
		t.Fatal(err)
	}
	if s.Has(ds[0]) || s.Has(ds[1]) || !s.Has(ds[2]) || !s.Has(ds[3]) {
		t.Fatalf("wrong eviction: %+v", r)
	}
	if r.RemovedObjects != 2 || r.RemovedActions != 1 || r.RemainingBytes > 2500 {
		t.Fatalf("result %+v", r)
	}
	st, _ := s.Status()
	if st.Objects != 2 || st.Actions != 0 || st.Bytes != 2000 {
		t.Fatalf("status %+v", st)
	}
	if err := s.Clean(); err != nil {
		t.Fatal(err)
	}
	if st, _ := s.Status(); st.Objects != 0 {
		t.Fatalf("clean left %d objects", st.Objects)
	}
}
