package ssg

// This file is a standard-library port of the Catmull-Rom kernel scaler of
// golang.org/x/image/draw (draw.CatmullRom.Scale), restricted to what the
// asset pipeline uses: a fresh *image.NRGBA destination, no masks, and a
// source rectangle inside the source bounds. It keeps that package's
// arithmetic step for step, including its per-type source fast paths and the
// explicit float64 conversions that rule out fused multiply-adds, so resized
// assets stay byte-identical. The x/image BSD-3-Clause notice is in NOTICE.

import (
	"image"
	"image/color"
	"math"
)

// catmullRomSupport is the support of the Catmull-Rom kernel.
const catmullRomSupport = 2

// catmullRom is the cubic BC-spline kernel with B=0 and C=0.5.
func catmullRom(t float64) float64 {
	if t < 1 {
		return float64((float64(1.5*t)-2.5)*t*t) + 1
	}
	return float64((float64(float64(float64(-0.5*t)+2.5)*t)-4)*t) + 2
}

// kernelSource is the range of contribs owned by one destination column or
// row, with its inverse total weight and that value divided by 0xffff.
type kernelSource struct {
	i, j               int32
	invTotalWeight     float64
	invTotalWeightFFFF float64
}

// kernelContrib is the weight of one source column or row.
type kernelContrib struct {
	coord  int32
	weight float64
}

// kernelDistrib distributes source columns (or rows) over destination ones.
type kernelDistrib struct {
	sources  []kernelSource
	contribs []kernelContrib
}

// newKernelDistrib distributes sw source columns (or rows) over dw
// destination columns (or rows).
func newKernelDistrib(dw, sw int32) kernelDistrib {
	scale := float64(sw) / float64(dw)
	halfWidth, kernelArgScale := float64(catmullRomSupport), 1.0
	// When shrinking, broaden the effective kernel support so that every
	// source pixel is still visited.
	if scale > 1 {
		halfWidth *= scale
		kernelArgScale = 1 / scale
	}

	// sources temporarily holds each destination column's scaled centre in
	// invTotalWeight and the range of source columns it reads in i and j.
	n, sources := int32(0), make([]kernelSource, dw)
	for x := range sources {
		center := float64((float64(x)+0.5)*scale) - 0.5
		i := int32(math.Floor(center - halfWidth))
		if i < 0 {
			i = 0
		}
		j := int32(math.Ceil(center + halfWidth))
		if j > sw {
			j = sw
			if j < i {
				j = i
			}
		}
		sources[x] = kernelSource{i: i, j: j, invTotalWeight: center}
		n += j - i
	}

	contribs := make([]kernelContrib, 0, n)
	for k, b := range sources {
		totalWeight := 0.0
		l := int32(len(contribs))
		for coord := b.i; coord < b.j; coord++ {
			t := (b.invTotalWeight - float64(coord)) * kernelArgScale
			if t < 0 {
				t = -t
			}
			if t >= catmullRomSupport {
				continue
			}
			weight := catmullRom(t)
			if weight == 0 {
				continue
			}
			totalWeight += weight
			contribs = append(contribs, kernelContrib{coord, weight})
		}
		totalWeight = 1 / totalWeight
		sources[k] = kernelSource{
			i:                  l,
			j:                  int32(len(contribs)),
			invTotalWeight:     totalWeight,
			invTotalWeightFFFF: totalWeight / 0xffff,
		}
	}
	return kernelDistrib{sources, contribs}
}

// ftou converts the range [0.0, 1.0] to [0, 0xffff].
func ftou(f float64) uint16 {
	i := int32(float64(0xffff*f) + 0.5)
	if i > 0xffff {
		return 0xffff
	}
	if i > 0 {
		return uint16(i)
	}
	return 0
}

// clampYCbCr clamps a 16-bit colour channel computed from YCbCr.
func clampYCbCr(v int) int {
	if v < 0 {
		return 0
	}
	if v > 0xffff {
		return 0xffff
	}
	return v
}

// ycbcrToRGB16 is the inline YCbCr to RGB conversion of x/image/draw (the
// same as image/color's YCbCr.RGBA at the time it was written).
func ycbcrToRGB16(yy, cb, cr uint8) (r, g, b int) {
	yy1 := int(yy) * 0x10101
	cb1 := int(cb) - 128
	cr1 := int(cr) - 128
	r = clampYCbCr((yy1 + 91881*cr1) >> 8)
	g = clampYCbCr((yy1 - 22554*cb1 - 46802*cr1) >> 8)
	b = clampYCbCr((yy1 + 116130*cb1) >> 8)
	return r, g, b
}

// catmullRomScale scales the sr part of src into the whole of dst, which
// must be freshly allocated (fully transparent), with the Catmull-Rom
// kernel. It is equivalent to
// draw.CatmullRom.Scale(dst, dst.Bounds(), src, sr, draw.Over, nil) from
// golang.org/x/image/draw when sr lies inside src.Bounds().
func catmullRomScale(dst *image.NRGBA, src image.Image, sr image.Rectangle) {
	dr := dst.Bounds()
	if dr.Empty() || sr.Empty() {
		return
	}
	dw, dh := int32(dr.Dx()), int32(dr.Dy())
	sh := int32(sr.Dy())
	horizontal := newKernelDistrib(dw, int32(sr.Dx()))
	vertical := newKernelDistrib(dh, sh)

	// Pass 1 distributes the source columns over a dw x sh buffer of
	// premultiplied colours scaled to [0, 1].
	tmp := make([][4]float64, dw*sh)
	scaleX(tmp, horizontal, sh, src, sr)

	// Pass 2 distributes the buffer rows over the destination. Over a
	// transparent destination, draw.Over reduces to storing the colour.
	for dx := int32(0); dx < dw; dx++ {
		for dy, s := range vertical.sources {
			var pr, pg, pb, pa float64
			for _, c := range vertical.contribs[s.i:s.j] {
				p := &tmp[c.coord*dw+dx]
				pr += float64(p[0] * c.weight)
				pg += float64(p[1] * c.weight)
				pb += float64(p[2] * c.weight)
				pa += float64(p[3] * c.weight)
			}
			if pr > pa {
				pr = pa
			}
			if pg > pa {
				pg = pa
			}
			if pb > pa {
				pb = pa
			}
			dst.SetRGBA64(dr.Min.X+int(dx), dr.Min.Y+dy, color.RGBA64{
				R: ftou(pr * s.invTotalWeight),
				G: ftou(pg * s.invTotalWeight),
				B: ftou(pb * s.invTotalWeight),
				A: ftou(pa * s.invTotalWeight),
			})
		}
	}
}

// scaleX runs the horizontal pass, reading pixels the way x/image/draw's
// type-specific fast paths do for the types image.Decode returns.
func scaleX(tmp [][4]float64, d kernelDistrib, sh int32, src image.Image, sr image.Rectangle) {
	t := 0
	for y := int32(0); y < sh; y++ {
		sy := sr.Min.Y + int(y)
		for _, s := range d.sources {
			var pr, pg, pb, pa float64
			contribs := d.contribs[s.i:s.j]
			switch src := src.(type) {
			case *image.Gray:
				for _, c := range contribs {
					pi := (sy-src.Rect.Min.Y)*src.Stride + (sr.Min.X + int(c.coord) - src.Rect.Min.X)
					pru := uint32(src.Pix[pi]) * 0x101
					pr += float64(float64(pru) * c.weight)
				}
				pr *= s.invTotalWeightFFFF
				tmp[t] = [4]float64{pr, pr, pr, 1}
				t++
				continue
			case *image.NRGBA:
				for _, c := range contribs {
					pi := (sy-src.Rect.Min.Y)*src.Stride + (sr.Min.X+int(c.coord)-src.Rect.Min.X)*4
					pau := uint32(src.Pix[pi+3]) * 0x101
					pru := uint32(src.Pix[pi+0]) * pau / 0xff
					pgu := uint32(src.Pix[pi+1]) * pau / 0xff
					pbu := uint32(src.Pix[pi+2]) * pau / 0xff
					pr += float64(float64(pru) * c.weight)
					pg += float64(float64(pgu) * c.weight)
					pb += float64(float64(pbu) * c.weight)
					pa += float64(float64(pau) * c.weight)
				}
			case *image.RGBA:
				for _, c := range contribs {
					pi := (sy-src.Rect.Min.Y)*src.Stride + (sr.Min.X+int(c.coord)-src.Rect.Min.X)*4
					pr += float64(float64(uint32(src.Pix[pi+0])*0x101) * c.weight)
					pg += float64(float64(uint32(src.Pix[pi+1])*0x101) * c.weight)
					pb += float64(float64(uint32(src.Pix[pi+2])*0x101) * c.weight)
					pa += float64(float64(uint32(src.Pix[pi+3])*0x101) * c.weight)
				}
			case *image.YCbCr:
				if !ycbcrFastPath(src.SubsampleRatio) {
					// x/image/draw reads these through At, not RGBA64At.
					pr, pg, pb, pa = scaleXAt(contribs, src, sr.Min.X, sy)
					break
				}
				for _, c := range contribs {
					sx := sr.Min.X + int(c.coord)
					pi := (sy-src.Rect.Min.Y)*src.YStride + (sx - src.Rect.Min.X)
					pj := ycbcrChromaOffset(src, sx, sy)
					ru, gu, bu := ycbcrToRGB16(src.Y[pi], src.Cb[pj], src.Cr[pj])
					pr += float64(float64(ru) * c.weight)
					pg += float64(float64(gu) * c.weight)
					pb += float64(float64(bu) * c.weight)
				}
				tmp[t] = [4]float64{
					pr * s.invTotalWeightFFFF,
					pg * s.invTotalWeightFFFF,
					pb * s.invTotalWeightFFFF,
					1,
				}
				t++
				continue
			default:
				pr, pg, pb, pa = scaleXGeneric(contribs, src, sr.Min.X, sy)
			}
			tmp[t] = [4]float64{
				pr * s.invTotalWeightFFFF,
				pg * s.invTotalWeightFFFF,
				pb * s.invTotalWeightFFFF,
				pa * s.invTotalWeightFFFF,
			}
			t++
		}
	}
}

// ycbcrFastPath reports whether x/image/draw has a fast path for ratio.
func ycbcrFastPath(ratio image.YCbCrSubsampleRatio) bool {
	switch ratio {
	case image.YCbCrSubsampleRatio444, image.YCbCrSubsampleRatio422,
		image.YCbCrSubsampleRatio420, image.YCbCrSubsampleRatio440:
		return true
	}
	return false
}

// ycbcrChromaOffset is the Cb/Cr index of (x, y) for the fast-path ratios.
func ycbcrChromaOffset(src *image.YCbCr, x, y int) int {
	switch src.SubsampleRatio {
	case image.YCbCrSubsampleRatio422:
		return (y-src.Rect.Min.Y)*src.CStride + (x/2 - src.Rect.Min.X/2)
	case image.YCbCrSubsampleRatio420:
		return (y/2-src.Rect.Min.Y/2)*src.CStride + (x/2 - src.Rect.Min.X/2)
	case image.YCbCrSubsampleRatio440:
		return (y/2-src.Rect.Min.Y/2)*src.CStride + (x - src.Rect.Min.X)
	}
	return (y-src.Rect.Min.Y)*src.CStride + (x - src.Rect.Min.X)
}

// scaleXGeneric sums the weighted contributions of one destination column
// for any other image type: through RGBA64At when the image provides it,
// else through At().RGBA().
func scaleXGeneric(contribs []kernelContrib, src image.Image, x0, y int) (pr, pg, pb, pa float64) {
	if src, ok := src.(image.RGBA64Image); ok {
		for _, c := range contribs {
			pu := src.RGBA64At(x0+int(c.coord), y)
			pr += float64(float64(pu.R) * c.weight)
			pg += float64(float64(pu.G) * c.weight)
			pb += float64(float64(pu.B) * c.weight)
			pa += float64(float64(pu.A) * c.weight)
		}
		return pr, pg, pb, pa
	}
	return scaleXAt(contribs, src, x0, y)
}

// scaleXAt is scaleXGeneric through At().RGBA().
func scaleXAt(contribs []kernelContrib, src image.Image, x0, y int) (pr, pg, pb, pa float64) {
	for _, c := range contribs {
		pru, pgu, pbu, pau := src.At(x0+int(c.coord), y).RGBA()
		pr += float64(float64(pru) * c.weight)
		pg += float64(float64(pgu) * c.weight)
		pb += float64(float64(pbu) * c.weight)
		pa += float64(float64(pau) * c.weight)
	}
	return pr, pg, pb, pa
}
