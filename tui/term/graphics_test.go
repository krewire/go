package term

import (
	"bytes"
	"image"
	"image/color"
	"strings"
	"testing"
)

func TestGraphicsPrimitives(t *testing.T) {
	var buf bytes.Buffer
	tr := &Terminal{Out: &buf, ColorSupported: true}

	pill := tr.PillBadge("critical", RGB{255, 255, 255}, RGB{220, 38, 38})
	if !strings.Contains(pill, "\x1b[1;38;2;") || !strings.Contains(pill, "48;2;220;38;38m") || !strings.Contains(pill, "CRITICAL") {
		t.Fatalf("unexpected PillBadge: %q", pill)
	}

	grad := tr.GradientText("KREWIRE", RGB{0, 209, 193}, RGB{57, 211, 83}, StyleBold)
	if StringWidth(grad) != 7 {
		t.Fatalf("GradientText visual width = %d, want 7", StringWidth(grad))
	}

	spark := tr.Sparkline([]float64{0, 2, 5, 10, 4, 8}, RGB{0, 209, 193}, RGB{57, 211, 83})
	if StringWidth(spark) != 6 {
		t.Fatalf("Sparkline visual width = %d, want 6", StringWidth(spark))
	}

	bc := NewBrailleCanvas(10, 4)
	bc.Arc(10, 8, 6, 0, 270)
	lines := bc.Lines()
	if len(lines) != 4 {
		t.Fatalf("BrailleCanvas rows = %d, want 4", len(lines))
	}

	img := image.NewRGBA(image.Rect(0, 0, 4, 4))
	img.Set(0, 0, color.RGBA{255, 0, 0, 255})
	img.Set(0, 1, color.RGBA{0, 255, 0, 255})
	hb := RenderHalfBlockImage(tr, img, 4)
	if !strings.Contains(hb, "▀") || !strings.Contains(hb, "38;2;255;0;0;48;2;0;255;0") {
		t.Fatalf("unexpected RenderHalfBlockImage output: %q", hb)
	}

	kitty, err := RenderKittyImage(img, 4, 2)
	if err != nil || !strings.HasPrefix(kitty, "\x1b_Ga=T,f=100") || !strings.HasSuffix(kitty, "\x1b\\") {
		t.Fatalf("unexpected RenderKittyImage: err=%v out=%q", err, kitty)
	}
}
