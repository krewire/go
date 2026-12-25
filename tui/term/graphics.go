package term

import (
	"bytes"
	"encoding/base64"
	"fmt"
	"image"
	"image/png"
	"math"
	"os"
	"strconv"
	"strings"
)

// RGB represents a 24-bit TrueColor value.
type RGB struct {
	R, G, B uint8
}

// Lerp linearly interpolates between c and other by t in [0, 1].
func (c RGB) Lerp(other RGB, t float64) RGB {
	if t <= 0 {
		return c
	}
	if t >= 1 {
		return other
	}
	lerp := func(a, b uint8) uint8 {
		return uint8(math.Round(float64(a) + (float64(b)-float64(a))*t))
	}
	return RGB{
		R: lerp(c.R, other.R),
		G: lerp(c.G, other.G),
		B: lerp(c.B, other.B),
	}
}

// GraphicsProtocol identifies the best graphics capability of the terminal.
type GraphicsProtocol string

const (
	GraphicsNone      GraphicsProtocol = "none"
	GraphicsANSI      GraphicsProtocol = "ansi"
	GraphicsTrueColor GraphicsProtocol = "truecolor"
	GraphicsITerm2    GraphicsProtocol = "iterm2"
	GraphicsKitty     GraphicsProtocol = "kitty"
)

// DetectGraphics inspects environment variables to determine the richest
// supported terminal graphics protocol.
func DetectGraphics(t *Terminal) GraphicsProtocol {
	if t == nil || !t.ColorSupported {
		return GraphicsNone
	}
	termEnv := strings.ToLower(os.Getenv("TERM"))
	termProg := strings.ToLower(os.Getenv("TERM_PROGRAM"))
	if os.Getenv("KITTY_WINDOW_ID") != "" || strings.Contains(termEnv, "kitty") || strings.Contains(termProg, "ghostty") || strings.Contains(termProg, "wezterm") {
		return GraphicsKitty
	}
	if termProg == "iterm.app" || os.Getenv("ITERM_SESSION_ID") != "" {
		return GraphicsITerm2
	}
	ct := strings.ToLower(os.Getenv("COLORTERM"))
	if ct == "truecolor" || ct == "24bit" || strings.Contains(termEnv, "256color") || strings.Contains(termEnv, "truecolor") {
		return GraphicsTrueColor
	}
	return GraphicsANSI
}

// PaintRGBBoth renders sanitized text with 24-bit TrueColor foreground and background.
func (t *Terminal) PaintRGBBoth(text string, fg, bg RGB, styles []Style) string {
	clean := Sanitize(text)
	if t == nil || !t.ColorSupported {
		return clean
	}
	codes := make([]string, 0, len(styles)+10)
	for _, s := range styles {
		codes = append(codes, strconv.Itoa(int(s)))
	}
	codes = append(codes,
		"38", "2", strconv.Itoa(int(fg.R)), strconv.Itoa(int(fg.G)), strconv.Itoa(int(fg.B)),
		"48", "2", strconv.Itoa(int(bg.R)), strconv.Itoa(int(bg.G)), strconv.Itoa(int(bg.B)),
	)
	return "\x1b[" + strings.Join(codes, ";") + "m" + clean + "\x1b[0m"
}

// PillBadge renders a GUI-like solid-background TrueColor badge pill.
func (t *Terminal) PillBadge(label string, fg, bg RGB) string {
	clean := strings.ToUpper(strings.TrimSpace(Sanitize(label)))
	if clean == "" {
		clean = "INFO"
	}
	if t == nil || !t.ColorSupported {
		return "[" + clean + "]"
	}
	return t.PaintRGBBoth(" "+clean+" ", fg, bg, []Style{StyleBold})
}

// GradientText colors each rune of text along a smooth 24-bit RGB gradient.
func (t *Terminal) GradientText(text string, from, to RGB, styles ...Style) string {
	clean := Sanitize(text)
	if t == nil || !t.ColorSupported {
		return clean
	}
	runes := []rune(clean)
	if len(runes) == 0 {
		return ""
	}
	if len(runes) == 1 {
		return t.PaintRGB(string(runes[0]), from.R, from.G, from.B, styles)
	}
	var sb strings.Builder
	last := float64(len(runes) - 1)
	for i, r := range runes {
		c := from.Lerp(to, float64(i)/last)
		sb.WriteString(t.PaintRGB(string(r), c.R, c.G, c.B, styles))
	}
	return sb.String()
}

var sparkBlocks = []rune{'▁', '▂', '▃', '▄', '▅', '▆', '▇', '█'}

// Sparkline renders a compact Unicode sparkline with a smooth RGB gradient.
func (t *Terminal) Sparkline(values []float64, low, high RGB) string {
	if len(values) == 0 {
		return ""
	}
	minV, maxV := values[0], values[0]
	for _, v := range values[1:] {
		if v < minV {
			minV = v
		}
		if v > maxV {
			maxV = v
		}
	}
	span := maxV - minV
	var sb strings.Builder
	for _, v := range values {
		ratio := 0.5
		if span > 0 {
			ratio = (v - minV) / span
		}
		idx := int(math.Round(ratio * float64(len(sparkBlocks)-1)))
		if idx < 0 {
			idx = 0
		}
		if idx >= len(sparkBlocks) {
			idx = len(sparkBlocks) - 1
		}
		col := low.Lerp(high, ratio)
		if t != nil && t.ColorSupported {
			sb.WriteString(t.PaintRGB(string(sparkBlocks[idx]), col.R, col.G, col.B, nil))
		} else {
			sb.WriteRune(sparkBlocks[idx])
		}
	}
	return sb.String()
}

// BrailleCanvas provides high-resolution 2x4 sub-pixel vector drawing per cell
// using Unicode Braille Patterns (U+2800..U+28FF).
type BrailleCanvas struct {
	Cols int
	Rows int
	dots []uint8
}

var brailleBits = [4][2]uint8{
	{0x01, 0x08},
	{0x02, 0x10},
	{0x04, 0x20},
	{0x40, 0x80},
}

// NewBrailleCanvas creates a canvas measuring cols×rows terminal cells
// (cols*2 by rows*4 addressable sub-pixels).
func NewBrailleCanvas(cols, rows int) *BrailleCanvas {
	if cols < 1 {
		cols = 1
	}
	if rows < 1 {
		rows = 1
	}
	return &BrailleCanvas{Cols: cols, Rows: rows, dots: make([]uint8, cols*rows)}
}

// PixelWidth returns addressable horizontal pixel count.
func (c *BrailleCanvas) PixelWidth() int { return c.Cols * 2 }

// PixelHeight returns addressable vertical pixel count.
func (c *BrailleCanvas) PixelHeight() int { return c.Rows * 4 }

// Set turns on the sub-pixel at (x, y). Out-of-bounds coordinates are ignored.
func (c *BrailleCanvas) Set(x, y int) {
	if x < 0 || y < 0 || x >= c.PixelWidth() || y >= c.PixelHeight() {
		return
	}
	cell := (y/4)*c.Cols + (x / 2)
	c.dots[cell] |= brailleBits[y%4][x%2]
}

// Line draws a Bresenham line between (x0, y0) and (x1, y1).
func (c *BrailleCanvas) Line(x0, y0, x1, y1 int) {
	dx := x1 - x0
	if dx < 0 {
		dx = -dx
	}
	sx := -1
	if x0 < x1 {
		sx = 1
	}
	dy := y1 - y0
	if dy > 0 {
		dy = -dy
	}
	sy := -1
	if y0 < y1 {
		sy = 1
	}
	err := dx + dy
	for {
		c.Set(x0, y0)
		if x0 == x1 && y0 == y1 {
			break
		}
		e2 := 2 * err
		if e2 >= dy {
			err += dy
			x0 += sx
		}
		if e2 <= dx {
			err += dx
			y0 += sy
		}
	}
}

// Arc draws a circular arc in sub-pixel space centered at (cx, cy).
func (c *BrailleCanvas) Arc(cx, cy, radius, startDeg, endDeg float64) {
	steps := int(math.Max(24, math.Abs(endDeg-startDeg)*2))
	for i := 0; i <= steps; i++ {
		deg := startDeg + (endDeg-startDeg)*float64(i)/float64(steps)
		rad := deg * math.Pi / 180
		x := int(math.Round(cx + radius*math.Cos(rad)))
		y := int(math.Round(cy + radius*math.Sin(rad)))
		c.Set(x, y)
	}
}

// Lines renders each terminal row of the Braille canvas as a string.
func (c *BrailleCanvas) Lines() []string {
	out := make([]string, c.Rows)
	for r := 0; r < c.Rows; r++ {
		var sb strings.Builder
		sb.Grow(c.Cols * 3)
		for col := 0; col < c.Cols; col++ {
			sb.WriteRune(rune(0x2800) + rune(c.dots[r*c.Cols+col]))
		}
		out[r] = sb.String()
	}
	return out
}

// RenderHalfBlockImage renders any image.Image into TrueColor Unicode half-block
// pixels (▀), achieving 2 vertical pixels per terminal cell in any modern terminal.
func RenderHalfBlockImage(t *Terminal, img image.Image, maxCols int) string {
	if img == nil {
		return ""
	}
	b := img.Bounds()
	srcW, srcH := b.Dx(), b.Dy()
	if srcW <= 0 || srcH <= 0 {
		return ""
	}
	if maxCols <= 0 || maxCols > srcW {
		maxCols = srcW
	}
	dstW := maxCols
	dstH := int(math.Round(float64(srcH) * float64(dstW) / float64(srcW)))
	if dstH < 2 {
		dstH = 2
	}
	if dstH%2 != 0 {
		dstH++
	}
	sample := func(x, y int) RGB {
		sx := b.Min.X + (x*srcW)/dstW
		sy := b.Min.Y + (y*srcH)/dstH
		r, g, bl, _ := img.At(sx, sy).RGBA()
		return RGB{R: uint8(r >> 8), G: uint8(g >> 8), B: uint8(bl >> 8)}
	}
	var sb strings.Builder
	for y := 0; y < dstH; y += 2 {
		for x := 0; x < dstW; x++ {
			top := sample(x, y)
			bot := sample(x, y+1)
			if t != nil && t.ColorSupported {
				sb.WriteString(t.PaintRGBBoth("▀", top, bot, nil))
			} else {
				lum := (int(top.R) + int(top.G) + int(top.B) + int(bot.R) + int(bot.G) + int(bot.B)) / 6
				switch {
				case lum > 200:
					sb.WriteRune('█')
				case lum > 130:
					sb.WriteRune('▓')
				case lum > 70:
					sb.WriteRune('▒')
				default:
					sb.WriteRune(' ')
				}
			}
		}
		sb.WriteByte('\n')
	}
	return sb.String()
}

// RenderKittyImage encodes img as PNG and emits Kitty inline graphics escape
// sequences for pixel-exact rendering inside Kitty, Ghostty, and WezTerm.
func RenderKittyImage(img image.Image, cols, rows int) (string, error) {
	if img == nil {
		return "", nil
	}
	var pngBuf bytes.Buffer
	if err := png.Encode(&pngBuf, img); err != nil {
		return "", err
	}
	encoded := base64.StdEncoding.EncodeToString(pngBuf.Bytes())
	const chunkSize = 4096
	var out strings.Builder
	for i := 0; i < len(encoded); i += chunkSize {
		end := i + chunkSize
		more := 1
		if end >= len(encoded) {
			end = len(encoded)
			more = 0
		}
		if i == 0 {
			params := fmt.Sprintf("a=T,f=100,m=%d", more)
			if cols > 0 {
				params += fmt.Sprintf(",c=%d", cols)
			}
			if rows > 0 {
				params += fmt.Sprintf(",r=%d", rows)
			}
			out.WriteString("\x1b_G" + params + ";" + encoded[i:end] + "\x1b\\")
		} else {
			out.WriteString("\x1b_Gm=" + strconv.Itoa(more) + ";" + encoded[i:end] + "\x1b\\")
		}
	}
	return out.String(), nil
}
