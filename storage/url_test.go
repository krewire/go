package storage_test

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	kfs "github.com/krewire/krewire/fs"
	"github.com/krewire/krewire/storage"
)

func TestValidateKeyRejectsTraversal(t *testing.T) {
	for _, k := range []string{"", "/etc/passwd", "../x", "a/../../b", "a/./b", "a//b", `a\b`, "a/\x00b", "a/\nb", strings.Repeat("a", 1025)} {
		if err := storage.ValidateKey(k); !errors.Is(err, storage.ErrInvalidKey) {
			t.Errorf("key %q accepted", k)
		}
	}
	if err := storage.ValidateKey("acme/2026/12/abc.png"); err != nil {
		t.Fatal(err)
	}
}

func TestPublicURLFromConfig(t *testing.T) {
	for _, bad := range []string{"", "ftp://x", "//evil.example.com", "https://u:p@cdn.example.com", "https://cdn.example.com/?sig=secret", "media", "https://"} {
		if _, err := storage.NewPublicURL(bad); err == nil {
			t.Errorf("base %q accepted", bad)
		}
	}
	local, err := storage.NewLocal(t.TempDir(), nil)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := local.URL("a.png"); !errors.Is(err, storage.ErrNoPublicURL) {
		t.Fatalf("no base: %v", err)
	}
	key := "acme/2026/12/a b.png"
	local.PublicBase = "/media/"
	u1, _ := local.URL(key)
	local.PublicBase = "https://cdn.example.com/m"
	u2, _ := local.URL(key)
	if u1 != "/media/acme/2026/12/a%20b.png" || u2 != "https://cdn.example.com/m/acme/2026/12/a%20b.png" {
		t.Fatalf("urls = %s, %s", u1, u2)
	}
	if _, err := local.URL("../secret"); !errors.Is(err, storage.ErrInvalidKey) {
		t.Fatal("traversal key got a URL")
	}
	s3, err := storage.NewS3Store(storage.S3Config{Bucket: "b", PublicBaseURL: "https://cdn.example.com"})
	if err != nil {
		t.Fatal(err)
	}
	if u, _ := s3.URL("k/x.png"); u != "https://cdn.example.com/k/x.png" {
		t.Fatalf("s3 public url = %s", u)
	}
	s3, _ = storage.NewS3Store(storage.S3Config{Bucket: "b", AccessKeyID: "AK", SecretAccessKey: "topsecret", PresignTTL: time.Hour})
	u, err := s3.URL("k/x.png")
	if err != nil || !strings.Contains(u, "X-Amz-Signature=") || strings.Contains(u, "topsecret") {
		t.Fatalf("presigned = %s %v", u, err)
	}
}

func TestListersAndModTime(t *testing.T) {
	m := storage.NewMemoryStore()
	_ = m.Put("a/1.png", []byte("x"))
	_ = m.Put("b/2.png", []byte("y"))
	got, _ := m.List("a/")
	if len(got) != 1 || got[0].Key != "a/1.png" || got[0].ModTime.IsZero() {
		t.Fatalf("memory list = %+v", got)
	}
	dir := t.TempDir()
	local, _ := storage.NewLocal(dir, kfs.Default)
	_ = local.Put("t1/2026/12/x.png", []byte("x"))
	outside := t.TempDir()
	_ = os.WriteFile(filepath.Join(outside, "secret"), []byte("s"), 0o600)
	_ = os.Symlink(outside, filepath.Join(dir, "t1", "link"))
	got, err := local.List("t1/")
	if err != nil || len(got) != 1 || got[0].Key != "t1/2026/12/x.png" {
		t.Fatalf("local list = %+v %v", got, err)
	}
	if _, err := local.List("../"); err == nil {
		t.Fatal("traversal prefix listed")
	}
}
