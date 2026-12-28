package ssg

import (
	"bytes"
	"errors"
	"image/png"
	"log/slog"
	"os/exec"
	"strings"
	"testing"
)

func webpTestPNG(t *testing.T) []byte {
	t.Helper()
	var buf bytes.Buffer
	if err := png.Encode(&buf, pipelineProbeImage(16, 12)); err != nil {
		t.Fatal(err)
	}
	return buf.Bytes()
}

// withoutCwebp makes the webp transformer behave as if cwebp were not
// installed and captures the default slog output.
func withoutCwebp(t *testing.T) *bytes.Buffer {
	t.Helper()
	orig := lookCwebp
	lookCwebp = func() (string, error) { return "", exec.ErrNotFound }
	logs := &bytes.Buffer{}
	prev := slog.Default()
	slog.SetDefault(slog.New(slog.NewTextHandler(logs, nil)))
	t.Cleanup(func() {
		lookCwebp = orig
		slog.SetDefault(prev)
	})
	return logs
}

func TestEncodeWebp_NoEncoder(t *testing.T) {
	withoutCwebp(t)
	if _, err := encodeWebp(webpTestPNG(t), 80); !errors.Is(err, errWebPEncoderUnavailable) {
		t.Fatalf("encodeWebp without cwebp = %v, want errWebPEncoderUnavailable", err)
	}
	if _, err := encodeWebp([]byte("not an image"), 80); err == nil || !strings.Contains(err.Error(), "webp decode") {
		t.Fatalf("encodeWebp(garbage) = %v, want decode error", err)
	}
}

func TestRunPipeline_WebpWithoutEncoderKeepsOriginal(t *testing.T) {
	no := false
	src := string(webpTestPNG(t))
	for _, rule := range []PipelineRule{
		{Glob: "*.png", Use: []string{"webp"}},
		{Glob: "*.png", Use: []string{"webp"}, Original: &no},
	} {
		logs := withoutCwebp(t)
		res, err := RunPipeline(map[string]string{"a.png": src}, []PipelineRule{rule})
		if err != nil {
			t.Fatalf("original=%v: %v", rule.Original, err)
		}
		if len(res.Assets) != 1 || res.Assets["a.png"] != src {
			t.Fatalf("original=%v: assets %v, want only the unchanged a.png", rule.Original, keys(res.Assets))
		}
		if got := res.Manifest["a.png"]; got != "/assets/a.png" {
			t.Fatalf("original=%v: manifest a.png = %q", rule.Original, got)
		}
		if !strings.Contains(logs.String(), "webp output skipped") || !strings.Contains(logs.String(), "asset=a.png") {
			t.Fatalf("original=%v: missing log line, got %q", rule.Original, logs.String())
		}
	}
}

func TestRunPipeline_WebpWithoutEncoderHashesOriginal(t *testing.T) {
	no := false
	withoutCwebp(t)
	src := webpTestPNG(t)
	res, err := RunPipeline(map[string]string{"a.png": string(src)}, []PipelineRule{
		{Glob: "*.png", Use: []string{"hash", "webp"}, Original: &no},
	})
	if err != nil {
		t.Fatal(err)
	}
	want := fingerprint("a.png", src)
	if len(res.Assets) != 1 || res.Assets[want] != string(src) {
		t.Fatalf("assets %v, want only %s", keys(res.Assets), want)
	}
}

func TestEncodeWebp_Cwebp(t *testing.T) {
	if _, err := exec.LookPath("cwebp"); err != nil {
		t.Skip("cwebp not installed")
	}
	out, err := encodeWebp(webpTestPNG(t), 75)
	if err != nil {
		t.Fatal(err)
	}
	if len(out) < 12 || string(out[:4]) != "RIFF" || string(out[8:12]) != "WEBP" {
		t.Fatalf("output is not a WebP container: % x", out[:min(len(out), 12)])
	}
	res, err := RunPipeline(map[string]string{"a.png": string(webpTestPNG(t))}, []PipelineRule{{Glob: "*.png", Use: []string{"webp"}}})
	if err != nil {
		t.Fatal(err)
	}
	if _, ok := res.Assets["a.webp"]; !ok {
		t.Fatalf("assets %v, want a.webp", keys(res.Assets))
	}
}

func keys(m map[string]string) []string {
	out := make([]string, 0, len(m))
	for k := range m {
		out = append(out, k)
	}
	return out
}
