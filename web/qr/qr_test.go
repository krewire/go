package qr

import (
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"go/parser"
	"go/token"
	"net/http"
	"strconv"
	"strings"
	"testing"
)

type noNetwork struct{ t *testing.T }

func (n noNetwork) RoundTrip(r *http.Request) (*http.Response, error) {
	n.t.Errorf("network request to %s", r.URL)
	return nil, errors.New("network disabled")
}

// TestNoNetwork proves the QR code is generated locally: the package imports
// no networking package and encoding succeeds with HTTP disabled.
func TestNoNetwork(t *testing.T) {
	old := http.DefaultTransport
	http.DefaultTransport = noNetwork{t}
	defer func() { http.DefaultTransport = old }()

	f, err := parser.ParseFile(token.NewFileSet(), "qr.go", nil, parser.ImportsOnly)
	if err != nil {
		t.Fatal(err)
	}
	for _, imp := range f.Imports {
		p, _ := strconv.Unquote(imp.Path.Value)
		if strings.HasPrefix(p, "net") || strings.Contains(p, ".") {
			t.Errorf("qr imports %q", p)
		}
	}
	c, err := Encode("https://shop.example/landing?preview=abc.def", M)
	if err != nil {
		t.Fatal(err)
	}
	svg := string(c.SVG(4))
	if strings.Count(svg, "http") != 1 || !strings.Contains(svg, `xmlns="http://www.w3.org/2000/svg"`) {
		t.Errorf("svg references something besides its namespace: %.120s", svg)
	}
	if !strings.HasPrefix(c.DataURI(4), "data:image/svg+xml;base64,") {
		t.Error("data URI")
	}
}

// TestGolden pins the output for fixed inputs. The symbols were checked
// module-for-module against an independent encoder for every version.
func TestGolden(t *testing.T) {
	for _, tc := range []struct {
		text string
		lvl  Level
		ver  int
		sum  string
	}{
		{"https://shop.example/landing?preview=abc.def", M, 4, "ae81876e67012561236861d0eb48f466928f1a81d17caa2be9800de5aa82d889"},
		{strings.Repeat("krewire ", 40), L, 11, "7613a53567fcaf69cbc918eb754996e456a06ffdd02311e96bf0493cf4b2ce90"},
	} {
		c, err := Encode(tc.text, tc.lvl)
		if err != nil {
			t.Fatal(err)
		}
		h := sha256.Sum256(c.SVG(0))
		if hex.EncodeToString(h[:]) != tc.sum {
			t.Errorf("%q: svg hash changed", tc.text)
		}
		if c.Version != tc.ver {
			t.Errorf("%q: version %d, want %d", tc.text, c.Version, tc.ver)
		}
	}
}

func TestStructure(t *testing.T) {
	c, err := Encode("hello", M)
	if err != nil {
		t.Fatal(err)
	}
	if c.Version != 1 || c.Size != 21 {
		t.Fatalf("version %d size %d", c.Version, c.Size)
	}
	// Finder pattern rows at the top-left corner.
	want := []string{"#######.", "#.....#.", "#.###.#."}
	for y, row := range want {
		for x, ch := range row {
			if c.Dark(x, y) != (ch == '#') {
				t.Fatalf("finder module %d,%d", x, y)
			}
		}
	}
	// Timing pattern alternates.
	for i := 8; i < c.Size-8; i++ {
		if c.Dark(i, 6) != (i%2 == 0) || c.Dark(6, i) != (i%2 == 0) {
			t.Fatalf("timing module %d", i)
		}
	}
	if !c.Dark(8, c.Size-8) {
		t.Error("dark module missing")
	}
	// Both copies of the format information decode to level M and the mask.
	var a, b int
	for i := 0; i <= 5; i++ {
		a |= bit(c.Dark(8, i)) << i
	}
	a |= bit(c.Dark(8, 7))<<6 | bit(c.Dark(8, 8))<<7 | bit(c.Dark(7, 8))<<8
	for i := 9; i < 15; i++ {
		a |= bit(c.Dark(14-i, 8)) << i
	}
	for i := 0; i < 8; i++ {
		b |= bit(c.Dark(c.Size-1-i, 8)) << i
	}
	for i := 8; i < 15; i++ {
		b |= bit(c.Dark(8, c.Size-15+i)) << i
	}
	if a != b {
		t.Fatalf("format copies differ: %x %x", a, b)
	}
	f := (a ^ 0x5412) >> 10
	if f>>3 != formatBits[M] || f&7 != c.Mask {
		t.Errorf("format %b, mask %d", f, c.Mask)
	}
}

func bit(b bool) int {
	if b {
		return 1
	}
	return 0
}

func TestReedSolomon(t *testing.T) {
	// The codeword polynomial (data followed by its remainder) is divisible
	// by the generator: its remainder is zero.
	data := []byte("krewire landing preview")
	div := rsDivisor(10)
	cw := append(append([]byte(nil), data...), rsRemainder(data, div)...)
	for _, v := range rsRemainder(cw, div) {
		if v != 0 {
			t.Fatal("non-zero syndrome")
		}
	}
}

func TestVersionsAndLimits(t *testing.T) {
	c, err := Encode(strings.Repeat("a", 2000), L)
	if err != nil || c.Version < 30 {
		t.Fatalf("large text: v%d %v", c.Version, err)
	}
	if _, err := Encode(strings.Repeat("a", 3000), L); !errors.Is(err, ErrTooLong) {
		t.Errorf("err = %v, want ErrTooLong", err)
	}
	if _, err := Encode("x", Level(7)); err == nil {
		t.Error("unsupported level accepted")
	}
}
