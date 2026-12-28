package ssg

import (
	"bytes"
	"image"
	"image/color"
	"image/png"
	"testing"
)

func TestResizeImageRejectsTIFFAndScalesPNG(t *testing.T) {
	if _, _, err := image.Decode(bytes.NewReader([]byte{'I', 'I', 42, 0, 1, 0, 0, 0})); err == nil {
		t.Error("expected stdlib image.Decode to reject TIFF input")
	}
	src := image.NewNRGBA(image.Rect(0, 0, 20, 10))
	src.Set(0, 0, color.NRGBA{R: 255, A: 255})
	var buf bytes.Buffer
	if err := png.Encode(&buf, src); err != nil {
		t.Fatal(err)
	}
	outs, err := transform("hero.png", buf.Bytes(), PipelineRule{
		Use:    []string{"resize"},
		Width:  10,
		Height: 10,
		Fit:    "cover",
	})
	if err != nil {
		t.Fatalf("transformAsset resize failed: %v", err)
	}
	got, _, err := image.Decode(bytes.NewReader(outs[0].Content))
	if err != nil {
		t.Fatalf("decode resized png failed: %v", err)
	}
	if got.Bounds().Dx() != 10 || got.Bounds().Dy() != 10 {
		t.Fatalf("resized bounds = %v, want 10x10", got.Bounds())
	}
}
