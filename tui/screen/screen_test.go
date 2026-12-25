package screen

import (
	"bytes"
	"strings"
	"testing"

	"pkg.krewire.com/go/tui/term"
)

func TestScreenDoubleBufferAndDecode(t *testing.T) {
	var buf bytes.Buffer
	s := NewBufferScreen(&buf, 40, 12)
	bg := FG(226, 232, 240).WithBG(15, 23, 42)
	s.Clear(bg)
	s.DrawBox(0, 0, 40, 12, "Audit", FG(0, 209, 193).WithBG(15, 23, 42), bg)
	s.DrawText(2, 2, 30, "Hello GUI TUI", FG(57, 211, 83).WithBG(15, 23, 42).WithBold())
	s.DrawProgressBar(2, 4, 20, 10, 20, term.RGB{R: 57, G: 211, B: 83}, term.RGB{R: 51, G: 65, B: 85}, bg)
	s.Flush()

	out := buf.String()
	if !strings.Contains(out, "Audit") || !strings.Contains(out, "Hello GUI TUI") || !strings.Contains(out, "█") || !strings.Contains(out, "░") {
		t.Fatalf("missing expected rendered content in flush output")
	}

	// Second Flush without changes emits zero bytes (true diffing).
	buf.Reset()
	s.Flush()
	if buf.Len() != 0 {
		t.Fatalf("expected zero bytes on unchanged flush, got %d", buf.Len())
	}

	// Input decoding checks.
	if ev := DecodeEvent([]byte{27, '[', 'B'}); ev.Kind != EventDown {
		t.Fatalf("expected EventDown, got %+v", ev)
	}
	if ev := DecodeEvent([]byte{27, '[', '<', '0', ';', '1', '0', ';', '5', 'M'}); ev.Kind != EventMouseClick || ev.X != 9 || ev.Y != 4 {
		t.Fatalf("unexpected mouse click: %+v", ev)
	}
	if ev := DecodeEvent([]byte{'q'}); ev.Kind != EventRune || ev.Rune != 'q' {
		t.Fatalf("expected rune q, got %+v", ev)
	}
}
