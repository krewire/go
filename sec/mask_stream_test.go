package sec

import (
	"bytes"
	"errors"
	"math/rand"
	"strings"
	"testing"
)

func maskAll(secrets []string, chunks []string) string {
	var buf bytes.Buffer
	w := NewMaskingWriter(&buf, secrets...)
	for _, c := range chunks {
		_, _ = w.Write([]byte(c))
	}
	_ = w.Close()
	return buf.String()
}

// TestMaskingWriter_EveryBoundary splits the stream at every byte offset.
func TestMaskingWriter_EveryBoundary(t *testing.T) {
	const secret = "s3cr3t-VALUE"
	stream := "before " + secret + " middle " + secret + secret + " after"
	want := strings.ReplaceAll(stream, secret, MaskText)
	for i := 0; i <= len(stream); i++ {
		for j := i; j <= len(stream); j += 3 {
			if got := maskAll([]string{secret}, []string{stream[:i], stream[i:j], stream[j:]}); got != want {
				t.Fatalf("split %d/%d: got %q", i, j, got)
			}
		}
	}
	bytewise := make([]string, len(stream))
	for i := range stream {
		bytewise[i] = stream[i : i+1]
	}
	if got := maskAll([]string{secret}, bytewise); got != want {
		t.Fatalf("byte-at-a-time: got %q", got)
	}
}

func TestMaskingWriter_OverlappingAndRepeated(t *testing.T) {
	got := maskAll([]string{"abcd", "abcdefgh", "efgh"}, []string{"x abcdefgh y abcd z efgh abcdabcd"})
	for _, leak := range []string{"abcd", "efgh"} {
		if strings.Contains(got, leak) {
			t.Fatalf("leaked %q: %q", leak, got)
		}
	}
	if want := "x " + MaskText + " y " + MaskText + " z " + MaskText + " " + MaskText + MaskText; got != want {
		t.Fatalf("got %q want %q", got, want)
	}
}

// TestMaskingWriter_LongRandomStream feeds a long stream with many secrets in
// random chunk sizes and checks no secret survives and the carry stays bounded.
func TestMaskingWriter_LongRandomStream(t *testing.T) {
	rng := rand.New(rand.NewSource(165))
	secrets := []string{"tok_ABCDEFGHIJKLMNOP", "pa55word!", "AKIAEXAMPLE0000", "pa55word!pa55word!"}
	var stream strings.Builder
	for stream.Len() < 1<<20 {
		if rng.Intn(10) == 0 {
			stream.WriteString(secrets[rng.Intn(len(secrets))])
		} else {
			stream.WriteString("log line with ordinary text 1234567890\n")
		}
	}
	s := stream.String()
	longest := 0
	for _, x := range secrets {
		longest = max(longest, len(x))
	}
	var out bytes.Buffer
	w := NewMaskingWriter(&out, secrets...)
	for i := 0; i < len(s); {
		n := 1 + rng.Intn(4096)
		n = min(n, len(s)-i)
		if _, err := w.Write([]byte(s[i : i+n])); err != nil {
			t.Fatal(err)
		}
		if len(w.carry) >= longest {
			t.Fatalf("carry %d exceeds longest secret", len(w.carry))
		}
		i += n
	}
	_ = w.Close()
	for _, sec := range secrets {
		if strings.Contains(out.String(), sec) {
			t.Fatalf("secret %q leaked", sec)
		}
	}
}

// TestMaskingWriter_CloseMasksPartialSecret: a stream cut mid-secret (a killed
// process) must not emit the partial value.
func TestMaskingWriter_CloseMasksPartialSecret(t *testing.T) {
	var buf bytes.Buffer
	w := NewMaskingWriter(&buf, "supersecretvalue")
	_, _ = w.Write([]byte("token=supersec"))
	if err := w.Close(); err != nil {
		t.Fatal(err)
	}
	if got := buf.String(); got != "token="+MaskText {
		t.Fatalf("got %q", got)
	}
	if _, err := w.Write([]byte("x")); !errors.Is(err, ErrWriterClosed) {
		t.Fatalf("write after close: %v", err)
	}
	if err := w.Close(); err != nil {
		t.Fatalf("second close: %v", err)
	}
}

func TestMaskingWriter_IgnoresShortValues(t *testing.T) {
	if got := maskAll([]string{"a", "", "xyz"}, []string{"a xyz"}); got != "a xyz" {
		t.Fatalf("got %q", got)
	}
}

// BenchmarkMaskingWriter: 1 MiB stream, 4 KiB writes, 8 secrets, ~1% secret
// density. Run: go test ./sec -run '^$' -bench MaskingWriter -benchmem
func BenchmarkMaskingWriter(b *testing.B) {
	secrets := []string{"tok_ABCDEFGHIJKLMNOP", "pa55word!", "AKIAEXAMPLE0000", "ghp_0123456789abcdefghijklmnopqrstuv",
		"postgres-pass-1", "jwt.signing.key", "sk-live-000000000000", "session-cookie-value"}
	var sb strings.Builder
	for i := 0; sb.Len() < 1<<20; i++ {
		sb.WriteString("ordinary build output line number with some text\n")
		if i%100 == 0 {
			sb.WriteString(secrets[i%len(secrets)])
		}
	}
	data := []byte(sb.String())
	b.SetBytes(int64(len(data)))
	b.ReportAllocs()
	for b.Loop() {
		w := NewMaskingWriter(discard{}, secrets...)
		for i := 0; i < len(data); i += 4096 {
			_, _ = w.Write(data[i:min(i+4096, len(data))])
		}
		_ = w.Close()
	}
}

type discard struct{}

func (discard) Write(p []byte) (int, error) { return len(p), nil }
