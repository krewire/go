package ssg

import (
	"bytes"
	"errors"
	"fmt"
	"image"
	"image/png"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
)

// errWebPEncoderUnavailable is returned by encodeWebp when no WebP encoder
// is installed. The standard library has no WebP encoder, so the pipeline
// delegates to the cwebp tool from libwebp; without it the webp transformer
// logs a warning and keeps the original format.
var errWebPEncoderUnavailable = errors.New("webp: format conversion requires the cwebp encoder (libwebp) on $PATH")

// lookCwebp locates the WebP encoder; tests replace it.
var lookCwebp = func() (string, error) { return exec.LookPath("cwebp") }

// encodeWebp converts any image the pipeline can decode into a lossy WebP
// at quality (1-100, default 80), keeping the RGB values of transparent
// pixels (-exact).
func encodeWebp(b []byte, quality int) ([]byte, error) {
	img, _, err := image.Decode(bytes.NewReader(b))
	if err != nil {
		return nil, fmt.Errorf("webp decode: %w", err)
	}
	if quality <= 0 || quality > 100 {
		quality = 80
	}
	bin, err := lookCwebp()
	if err != nil {
		return nil, errWebPEncoderUnavailable
	}
	dir, err := os.MkdirTemp("", "krewire-webp-")
	if err != nil {
		return nil, err
	}
	defer os.RemoveAll(dir)
	// Hand cwebp a lossless PNG so every decodable input (including GIF,
	// which cwebp cannot read) converts the same way.
	in, out := filepath.Join(dir, "in.png"), filepath.Join(dir, "out.webp")
	var src bytes.Buffer
	if err := png.Encode(&src, img); err != nil {
		return nil, fmt.Errorf("webp: stage input: %w", err)
	}
	if err := os.WriteFile(in, src.Bytes(), 0o600); err != nil {
		return nil, err
	}
	cmd := exec.Command(bin, "-quiet", "-exact", "-q", strconv.Itoa(quality), in, "-o", out)
	if msg, err := cmd.CombinedOutput(); err != nil {
		return nil, fmt.Errorf("webp: cwebp: %w (%s)", err, bytes.TrimSpace(msg))
	}
	return os.ReadFile(out)
}
