package ssg

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"image"
	"image/color"
	"image/png"
	"testing"
)

// The expected hashes below were produced by
// golang.org/x/image/draw.CatmullRom.Scale (x/image v0.49.0), which the
// asset pipeline used before catmullRomScale replaced it.

// lcg is a tiny deterministic generator for test fixtures.
type lcg uint32

func (l *lcg) next() uint8 {
	*l = *l*1664525 + 1013904223
	return uint8(*l >> 24)
}

// resizeFixture builds a deterministic image of the given kind.
func resizeFixture(kind string, rect image.Rectangle, seed uint32) image.Image {
	g := lcg(seed)
	each := func(set func(x, y int)) {
		for y := rect.Min.Y; y < rect.Max.Y; y++ {
			for x := rect.Min.X; x < rect.Max.X; x++ {
				set(x, y)
			}
		}
	}
	switch kind {
	case "gray":
		m := image.NewGray(rect)
		each(func(x, y int) { m.SetGray(x, y, color.Gray{g.next()}) })
		return m
	case "gray16":
		m := image.NewGray16(rect)
		each(func(x, y int) { m.SetGray16(x, y, color.Gray16{uint16(g.next())<<8 | uint16(g.next())}) })
		return m
	case "nrgba":
		m := image.NewNRGBA(rect)
		each(func(x, y int) { m.SetNRGBA(x, y, color.NRGBA{g.next(), g.next(), g.next(), g.next()}) })
		return m
	case "nrgba-opaque":
		m := image.NewNRGBA(rect)
		each(func(x, y int) { m.SetNRGBA(x, y, color.NRGBA{g.next(), g.next(), g.next(), 0xff}) })
		return m
	case "nrgba64":
		m := image.NewNRGBA64(rect)
		each(func(x, y int) {
			m.SetNRGBA64(x, y, color.NRGBA64{uint16(g.next()) << 8, uint16(g.next()) << 8, uint16(g.next()) << 8, uint16(g.next())<<8 | 0xff})
		})
		return m
	case "rgba":
		m := image.NewRGBA(rect)
		each(func(x, y int) {
			a := g.next()
			m.SetRGBA(x, y, color.RGBA{g.next() & a, g.next() & a, g.next() & a, a})
		})
		return m
	case "paletted":
		p := color.Palette{color.NRGBA{0, 0, 0, 0}, color.NRGBA{255, 0, 0, 255}, color.NRGBA{0, 200, 50, 128}, color.NRGBA{20, 40, 250, 255}, color.NRGBA{250, 250, 250, 64}}
		m := image.NewPaletted(rect, p)
		each(func(x, y int) { m.SetColorIndex(x, y, g.next()%uint8(len(p))) })
		return m
	case "cmyk":
		m := image.NewCMYK(rect)
		each(func(x, y int) { m.SetCMYK(x, y, color.CMYK{g.next(), g.next(), g.next(), g.next()}) })
		return m
	case "ycbcr444", "ycbcr422", "ycbcr420", "ycbcr440", "ycbcr411":
		ratio := map[string]image.YCbCrSubsampleRatio{
			"ycbcr444": image.YCbCrSubsampleRatio444, "ycbcr422": image.YCbCrSubsampleRatio422,
			"ycbcr420": image.YCbCrSubsampleRatio420, "ycbcr440": image.YCbCrSubsampleRatio440,
			"ycbcr411": image.YCbCrSubsampleRatio411,
		}[kind]
		m := image.NewYCbCr(rect, ratio)
		for i := range m.Y {
			m.Y[i] = g.next()
		}
		for i := range m.Cb {
			m.Cb[i], m.Cr[i] = g.next(), g.next()
		}
		return m
	}
	panic("unknown fixture kind " + kind)
}

var resizeGeometries = []struct {
	src, sr image.Rectangle
	dw, dh  int
}{
	{image.Rect(0, 0, 37, 23), image.Rect(0, 0, 37, 23), 12, 8},  // shrink
	{image.Rect(0, 0, 9, 7), image.Rect(0, 0, 9, 7), 31, 20},     // enlarge
	{image.Rect(0, 0, 40, 30), image.Rect(5, 3, 33, 27), 16, 16}, // crop (cover/fill)
	{image.Rect(2, 1, 19, 14), image.Rect(2, 1, 19, 14), 1, 5},   // offset origin, 1px wide
}

var resizeGolden = []struct {
	kind string
	geo  int
	sum  string
}{
	{"gray", 0, "4a277c80761d929d"},
	{"gray", 1, "906aedee75ba31ae"},
	{"gray", 2, "95caa22abe9507e6"},
	{"gray", 3, "c3a544fe3616e841"},
	{"gray16", 0, "3a746f661ec88b5f"},
	{"gray16", 1, "2d8b7c613958266e"},
	{"gray16", 2, "04ff464d82531cbc"},
	{"gray16", 3, "9f427c5a6b19037b"},
	{"nrgba", 0, "917612a96fd63c7b"},
	{"nrgba", 1, "fc1b6a656a441602"},
	{"nrgba", 2, "bef8b97eb052030a"},
	{"nrgba", 3, "de7f9a8d2d21d4a7"},
	{"nrgba-opaque", 0, "419ee359a239d086"},
	{"nrgba-opaque", 1, "f60b818fa9857a48"},
	{"nrgba-opaque", 2, "ec0a201cff99f4fc"},
	{"nrgba-opaque", 3, "af3fc8aa51177694"},
	{"nrgba64", 0, "53c2b787bebc54cc"},
	{"nrgba64", 1, "413b3294f01353b9"},
	{"nrgba64", 2, "ac4d16febecbf5ed"},
	{"nrgba64", 3, "38ae95f3ea519a65"},
	{"rgba", 0, "ebf6b806db0d1714"},
	{"rgba", 1, "8684647e52a80542"},
	{"rgba", 2, "402e1046012843a4"},
	{"rgba", 3, "062514582b393bad"},
	{"paletted", 0, "fbdcd9883e158b8b"},
	{"paletted", 1, "d5d9b59ec1c5221b"},
	{"paletted", 2, "512c4f467552d6c4"},
	{"paletted", 3, "0f27adc7fd678255"},
	{"cmyk", 0, "7339eb276f3ecff6"},
	{"cmyk", 1, "7f5832f3cf07b63f"},
	{"cmyk", 2, "7eb102abfc7891d5"},
	{"cmyk", 3, "e73ec2b9d5018bdc"},
	{"ycbcr444", 0, "b1f21830de099f77"},
	{"ycbcr444", 1, "9d58cb895d41f70b"},
	{"ycbcr444", 2, "18b80352d8972967"},
	{"ycbcr444", 3, "25885d3175235c1d"},
	{"ycbcr422", 0, "9802a8e25a3cb94b"},
	{"ycbcr422", 1, "ccd129a14e0c5aab"},
	{"ycbcr422", 2, "22e8acccde73bdaf"},
	{"ycbcr422", 3, "9641fddc5a3de049"},
	{"ycbcr420", 0, "fd919d0be8fa009e"},
	{"ycbcr420", 1, "e13aad8256ec856c"},
	{"ycbcr420", 2, "c22925ddfabfbb8a"},
	{"ycbcr420", 3, "27fd78d00b7b8b08"},
	{"ycbcr440", 0, "13015cfbca934f40"},
	{"ycbcr440", 1, "0283ac3fd99fc704"},
	{"ycbcr440", 2, "ee85d73c94de4552"},
	{"ycbcr440", 3, "01aceb45e3dfc271"},
	{"ycbcr411", 0, "f55dfb13af0ab4c1"},
	{"ycbcr411", 1, "8b064239d622e1a3"},
	{"ycbcr411", 2, "4deeb1673a02ce4b"},
	{"ycbcr411", 3, "cda97f4acb16532e"},
}

func pixSum(pix []byte) string {
	s := sha256.Sum256(pix)
	return hex.EncodeToString(s[:8])
}

func TestCatmullRomScaleMatchesXImage(t *testing.T) {
	for _, tc := range resizeGolden {
		g := resizeGeometries[tc.geo]
		src := resizeFixture(tc.kind, g.src, uint32(len(tc.kind)*7+tc.geo))
		dst := image.NewNRGBA(image.Rect(0, 0, g.dw, g.dh))
		catmullRomScale(dst, src, g.sr)
		if got := pixSum(dst.Pix); got != tc.sum {
			t.Errorf("%s geometry %d: pixel hash %s, want %s", tc.kind, tc.geo, got, tc.sum)
		}
	}
}

func TestCatmullRomScaleEmpty(t *testing.T) {
	src := resizeFixture("nrgba", image.Rect(0, 0, 4, 4), 1)
	dst := image.NewNRGBA(image.Rect(0, 0, 0, 3))
	catmullRomScale(dst, src, src.Bounds()) // must not panic
	dst = image.NewNRGBA(image.Rect(0, 0, 3, 3))
	catmullRomScale(dst, src, image.Rect(1, 1, 1, 1))
	for _, b := range dst.Pix {
		if b != 0 {
			t.Fatal("empty source rectangle wrote pixels")
		}
	}
}

func TestCatmullRomScaleIdentity(t *testing.T) {
	src := resizeFixture("nrgba-opaque", image.Rect(0, 0, 8, 6), 9).(*image.NRGBA)
	dst := image.NewNRGBA(src.Bounds())
	catmullRomScale(dst, src, src.Bounds())
	if !bytes.Equal(dst.Pix, src.Pix) {
		t.Fatal("same-size scale of an opaque image changed pixels")
	}
}

func pipelineProbeImage(w, h int) *image.NRGBA {
	m := image.NewNRGBA(image.Rect(0, 0, w, h))
	for y := 0; y < h; y++ {
		for x := 0; x < w; x++ {
			m.SetNRGBA(x, y, color.NRGBA{uint8(x * 255 / w), uint8(y * 255 / h), uint8((x*7 + y*13) % 256), uint8(128 + (x+y)%128)})
		}
	}
	return m
}

func TestRunPipelineResizeMatchesXImage(t *testing.T) {
	var in bytes.Buffer
	if err := png.Encode(&in, pipelineProbeImage(64, 48)); err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		rule PipelineRule
		w, h int
		sum  string
	}{
		{PipelineRule{Glob: "*.png", Use: []string{"resize"}, Width: 20}, 20, 15, "cca0b3c246420b4f"},
		{PipelineRule{Glob: "*.png", Use: []string{"resize"}, Height: 100}, 133, 100, "12266d01a8e774d2"},
		{PipelineRule{Glob: "*.png", Use: []string{"resize"}, Width: 30, Height: 30, Fit: "contain"}, 30, 23, "18741079fa02419c"},
		{PipelineRule{Glob: "*.png", Use: []string{"resize"}, Width: 30, Height: 10, Fit: "cover"}, 30, 10, "626d2483e00e6d12"},
		{PipelineRule{Glob: "*.png", Use: []string{"resize"}, Width: 7, Height: 40, Fit: "fill"}, 7, 40, "6b54e113ce4ad7c1"},
	} {
		res, err := RunPipeline(map[string]string{"a.png": in.String()}, []PipelineRule{tc.rule})
		if err != nil {
			t.Fatal(err)
		}
		img, _, err := image.Decode(bytes.NewReader([]byte(res.Assets["a.png"])))
		if err != nil {
			t.Fatal(err)
		}
		n, ok := img.(*image.NRGBA)
		if !ok {
			t.Fatalf("%+v: decoded %T, want *image.NRGBA", tc.rule, img)
		}
		if n.Rect.Dx() != tc.w || n.Rect.Dy() != tc.h {
			t.Errorf("%+v: size %dx%d, want %dx%d", tc.rule, n.Rect.Dx(), n.Rect.Dy(), tc.w, tc.h)
		}
		if got := pixSum(n.Pix); got != tc.sum {
			t.Errorf("%+v: pixel hash %s, want %s", tc.rule, got, tc.sum)
		}
	}
}
