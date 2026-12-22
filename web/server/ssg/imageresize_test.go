package ssg

import (
	"bytes"
	"crypto/sha256"
	"fmt"
	"image"
	"image/png"
	"math/rand"
	"testing"
)

// goldenSource is a deterministic premultiplied image with every alpha
// level, the case where rounding differences would show first.
func goldenSource() image.Image {
	rng := rand.New(rand.NewSource(7))
	img := image.NewRGBA(image.Rect(0, 0, 120, 90))
	for i := 0; i < len(img.Pix); i += 4 {
		a := uint8(rng.Intn(256))
		img.Pix[i+3] = a
		for c := 0; c < 3; c++ {
			img.Pix[i+c] = uint8(rng.Intn(int(a) + 1))
		}
	}
	return img
}

// TestResampleGolden pins the resampler to pixel hashes produced by the
// Lanczos implementation the pipeline used before (disintegration/imaging
// v1.6.2), so resized assets stay byte-identical across the replacement.
func TestResampleGolden(t *testing.T) {
	src := goldenSource()
	for _, tc := range []struct {
		name string
		img  *image.NRGBA
		rect image.Rectangle
		sum  string
	}{
		{"resize width", resizeLanczos(src, 50, 0), image.Rect(0, 0, 50, 38), "fcf4f841e761b29db8d132390cfa0cc794875bf7b505baedef001f2e4cdb7385"},
		{"resize height (upscale)", resizeLanczos(src, 0, 200), image.Rect(0, 0, 267, 200), "0eb8567567285dd3316bd5a8ec293440356ba542928cde5cfda1a9bae9f57397"},
		{"contain", fitLanczos(src, 40, 40), image.Rect(0, 0, 40, 30), "3c5b5642fcac11dacf46d444c5e5127c6e68fe651ee46e7b5073e6d2fe533f17"},
		{"cover", fillLanczos(src, 64, 32), image.Rect(0, 0, 64, 32), "581d03ba483f088fbcb89aa37f4d4377addca88d56100559f51ac15f8836471e"},
	} {
		if tc.img.Rect != tc.rect {
			t.Errorf("%s: bounds %v, want %v", tc.name, tc.img.Rect, tc.rect)
			continue
		}
		if got := fmt.Sprintf("%x", sha256.Sum256(tc.img.Pix)); got != tc.sum {
			t.Errorf("%s: pixel hash %s, want %s", tc.name, got, tc.sum)
		}
	}
}

func TestResampleEdgeCases(t *testing.T) {
	src := goldenSource()
	for name, img := range map[string]*image.NRGBA{
		"negative":  resizeLanczos(src, -1, 10),
		"both zero": resizeLanczos(src, 0, 0),
		"fit zero":  fitLanczos(src, 0, 10),
		"fill zero": fillLanczos(src, 10, 0),
		"empty src": resizeLanczos(image.NewNRGBA(image.Rect(0, 0, 0, 0)), 10, 10),
	} {
		if !img.Rect.Empty() {
			t.Errorf("%s: want empty image, got %v", name, img.Rect)
		}
	}
	if got := fitLanczos(src, 500, 500).Rect; got != image.Rect(0, 0, 120, 90) {
		t.Errorf("contain must not upscale: %v", got)
	}
	// A sub-image with a non-zero origin resamples like its copy.
	sub := src.(*image.RGBA).SubImage(image.Rect(10, 10, 110, 80))
	a, b := resizeLanczos(sub, 30, 20), resizeLanczos(toNRGBA(sub), 30, 20)
	if !bytes.Equal(a.Pix, b.Pix) {
		t.Error("sub-image origin changed the result")
	}
}

func TestRunPipeline_ResizePNG(t *testing.T) {
	var buf bytes.Buffer
	if err := png.Encode(&buf, goldenSource()); err != nil {
		t.Fatal(err)
	}
	res, err := RunPipeline(map[string]string{"assets/hero.png": buf.String()},
		[]PipelineRule{{Glob: "assets/*.png", Use: []string{"resize"}, Width: 60, Height: 60, Fit: "contain"}})
	if err != nil {
		t.Fatal(err)
	}
	img, format, err := image.Decode(bytes.NewReader([]byte(res.Assets["assets/hero.png"])))
	if err != nil {
		t.Fatal(err)
	}
	if format != "png" || img.Bounds() != image.Rect(0, 0, 60, 45) {
		t.Fatalf("resized asset = %s %v, want png 60x45", format, img.Bounds())
	}
}
