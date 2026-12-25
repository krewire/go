package media

import (
	"bytes"
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

type mockCompressor struct {
	err error
}

func (m mockCompressor) Compress(_ context.Context, srcPath, contentType string) (string, string, string, error) {
	if m.err != nil {
		return "", "", "", m.err
	}
	if isCompressibleImage(contentType) {
		dst := strings.TrimSuffix(srcPath, filepath.Ext(srcPath)) + ".webp"
		if err := os.WriteFile(dst, []byte("RIFFmockWEBP"), 0o640); err != nil {
			return "", "", "", err
		}
		return dst, ".webp", "image/webp", nil
	}
	if isCompressibleVideo(contentType) {
		dst := strings.TrimSuffix(srcPath, filepath.Ext(srcPath)) + ".webm"
		if err := os.WriteFile(dst, []byte("WEBM"), 0o640); err != nil {
			return "", "", "", err
		}
		return dst, ".webm", "video/webm", nil
	}
	return "", "", "", nil
}

func TestAutoCompress(t *testing.T) {
	store, err := NewLocalStore(t.TempDir(), WithCompressor(mockCompressor{}))
	if err != nil {
		t.Fatal(err)
	}

	// PNG -> WebP
	png := []byte{0x89, 0x50, 0x4e, 0x47, 0x0d, 0x0a, 0x1a, 0x0a, 0x00, 0x00, 0x00, 0x0d}
	info, err := store.Save("photo.png", bytes.NewReader(png), 1024)
	if err != nil {
		t.Fatal(err)
	}
	if !info.Compressed || !info.IsImage || info.ContentType != "image/webp" || !strings.HasSuffix(info.Name, ".webp") {
		t.Fatalf("expected compressed webp, got %+v", info)
	}

	// MP4 -> WebM
	mp4 := append([]byte{0x00, 0x00, 0x00, 0x18}, []byte("ftypisom00000000")...)
	vInfo, err := store.Save("clip.mp4", bytes.NewReader(mp4), 1024)
	if err != nil {
		t.Fatal(err)
	}
	if !vInfo.Compressed || !vInfo.IsVideo || vInfo.ContentType != "video/webm" || !strings.HasSuffix(vInfo.Name, ".webm") {
		t.Fatalf("expected compressed webm, got %+v", vInfo)
	}

	// Non-media TXT is untouched
	tInfo, err := store.Save("notes.txt", bytes.NewReader([]byte("hello world")), 1024)
	if err != nil {
		t.Fatal(err)
	}
	if tInfo.Compressed || tInfo.Name != "notes.txt" {
		t.Fatalf("expected txt untouched, got %+v", tInfo)
	}

	// Graceful fallback when encoder is unavailable
	fallbackStore, err := NewLocalStore(t.TempDir(), WithCompressor(mockCompressor{err: ErrEncoderUnavailable}))
	if err != nil {
		t.Fatal(err)
	}
	fbInfo, err := fallbackStore.Save("raw.png", bytes.NewReader(png), 1024)
	if err != nil {
		t.Fatal(err)
	}
	if fbInfo.Compressed || fbInfo.Name != "raw.png" {
		t.Fatalf("expected graceful fallback to raw.png, got %+v", fbInfo)
	}
}
