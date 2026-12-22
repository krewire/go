package ssg

import (
	"image"
	"image/color"
	"image/jpeg"
	"image/png"
	"io"
	"math"
	"runtime"
	"sync"
)

// This file is the asset pipeline's image resampler, built on image/*. It
// reproduces the separable Lanczos-3 resampling (alpha-weighted, NRGBA
// output) that the pipeline used before it dropped its third-party imaging
// dependency, so resized assets keep the same dimensions and pixels;
// imageresize_test.go pins golden hashes taken from that implementation.

// lanczosSupport is the radius of the Lanczos-3 kernel.
const lanczosSupport = 3.0

func sinc(x float64) float64 {
	if x == 0 {
		return 1
	}
	return math.Sin(math.Pi*x) / (math.Pi * x)
}

func lanczos3(x float64) float64 {
	x = math.Abs(x)
	if x < lanczosSupport {
		return sinc(x) * sinc(x/lanczosSupport)
	}
	return 0
}

type tapWeight struct {
	index  int
	weight float64
}

// resampleWeights returns, for every destination sample, the normalised
// source taps of the Lanczos-3 filter widened by the downscale ratio.
func resampleWeights(dstSize, srcSize int) [][]tapWeight {
	du := float64(srcSize) / float64(dstSize)
	scale := math.Max(du, 1)
	ru := math.Ceil(scale * lanczosSupport)
	out := make([][]tapWeight, dstSize)
	for v := range out {
		fu := (float64(v)+0.5)*du - 0.5
		begin := max(int(math.Ceil(fu-ru)), 0)
		end := min(int(math.Floor(fu+ru)), srcSize-1)
		var taps []tapWeight
		var sum float64
		for u := begin; u <= end; u++ {
			if w := lanczos3((float64(u) - fu) / scale); w != 0 {
				sum += w
				taps = append(taps, tapWeight{u, w})
			}
		}
		if sum != 0 {
			for i := range taps {
				taps[i].weight /= sum
			}
		}
		out[v] = taps
	}
	return out
}

func clampByte(x float64) uint8 {
	v := int64(x + 0.5)
	if v > 255 {
		return 255
	}
	if v > 0 {
		return uint8(v)
	}
	return 0
}

// toNRGBA returns img as a zero-origin *image.NRGBA, copying pixels.
// Premultiplied and 16-bit sources are reduced to 8-bit non-premultiplied
// samples with the same integer arithmetic the pipeline has always used,
// so resized output stays byte-identical.
func toNRGBA(img image.Image) *image.NRGBA {
	b := img.Bounds()
	w, h := b.Dx(), b.Dy()
	dst := image.NewNRGBA(image.Rect(0, 0, w, h))
	switch src := img.(type) {
	case *image.NRGBA:
		for y := 0; y < h; y++ {
			i := src.PixOffset(b.Min.X, b.Min.Y+y)
			copy(dst.Pix[y*dst.Stride:y*dst.Stride+w*4], src.Pix[i:i+w*4])
		}
		return dst
	case *image.RGBA:
		for y := 0; y < h; y++ {
			i := src.PixOffset(b.Min.X, b.Min.Y+y)
			for x := 0; x < w; x++ {
				s := src.Pix[i+x*4 : i+x*4+4 : i+x*4+4]
				d := dst.Pix[y*dst.Stride+x*4 : y*dst.Stride+x*4+4 : y*dst.Stride+x*4+4]
				switch a := s[3]; a {
				case 0:
				case 0xff:
					copy(d, s)
				default:
					a16 := uint16(a)
					d[0] = uint8(uint16(s[0]) * 0xff / a16)
					d[1] = uint8(uint16(s[1]) * 0xff / a16)
					d[2] = uint8(uint16(s[2]) * 0xff / a16)
					d[3] = a
				}
			}
		}
		return dst
	case *image.NRGBA64:
		for y := 0; y < h; y++ {
			i := src.PixOffset(b.Min.X, b.Min.Y+y)
			for x := 0; x < w; x++ {
				s := src.Pix[i+x*8 : i+x*8+8 : i+x*8+8]
				j := y*dst.Stride + x*4
				dst.Pix[j], dst.Pix[j+1], dst.Pix[j+2], dst.Pix[j+3] = s[0], s[2], s[4], s[6]
			}
		}
		return dst
	case *image.RGBA64:
		for y := 0; y < h; y++ {
			i := src.PixOffset(b.Min.X, b.Min.Y+y)
			for x := 0; x < w; x++ {
				s := src.Pix[i+x*8 : i+x*8+8 : i+x*8+8]
				d := dst.Pix[y*dst.Stride+x*4 : y*dst.Stride+x*4+4 : y*dst.Stride+x*4+4]
				switch a := s[6]; a {
				case 0:
				case 0xff:
					d[0], d[1], d[2] = s[0], s[2], s[4]
				default:
					a32 := uint32(s[6])<<8 | uint32(s[7])
					d[0] = uint8((uint32(s[0])<<8 | uint32(s[1])) * 0xffff / a32 >> 8)
					d[1] = uint8((uint32(s[2])<<8 | uint32(s[3])) * 0xffff / a32 >> 8)
					d[2] = uint8((uint32(s[4])<<8 | uint32(s[5])) * 0xffff / a32 >> 8)
				}
				d[3] = s[6]
			}
		}
		return dst
	}
	for y := 0; y < h; y++ {
		for x := 0; x < w; x++ {
			c := color.NRGBAModel.Convert(img.At(b.Min.X+x, b.Min.Y+y)).(color.NRGBA)
			i := y*dst.Stride + x*4
			dst.Pix[i], dst.Pix[i+1], dst.Pix[i+2], dst.Pix[i+3] = c.R, c.G, c.B, c.A
		}
	}
	return dst
}

// parallelRange runs fn over [0,n) split across GOMAXPROCS workers.
func parallelRange(n int, fn func(lo, hi int)) {
	procs := min(runtime.GOMAXPROCS(0), n)
	if procs <= 1 {
		fn(0, n)
		return
	}
	var wg sync.WaitGroup
	chunk := (n + procs - 1) / procs
	for lo := 0; lo < n; lo += chunk {
		wg.Add(1)
		go func(lo, hi int) {
			defer wg.Done()
			fn(lo, hi)
		}(lo, min(lo+chunk, n))
	}
	wg.Wait()
}

// resample1D filters src along one axis. horizontal selects the x axis.
func resample1D(src *image.NRGBA, size int, horizontal bool) *image.NRGBA {
	w, h := src.Rect.Dx(), src.Rect.Dy()
	var dst *image.NRGBA
	var lines, srcLen int
	if horizontal {
		dst, lines, srcLen = image.NewNRGBA(image.Rect(0, 0, size, h)), h, w
	} else {
		dst, lines, srcLen = image.NewNRGBA(image.Rect(0, 0, w, size)), w, h
	}
	weights := resampleWeights(size, srcLen)
	parallelRange(lines, func(lo, hi int) {
		for line := lo; line < hi; line++ {
			for o, taps := range weights {
				var r, g, b, a float64
				for _, t := range taps {
					var i int
					if horizontal {
						i = line*src.Stride + t.index*4
					} else {
						i = t.index*src.Stride + line*4
					}
					s := src.Pix[i : i+4 : i+4]
					aw := float64(s[3]) * t.weight
					r += float64(s[0]) * aw
					g += float64(s[1]) * aw
					b += float64(s[2]) * aw
					a += aw
				}
				if a == 0 {
					continue
				}
				var j int
				if horizontal {
					j = line*dst.Stride + o*4
				} else {
					j = o*dst.Stride + line*4
				}
				d := dst.Pix[j : j+4 : j+4]
				inv := 1 / a
				d[0], d[1], d[2], d[3] = clampByte(r*inv), clampByte(g*inv), clampByte(b*inv), clampByte(a)
			}
		}
	})
	return dst
}

// resizeLanczos scales img to width×height. A zero dimension preserves the
// aspect ratio (minimum 1px); negative or doubly-zero sizes yield an empty
// image.
func resizeLanczos(img image.Image, width, height int) *image.NRGBA {
	if width < 0 || height < 0 || (width == 0 && height == 0) {
		return &image.NRGBA{}
	}
	srcW, srcH := img.Bounds().Dx(), img.Bounds().Dy()
	if srcW <= 0 || srcH <= 0 {
		return &image.NRGBA{}
	}
	if width == 0 {
		width = int(math.Max(1, math.Floor(float64(height)*float64(srcW)/float64(srcH)+0.5)))
	}
	if height == 0 {
		height = int(math.Max(1, math.Floor(float64(width)*float64(srcH)/float64(srcW)+0.5)))
	}
	out := toNRGBA(img)
	if srcW != width {
		out = resample1D(out, width, true)
	}
	if srcH != height {
		out = resample1D(out, height, false)
	}
	return out
}

// fitLanczos scales img down to fit inside width×height, keeping its aspect
// ratio. Images already inside the box are returned unscaled.
func fitLanczos(img image.Image, width, height int) *image.NRGBA {
	if width <= 0 || height <= 0 {
		return &image.NRGBA{}
	}
	srcW, srcH := img.Bounds().Dx(), img.Bounds().Dy()
	if srcW <= 0 || srcH <= 0 {
		return &image.NRGBA{}
	}
	if srcW <= width && srcH <= height {
		return toNRGBA(img)
	}
	srcAR := float64(srcW) / float64(srcH)
	if srcAR > float64(width)/float64(height) {
		return resizeLanczos(img, width, int(float64(width)/srcAR))
	}
	return resizeLanczos(img, int(float64(height)*srcAR), height)
}

// cropCenter cuts a width×height region from the centre of img.
func cropCenter(img image.Image, width, height int) *image.NRGBA {
	b := img.Bounds()
	pt := image.Pt(b.Min.X+(b.Dx()-width)/2, b.Min.Y+(b.Dy()-height)/2)
	r := image.Rect(0, 0, width, height).Add(pt).Intersect(b)
	if r.Empty() {
		return &image.NRGBA{}
	}
	src := toNRGBA(img)
	r = r.Sub(b.Min)
	dst := image.NewNRGBA(image.Rect(0, 0, r.Dx(), r.Dy()))
	for y := 0; y < r.Dy(); y++ {
		i := src.PixOffset(r.Min.X, r.Min.Y+y)
		copy(dst.Pix[y*dst.Stride:y*dst.Stride+r.Dx()*4], src.Pix[i:i+r.Dx()*4])
	}
	return dst
}

// fillLanczos scales and centre-crops img to exactly width×height.
func fillLanczos(img image.Image, width, height int) *image.NRGBA {
	if width <= 0 || height <= 0 {
		return &image.NRGBA{}
	}
	srcW, srcH := img.Bounds().Dx(), img.Bounds().Dy()
	if srcW <= 0 || srcH <= 0 {
		return &image.NRGBA{}
	}
	if srcW == width && srcH == height {
		return toNRGBA(img)
	}
	srcAR := float64(srcW) / float64(srcH)
	dstAR := float64(width) / float64(height)
	if srcW >= 100 && srcH >= 100 {
		// Crop to the target aspect ratio first, then scale.
		var tmp *image.NRGBA
		if srcAR < dstAR {
			cropH := float64(srcW) * float64(height) / float64(width)
			tmp = cropCenter(img, srcW, int(math.Max(1, cropH)+0.5))
		} else {
			cropW := float64(srcH) * float64(width) / float64(height)
			tmp = cropCenter(img, int(math.Max(1, cropW)+0.5), srcH)
		}
		return resizeLanczos(tmp, width, height)
	}
	// Small sources: scale to cover, then crop.
	var tmp *image.NRGBA
	if srcAR < dstAR {
		tmp = resizeLanczos(img, width, 0)
	} else {
		tmp = resizeLanczos(img, 0, height)
	}
	return cropCenter(tmp, width, height)
}

// pipelineJPEGQuality is the JPEG quality of resized assets.
const pipelineJPEGQuality = 95

// encodeResized writes img as PNG or as JPEG at pipelineJPEGQuality.
func encodeResized(w io.Writer, img image.Image, asPNG bool) error {
	if asPNG {
		return png.Encode(w, img)
	}
	if nrgba, ok := img.(*image.NRGBA); ok && nrgba.Opaque() {
		// Opaque NRGBA and RGBA share a pixel layout; RGBA takes the
		// encoder's fast path.
		img = &image.RGBA{Pix: nrgba.Pix, Stride: nrgba.Stride, Rect: nrgba.Rect}
	}
	return jpeg.Encode(w, img, &jpeg.Options{Quality: pipelineJPEGQuality})
}
