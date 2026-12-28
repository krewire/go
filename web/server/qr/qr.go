// Package qr encodes text as a QR Code (ISO/IEC 18004, byte mode) using only
// the standard library and renders it as SVG. It never touches the network,
// so a preview URL encoded here is not leaked to a third-party QR service
// (krewire/krewire#844).
package qr

import (
	"errors"
	"fmt"
)

// Level is the error correction level.
type Level int

// Error correction levels: L recovers about 7% of the symbol, M about 15%.
const (
	L Level = iota
	M
)

// formatBits are the two error-correction bits of the format information.
var formatBits = [...]int{L: 1, M: 0}

// eccPerBlock and numBlocks are indexed by level and version (1..40), from
// ISO/IEC 18004 table 9.
var (
	eccPerBlock = [2][41]int{
		L: {0, 7, 10, 15, 20, 26, 18, 20, 24, 30, 18, 20, 24, 26, 30, 22, 24, 28, 30, 28, 28, 28, 28, 30, 30, 26, 28, 30, 30, 30, 30, 30, 30, 30, 30, 30, 30, 30, 30, 30, 30},
		M: {0, 10, 16, 26, 18, 24, 16, 18, 22, 22, 26, 30, 22, 22, 24, 24, 28, 28, 26, 26, 26, 26, 28, 28, 28, 28, 28, 28, 28, 28, 28, 28, 28, 28, 28, 28, 28, 28, 28, 28, 28},
	}
	numBlocks = [2][41]int{
		L: {0, 1, 1, 1, 1, 1, 2, 2, 2, 2, 4, 4, 4, 4, 4, 6, 6, 6, 6, 7, 8, 8, 9, 9, 10, 12, 12, 12, 13, 14, 15, 16, 17, 18, 19, 19, 20, 21, 22, 24, 25},
		M: {0, 1, 1, 1, 2, 2, 4, 4, 4, 5, 5, 5, 8, 9, 9, 10, 10, 11, 13, 14, 16, 17, 17, 18, 20, 21, 23, 25, 26, 28, 29, 31, 33, 35, 37, 38, 40, 43, 45, 47, 49},
	}
)

// ErrTooLong is returned when the text does not fit in version 40.
var ErrTooLong = errors.New("qr: text too long")

// Code is an encoded QR Code symbol.
type Code struct {
	Version int
	Level   Level
	Mask    int
	Size    int
	modules [][]bool
	fn      [][]bool
}

// Dark reports whether the module at column x, row y is dark.
func (c *Code) Dark(x, y int) bool {
	return x >= 0 && y >= 0 && x < c.Size && y < c.Size && c.modules[y][x]
}

// Encode encodes text in byte mode with the smallest version that fits at
// the given level, choosing the mask with the lowest penalty.
func Encode(text string, lvl Level) (*Code, error) {
	if lvl != L && lvl != M {
		return nil, fmt.Errorf("qr: unsupported level %d", lvl)
	}
	data := []byte(text)
	ver := 1
	for ; ver <= 40; ver++ {
		cc := 8
		if ver >= 10 {
			cc = 16
		}
		if len(data) < 1<<cc && 4+cc+8*len(data) <= dataCodewords(ver, lvl)*8 {
			break
		}
	}
	if ver > 40 {
		return nil, ErrTooLong
	}
	return encodeVersion(data, ver, lvl, -1), nil
}

func encodeVersion(data []byte, ver int, lvl Level, mask int) *Code {
	cc := 8
	if ver >= 10 {
		cc = 16
	}
	var bb bitBuf
	bb.put(4, 4)
	bb.put(len(data), cc)
	for _, b := range data {
		bb.put(int(b), 8)
	}
	capBits := dataCodewords(ver, lvl) * 8
	bb.put(0, min(4, capBits-bb.n))
	bb.put(0, (8-bb.n%8)%8)
	for pad := 0xEC; bb.n < capBits; pad ^= 0xEC ^ 0x11 {
		bb.put(pad, 8)
	}
	size := ver*4 + 17
	c := &Code{Version: ver, Level: lvl, Size: size, modules: grid(size), fn: grid(size)}
	c.drawFunctionPatterns()
	c.drawCodewords(addECC(bb.b, ver, lvl))
	if mask < 0 {
		best := -1
		for m := 0; m < 8; m++ {
			c.applyMask(m)
			c.drawFormat(m)
			if p := c.penalty(); best < 0 || p < best {
				best, mask = p, m
			}
			c.applyMask(m)
		}
	}
	c.Mask = mask
	c.applyMask(mask)
	c.drawFormat(mask)
	return c
}

func grid(n int) [][]bool {
	g := make([][]bool, n)
	for i := range g {
		g[i] = make([]bool, n)
	}
	return g
}

type bitBuf struct {
	b []byte
	n int
}

func (bb *bitBuf) put(v, bits int) {
	for i := bits - 1; i >= 0; i-- {
		if bb.n%8 == 0 {
			bb.b = append(bb.b, 0)
		}
		if v>>i&1 == 1 {
			bb.b[bb.n/8] |= 0x80 >> (bb.n % 8)
		}
		bb.n++
	}
}

func rawModules(ver int) int {
	r := (16*ver+128)*ver + 64
	if ver >= 2 {
		na := ver/7 + 2
		r -= (25*na-10)*na - 55
		if ver >= 7 {
			r -= 36
		}
	}
	return r
}

func dataCodewords(ver int, lvl Level) int {
	return rawModules(ver)/8 - eccPerBlock[lvl][ver]*numBlocks[lvl][ver]
}

// addECC splits data into blocks, appends Reed-Solomon codewords and
// interleaves them.
func addECC(data []byte, ver int, lvl Level) []byte {
	nb, ecLen := numBlocks[lvl][ver], eccPerBlock[lvl][ver]
	raw := rawModules(ver) / 8
	numShort := nb - raw%nb
	shortLen := raw / nb
	div := rsDivisor(ecLen)
	blocks := make([][]byte, nb)
	k := 0
	for i := range blocks {
		n := shortLen - ecLen
		if i >= numShort {
			n++
		}
		dat := data[k : k+n]
		k += n
		blk := append([]byte(nil), dat...)
		if i < numShort {
			blk = append(blk, 0)
		}
		blocks[i] = append(blk, rsRemainder(dat, div)...)
	}
	var out []byte
	for i := range blocks[0] {
		for j, blk := range blocks {
			if i != shortLen-ecLen || j >= numShort {
				out = append(out, blk[i])
			}
		}
	}
	return out
}

func gfMul(x, y byte) byte {
	z := 0
	for i := 7; i >= 0; i-- {
		z = z<<1 ^ (z>>7)*0x11D
		z ^= int(y>>i&1) * int(x)
	}
	return byte(z)
}

func rsDivisor(degree int) []byte {
	r := make([]byte, degree)
	r[degree-1] = 1
	root := byte(1)
	for i := 0; i < degree; i++ {
		for j := range r {
			r[j] = gfMul(r[j], root)
			if j+1 < len(r) {
				r[j] ^= r[j+1]
			}
		}
		root = gfMul(root, 2)
	}
	return r
}

func rsRemainder(data, div []byte) []byte {
	r := make([]byte, len(div))
	for _, b := range data {
		f := b ^ r[0]
		copy(r, r[1:])
		r[len(r)-1] = 0
		for i := range r {
			r[i] ^= gfMul(div[i], f)
		}
	}
	return r
}
