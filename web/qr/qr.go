// Package qr encodes text as a QR Code (ISO/IEC 18004, byte mode) using only
// the standard library and renders it as SVG. It never touches the network,
// so a preview URL encoded here is not leaked to a third-party QR service
// (krewire/krewire#844).
package qr

import (
	"bytes"
	"encoding/base64"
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

func (c *Code) set(x, y int, dark bool) {
	c.modules[y][x] = dark
	c.fn[y][x] = true
}

func (c *Code) drawFunctionPatterns() {
	n := c.Size
	for i := 0; i < n; i++ {
		c.set(6, i, i%2 == 0)
		c.set(i, 6, i%2 == 0)
	}
	for _, p := range [][2]int{{3, 3}, {n - 4, 3}, {3, n - 4}} {
		for dy := -4; dy <= 4; dy++ {
			for dx := -4; dx <= 4; dx++ {
				x, y := p[0]+dx, p[1]+dy
				if x >= 0 && y >= 0 && x < n && y < n {
					d := max(abs(dx), abs(dy))
					c.set(x, y, d != 2 && d != 4)
				}
			}
		}
	}
	pos := alignmentPositions(c.Version)
	last := len(pos) - 1
	for i, x := range pos {
		for j, y := range pos {
			if (i == 0 && j == 0) || (i == 0 && j == last) || (i == last && j == 0) {
				continue
			}
			for dy := -2; dy <= 2; dy++ {
				for dx := -2; dx <= 2; dx++ {
					c.set(x+dx, y+dy, max(abs(dx), abs(dy)) != 1)
				}
			}
		}
	}
	c.drawFormat(0) // reserve the format areas
	if c.Version >= 7 {
		rem := c.Version
		for i := 0; i < 12; i++ {
			rem = rem<<1 ^ (rem>>11)*0x1F25
		}
		bits := c.Version<<12 | rem
		for i := 0; i < 18; i++ {
			a, b := n-11+i%3, i/3
			c.set(a, b, bits>>i&1 == 1)
			c.set(b, a, bits>>i&1 == 1)
		}
	}
}

func alignmentPositions(ver int) []int {
	if ver == 1 {
		return nil
	}
	na := ver/7 + 2
	step := (ver*8 + na*3 + 5) / (na*4 - 4) * 2
	pos := make([]int, na)
	pos[0] = 6
	for i, p := na-1, ver*4+10; i >= 1; i, p = i-1, p-step {
		pos[i] = p
	}
	return pos
}

func (c *Code) drawFormat(mask int) {
	data := formatBits[c.Level]<<3 | mask
	rem := data
	for i := 0; i < 10; i++ {
		rem = rem<<1 ^ (rem>>9)*0x537
	}
	bits := (data<<10 | rem) ^ 0x5412
	bit := func(i int) bool { return bits>>i&1 == 1 }
	n := c.Size
	for i := 0; i <= 5; i++ {
		c.set(8, i, bit(i))
	}
	c.set(8, 7, bit(6))
	c.set(8, 8, bit(7))
	c.set(7, 8, bit(8))
	for i := 9; i < 15; i++ {
		c.set(14-i, 8, bit(i))
	}
	for i := 0; i < 8; i++ {
		c.set(n-1-i, 8, bit(i))
	}
	for i := 8; i < 15; i++ {
		c.set(8, n-15+i, bit(i))
	}
	c.set(8, n-8, true)
}

func (c *Code) drawCodewords(data []byte) {
	i, n := 0, c.Size
	for right := n - 1; right >= 1; right -= 2 {
		if right == 6 {
			right = 5
		}
		for vert := 0; vert < n; vert++ {
			for j := 0; j < 2; j++ {
				x := right - j
				y := vert
				if (right+1)&2 == 0 {
					y = n - 1 - vert
				}
				if !c.fn[y][x] && i < len(data)*8 {
					c.modules[y][x] = data[i>>3]>>(7-i&7)&1 == 1
					i++
				}
			}
		}
	}
}

func (c *Code) applyMask(m int) {
	for y := 0; y < c.Size; y++ {
		for x := 0; x < c.Size; x++ {
			var inv bool
			switch m {
			case 0:
				inv = (x+y)%2 == 0
			case 1:
				inv = y%2 == 0
			case 2:
				inv = x%3 == 0
			case 3:
				inv = (x+y)%3 == 0
			case 4:
				inv = (x/3+y/2)%2 == 0
			case 5:
				inv = x*y%2+x*y%3 == 0
			case 6:
				inv = (x*y%2+x*y%3)%2 == 0
			default:
				inv = ((x+y)%2+x*y%3)%2 == 0
			}
			if inv && !c.fn[y][x] {
				c.modules[y][x] = !c.modules[y][x]
			}
		}
	}
}

// penalty scores the symbol with the four rules of ISO/IEC 18004 7.8.3.
func (c *Code) penalty() int {
	n, p, dark := c.Size, 0, 0
	line := func(get func(i int) bool) {
		run := 0
		for i := 0; i < n; i++ {
			if i > 0 && get(i) == get(i-1) {
				run++
			} else {
				if run >= 5 {
					p += run - 2
				}
				run = 1
			}
		}
		if run >= 5 {
			p += run - 2
		}
		// Finder-like 1:1:3:1:1 runs with four light modules on one side;
		// outside the symbol counts as light.
		at := func(i int) bool { return i >= 0 && i < n && get(i) }
		for i := -4; i < n; i++ {
			core := at(i) && !at(i+1) && at(i+2) && at(i+3) && at(i+4) && !at(i+5) && at(i+6)
			if !core {
				continue
			}
			before := !at(i-1) && !at(i-2) && !at(i-3) && !at(i-4)
			after := !at(i+7) && !at(i+8) && !at(i+9) && !at(i+10)
			if before || after {
				p += 40
			}
		}
	}
	for y := 0; y < n; y++ {
		line(func(i int) bool { return c.modules[y][i] })
	}
	for x := 0; x < n; x++ {
		line(func(i int) bool { return c.modules[i][x] })
	}
	for y := 0; y < n; y++ {
		for x := 0; x < n; x++ {
			if c.modules[y][x] {
				dark++
			}
			if x+1 < n && y+1 < n {
				v := c.modules[y][x]
				if v == c.modules[y][x+1] && v == c.modules[y+1][x] && v == c.modules[y+1][x+1] {
					p += 3
				}
			}
		}
	}
	total := n * n
	k := (abs(dark*20-total*10)+total-1)/total - 1
	return p + k*10
}

func abs(x int) int {
	if x < 0 {
		return -x
	}
	return x
}

// SVG renders the code as a standalone SVG document with a quiet zone of
// border modules (4 is the standard minimum).
func (c *Code) SVG(border int) []byte {
	if border < 0 {
		border = 0
	}
	dim := c.Size + 2*border
	var b bytes.Buffer
	fmt.Fprintf(&b, `<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 %d %d" shape-rendering="crispEdges">`, dim, dim)
	b.WriteString(`<rect width="100%" height="100%" fill="#fff"/><path fill="#000" d="`)
	for y := 0; y < c.Size; y++ {
		for x := 0; x < c.Size; x++ {
			if c.modules[y][x] {
				fmt.Fprintf(&b, "M%d %dh1v1h-1z", x+border, y+border)
			}
		}
	}
	b.WriteString(`"/></svg>`)
	return b.Bytes()
}

// DataURI returns the SVG as a data: URI for an <img> src, so the preview
// QR code is shown without any request.
func (c *Code) DataURI(border int) string {
	return "data:image/svg+xml;base64," + base64.StdEncoding.EncodeToString(c.SVG(border))
}
