package ssg

import (
	"bytes"
	"errors"
	"image/png"
	"os/exec"
	"strings"
	"testing"
)

func TestEncodeWebp_NoEncoder(t *testing.T) {
	orig := lookCwebp
	t.Cleanup(func() { lookCwebp = orig })
	lookCwebp = func() (string, error) { return "", exec.ErrNotFound }

	var buf bytes.Buffer
	if err := png.Encode(&buf, goldenSource()); err != nil {
		t.Fatal(err)
	}
	if _, err := encodeWebp(buf.Bytes(), 80); !errors.Is(err, errWebPEncoderUnavailable) {
		t.Fatalf("encodeWebp without cwebp = %v, want errWebPEncoderUnavailable", err)
	}
	if _, err := encodeWebp([]byte("not an image"), 80); err == nil || !strings.Contains(err.Error(), "webp decode") {
		t.Fatalf("encodeWebp(garbage) = %v, want decode error", err)
	}
}

func TestEncodeWebp_Cwebp(t *testing.T) {
	if _, err := exec.LookPath("cwebp"); err != nil {
		t.Skip("cwebp not installed")
	}
	var buf bytes.Buffer
	if err := png.Encode(&buf, goldenSource()); err != nil {
		t.Fatal(err)
	}
	out, err := encodeWebp(buf.Bytes(), 75)
	if err != nil {
		t.Fatal(err)
	}
	if len(out) < 12 || string(out[:4]) != "RIFF" || string(out[8:12]) != "WEBP" {
		t.Fatalf("output is not a WebP container: % x", out[:min(len(out), 12)])
	}
}
