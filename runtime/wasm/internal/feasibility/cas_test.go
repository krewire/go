package feasibility

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"math/rand/v2"
	"os"
	"path/filepath"
	"testing"
)

// casPath is the prototype sharded layout {h[0:2]}/{h[2:4]}/{h}.
func casPath(root, h string) string {
	return filepath.Join(root, h[:2], h[2:4], h)
}

func casPut(root string, data []byte) (string, error) {
	sum := sha256.Sum256(data)
	h := hex.EncodeToString(sum[:])
	p := casPath(root, h)
	if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
		return "", err
	}
	return h, os.WriteFile(p, data, 0o444)
}

// casGet is a warm-hit lookup: read the object and re-verify its digest so a
// corrupted cache can never be restored.
func casGet(root, h string) ([]byte, bool) {
	data, err := os.ReadFile(casPath(root, h))
	if err != nil {
		return nil, false
	}
	sum := sha256.Sum256(data)
	return data, hex.EncodeToString(sum[:]) == h
}

// BenchmarkCASPrototypeWarmHit measures lookup+verify latency on a populated
// store (10,000 objects) for typical artifact sizes. Target: < 5 ms.
func BenchmarkCASPrototypeWarmHit(b *testing.B) {
	for _, size := range []struct {
		name string
		n    int
	}{{"4KiB", 4 << 10}, {"1MiB", 1 << 20}, {"16MiB", 16 << 20}} {
		b.Run(size.name, func(b *testing.B) {
			root := b.TempDir()
			objects := 10_000
			if size.n >= 1<<20 {
				objects = 64
			}
			rng := rand.New(rand.NewPCG(1, uint64(size.n)))
			keys := make([]string, objects)
			buf := make([]byte, size.n)
			for i := range keys {
				for j := range buf {
					buf[j] = byte(rng.Uint32())
				}
				h, err := casPut(root, buf)
				if err != nil {
					b.Fatal(err)
				}
				keys[i] = h
			}
			b.SetBytes(int64(size.n))
			b.ReportAllocs()
			b.ResetTimer()
			i := 0
			for b.Loop() {
				if _, ok := casGet(root, keys[i%objects]); !ok {
					b.Fatal("miss")
				}
				i++
			}
		})
	}
}

func TestCASPrototypeRoundTrip(t *testing.T) {
	root := t.TempDir()
	data := bytes.Repeat([]byte("krewire"), 100)
	h, err := casPut(root, data)
	if err != nil {
		t.Fatal(err)
	}
	if got, ok := casGet(root, h); !ok || !bytes.Equal(got, data) {
		t.Fatal("round trip failed")
	}
	if err := os.Chmod(casPath(root, h), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(casPath(root, h), []byte("tampered"), 0o644); err != nil {
		t.Fatal(err)
	}
	if _, ok := casGet(root, h); ok {
		t.Fatal("tampered object verified")
	}
}
