package media

import (
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
)

// ErrEncoderUnavailable indicates that no external encoder (cwebp/ffmpeg) is installed.
var ErrEncoderUnavailable = errors.New("media: encoder not available")

// Compressor converts stored media files into WebP (images) or WebM (videos).
type Compressor interface {
	Compress(ctx context.Context, srcPath, contentType string) (dstPath, newExt, newContentType string, err error)
}

// ExecCompressor compresses raster images to WebP and videos to WebM using
// cwebp or ffmpeg when available on $PATH (zero-CGO).
type ExecCompressor struct {
	Quality int
}

// NewExecCompressor returns an ExecCompressor with the given WebP quality (1-100).
// Defaults to 82 when quality is outside 1..100.
func NewExecCompressor(quality int) *ExecCompressor {
	if quality < 1 || quality > 100 {
		quality = 82
	}
	return &ExecCompressor{Quality: quality}
}

func isCompressibleImage(contentType string) bool {
	switch strings.ToLower(strings.TrimSpace(contentType)) {
	case "image/jpeg", "image/png", "image/gif", "image/bmp", "image/tiff":
		return true
	default:
		return false
	}
}

func isCompressibleVideo(contentType string) bool {
	switch strings.ToLower(strings.TrimSpace(contentType)) {
	case "video/mp4", "video/quicktime", "video/x-msvideo", "video/x-matroska", "video/mpeg":
		return true
	default:
		return false
	}
}

// Compress converts srcPath to .webp (for compressible raster images) or .webm
// (for compressible videos). Returns ErrEncoderUnavailable when neither cwebp
// nor ffmpeg is installed, and skips output that is larger than the original.
func (c *ExecCompressor) Compress(ctx context.Context, srcPath, contentType string) (string, string, string, error) {
	if isCompressibleImage(contentType) {
		return c.compressImage(ctx, srcPath)
	}
	if isCompressibleVideo(contentType) {
		return c.compressVideo(ctx, srcPath)
	}
	return "", "", "", nil
}

func (c *ExecCompressor) compressImage(ctx context.Context, srcPath string) (string, string, string, error) {
	dstPath := strings.TrimSuffix(srcPath, filepath.Ext(srcPath)) + ".webp"
	q := strconv.Itoa(c.Quality)

	var cmd *exec.Cmd
	if bin, err := exec.LookPath("cwebp"); err == nil {
		cmd = exec.CommandContext(ctx, bin, "-q", q, srcPath, "-o", dstPath)
	} else if bin, err := exec.LookPath("ffmpeg"); err == nil {
		cmd = exec.CommandContext(ctx, bin, "-y", "-i", srcPath, "-c:v", "libwebp", "-quality", q, dstPath)
	} else {
		return "", "", "", ErrEncoderUnavailable
	}

	if out, err := cmd.CombinedOutput(); err != nil {
		_ = os.Remove(dstPath)
		return "", "", "", fmt.Errorf("media: image compression failed: %w (%s)", err, strings.TrimSpace(string(out)))
	}
	if !isSmaller(dstPath, srcPath) {
		_ = os.Remove(dstPath)
		return "", "", "", nil
	}
	return dstPath, ".webp", "image/webp", nil
}

func (c *ExecCompressor) compressVideo(ctx context.Context, srcPath string) (string, string, string, error) {
	bin, err := exec.LookPath("ffmpeg")
	if err != nil {
		return "", "", "", ErrEncoderUnavailable
	}
	dstPath := strings.TrimSuffix(srcPath, filepath.Ext(srcPath)) + ".webm"
	cmd := exec.CommandContext(ctx, bin, "-y", "-i", srcPath, "-c:v", "libvpx-vp9", "-crf", "32", "-b:v", "0", "-c:a", "libopus", dstPath)
	if out, err := cmd.CombinedOutput(); err != nil {
		_ = os.Remove(dstPath)
		return "", "", "", fmt.Errorf("media: video compression failed: %w (%s)", err, strings.TrimSpace(string(out)))
	}
	if !isSmaller(dstPath, srcPath) {
		_ = os.Remove(dstPath)
		return "", "", "", nil
	}
	return dstPath, ".webm", "video/webm", nil
}

func isSmaller(candidate, original string) bool {
	cInfo, err := os.Stat(candidate)
	if err != nil || cInfo.Size() <= 0 {
		return false
	}
	oInfo, err := os.Stat(original)
	if err != nil {
		return false
	}
	return cInfo.Size() < oInfo.Size()
}
