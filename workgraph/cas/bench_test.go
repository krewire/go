package cas

import (
	"bytes"
	"math/rand/v2"
	"os"
	"path/filepath"
	"testing"
)

// BenchmarkWarmHit measures the production hot path for a cached build
// output: verified action lookup plus hard-link restore (#174, < 5 ms).
func BenchmarkWarmHit(b *testing.B) {
	for _, size := range []struct {
		name string
		n    int
	}{{"4KiB", 4 << 10}, {"1MiB", 1 << 20}, {"16MiB", 16 << 20}, {"64MiB", 64 << 20}} {
		b.Run(size.name, func(b *testing.B) {
			s, _ := Open(b.TempDir())
			buf := make([]byte, size.n)
			rng := rand.New(rand.NewPCG(1, 2))
			for i := range buf {
				buf[i] = byte(rng.Uint32())
			}
			d, n, err := s.Put(bytes.NewReader(buf), true)
			if err != nil {
				b.Fatal(err)
			}
			key := Key("bench", size.name)
			if err := s.PutAction(&Action{Key: key, Outputs: []Output{{Name: "app", Digest: d, Size: n, Exec: true}}}); err != nil {
				b.Fatal(err)
			}
			dst := filepath.Join(b.TempDir(), "app")
			b.ReportAllocs()
			for b.Loop() {
				a, err := s.GetAction(key)
				if err != nil {
					b.Fatal(err)
				}
				if err := s.Restore(a.Outputs[0].Digest, dst, true); err != nil {
					b.Fatal(err)
				}
			}
			if _, err := os.Stat(dst); err != nil {
				b.Fatal(err)
			}
		})
	}
}

// BenchmarkHashTree measures Merkle hashing of this module's source tree.
func BenchmarkHashTree(b *testing.B) {
	root, _ := filepath.Abs("..")
	for b.Loop() {
		if _, err := HashTree(root); err != nil {
			b.Fatal(err)
		}
	}
}
