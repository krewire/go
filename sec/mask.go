// Package sec provides security primitives for the Krewire ecosystem.
//
// This file implements the streaming masking writer (MaskingWriter) of the
// 2027 Q1 Phase 0 roadmap (Step 06: Dynamic Secret Hygiene & Stream Masking,
// krewire/krewire#165). MaskingWriter wraps an io.Writer and replaces every
// registered secret value before it reaches the underlying sink, including a
// secret split across arbitrary write boundaries.
package sec

import (
	"bytes"
	"errors"
	"io"
	"sort"
	"sync"
)

// MaskText replaces each secret value in masked output.
const MaskText = "[REDACTED]"

// MinSecretLen is the shortest value MaskingWriter masks; shorter values
// would mask ordinary text and are rejected by ResolveSecretRefs.
const MinSecretLen = 4

// ErrWriterClosed is returned by Write after Close.
var ErrWriterClosed = errors.New("sec: masking writer closed")

// MaskingWriter is an io.Writer that redacts registered secrets from a byte
// stream before forwarding it. It holds back at most (longest secret - 1)
// bytes between writes, so memory is bounded by the secrets, not the stream.
// It is safe for concurrent use.
type MaskingWriter struct {
	mu      sync.Mutex
	dst     io.Writer
	secrets [][]byte // longest first, so a longer secret is never split by a shorter one
	mask    []byte
	carry   []byte
	closed  bool
}

// NewMaskingWriter wraps dst, redacting the given secret values. Values
// shorter than MinSecretLen (after trimming nothing) and duplicates are
// ignored.
func NewMaskingWriter(dst io.Writer, secrets ...string) *MaskingWriter {
	seen := map[string]bool{}
	var list [][]byte
	for _, s := range secrets {
		if len(s) < MinSecretLen || seen[s] {
			continue
		}
		seen[s] = true
		list = append(list, []byte(s))
	}
	sort.SliceStable(list, func(i, j int) bool { return len(list[i]) > len(list[j]) })
	return &MaskingWriter{dst: dst, secrets: list, mask: []byte(MaskText)}
}

// Write implements io.Writer. It reports len(p) on success even though the
// bytes forwarded differ in length.
func (m *MaskingWriter) Write(p []byte) (int, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.closed {
		return 0, ErrWriterClosed
	}
	if len(p) == 0 {
		return 0, nil
	}
	if len(m.secrets) == 0 {
		_, err := m.dst.Write(p)
		return len(p), err
	}
	buf := make([]byte, 0, len(m.carry)+len(p))
	buf = append(append(buf, m.carry...), p...)
	buf = m.redact(buf)
	hold := m.heldSuffix(buf)
	m.carry = append(m.carry[:0], buf[len(buf)-hold:]...)
	if out := buf[:len(buf)-hold]; len(out) > 0 {
		if _, err := m.dst.Write(out); err != nil {
			return 0, err
		}
	}
	return len(p), nil
}

// heldSuffix returns the length of the longest suffix of buf that is a proper
// prefix of some secret: those bytes might complete a secret on the next write.
func (m *MaskingWriter) heldSuffix(buf []byte) int {
	hold := 0
	for _, s := range m.secrets {
		for k := min(len(s)-1, len(buf)); k > hold; k-- {
			if bytes.HasSuffix(buf, s[:k]) {
				hold = k
				break
			}
		}
	}
	return hold
}

// Flush ends the current stream segment: held bytes can no longer complete a
// secret, and because they are a prefix of one they are emitted as MaskText
// (fail closed: a stream cut mid-secret never leaks the partial value).
func (m *MaskingWriter) Flush() error {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.flushLocked()
}

func (m *MaskingWriter) flushLocked() error {
	if len(m.carry) == 0 {
		return nil
	}
	m.carry = m.carry[:0]
	_, err := m.dst.Write(m.mask)
	return err
}

// Close flushes and rejects further writes. It does not close dst.
func (m *MaskingWriter) Close() error {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.closed {
		return nil
	}
	m.closed = true
	return m.flushLocked()
}

func (m *MaskingWriter) redact(data []byte) []byte {
	for _, s := range m.secrets {
		if bytes.Contains(data, s) {
			data = bytes.ReplaceAll(data, s, m.mask)
		}
	}
	return data
}
