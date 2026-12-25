// Package screen provides a lightweight, zero-dependency full-screen TUI
// engine with alternate screen buffer, raw keyboard/mouse input, and
// double-buffered TrueColor cell rendering.
package screen

import (
	"bytes"
	"fmt"
	"io"
	"os"
	"strconv"
	"strings"

	"pkg.krewire.com/go/tui/term"
)

// Cell represents a single terminal character cell with optional TrueColor styling.
type Cell struct {
	Rune  rune
	FG    term.RGB
	BG    term.RGB
	HasFG bool
	HasBG bool
	Bold  bool
	Dim   bool
}

// Style describes foreground/background colors and weight for drawing helpers.
type Style struct {
	FG    term.RGB
	BG    term.RGB
	HasFG bool
	HasBG bool
	Bold  bool
	Dim   bool
}

// FG returns a Style with a TrueColor foreground.
func FG(r, g, b uint8) Style { return Style{FG: term.RGB{R: r, G: g, B: b}, HasFG: true} }

// WithBG adds a TrueColor background to s.
func (s Style) WithBG(r, g, b uint8) Style {
	s.BG = term.RGB{R: r, G: g, B: b}
	s.HasBG = true
	return s
}

// WithBold marks s bold.
func (s Style) WithBold() Style { s.Bold = true; return s }

// WithDim marks s dim.
func (s Style) WithDim() Style { s.Dim = true; return s }

// EventKind identifies a decoded user interaction.
type EventKind int

const (
	EventNone EventKind = iota
	EventRune
	EventUp
	EventDown
	EventLeft
	EventRight
	EventEnter
	EventEsc
	EventTab
	EventCtrlC
	EventMouseClick
	EventScrollUp
	EventScrollDown
)

// Event represents a keyboard or mouse input event.
type Event struct {
	Kind EventKind
	Rune rune
	X, Y int
}

// Screen manages an alternate-screen double-buffered terminal canvas.
type Screen struct {
	Width  int
	Height int
	in     *os.File
	out    io.Writer
	outF   *os.File
	raw    *rawState
	front  []Cell
	back   []Cell
	buf    bytes.Buffer
}

// New creates a Screen writing to out. Call Open() for interactive alt-screen mode.
func New(in, out *os.File, width, height int) *Screen {
	if width < 20 {
		width = 80
	}
	if height < 10 {
		height = 24
	}
	n := width * height
	front := make([]Cell, n)
	back := make([]Cell, n)
	for i := range back {
		back[i] = Cell{Rune: ' '}
	}
	return &Screen{
		Width:  width,
		Height: height,
		in:     in,
		out:    out,
		outF:   out,
		front:  front,
		back:   back,
	}
}

// NewBufferScreen creates an offscreen Screen writing into w (useful for tests).
func NewBufferScreen(w io.Writer, width, height int) *Screen {
	n := width * height
	front := make([]Cell, n)
	back := make([]Cell, n)
	for i := range back {
		back[i] = Cell{Rune: ' '}
	}
	return &Screen{Width: width, Height: height, out: w, front: front, back: back}
}

// Open enters alternate screen mode, enables raw input + SGR mouse tracking, and hides the cursor.
func (s *Screen) Open() error {
	if s.in == nil || !term.IsTerminal(s.in) {
		return fmt.Errorf("screen: stdin is not an interactive terminal")
	}
	st, err := enableRaw(int(s.in.Fd()))
	if err != nil {
		return err
	}
	s.raw = st
	_, _ = io.WriteString(s.out, "\x1b[?1049h\x1b[?25l\x1b[?1000h\x1b[?1006h\x1b[2J")
	return nil
}

// Close restores the normal screen, cursor, mouse mode, and cooked terminal flags.
func (s *Screen) Close() {
	if s.raw != nil {
		_, _ = io.WriteString(s.out, "\x1b[0m\x1b[?1006l\x1b[?1000l\x1b[?25h\x1b[?1049l")
		restoreRaw(int(s.in.Fd()), s.raw)
		s.raw = nil
	}
}

// Resize updates buffer dimensions if the terminal size changed.
func (s *Screen) Resize(width, height int) {
	if width < 20 {
		width = 20
	}
	if height < 10 {
		height = 10
	}
	if width == s.Width && height == s.Height {
		return
	}
	s.Width, s.Height = width, height
	n := width * height
	s.front = make([]Cell, n)
	s.back = make([]Cell, n)
	for i := range s.back {
		s.back[i] = Cell{Rune: ' '}
	}
	_, _ = io.WriteString(s.out, "\x1b[2J")
}

// Clear resets the back buffer to spaces with style st.
func (s *Screen) Clear(st Style) {
	c := Cell{Rune: ' ', FG: st.FG, BG: st.BG, HasFG: st.HasFG, HasBG: st.HasBG, Bold: st.Bold, Dim: st.Dim}
	for i := range s.back {
		s.back[i] = c
	}
}

// Set writes a single cell at (x, y). Out-of-bounds positions are ignored.
func (s *Screen) Set(x, y int, r rune, st Style) {
	if x < 0 || y < 0 || x >= s.Width || y >= s.Height {
		return
	}
	if r == 0 {
		r = ' '
	}
	s.back[y*s.Width+x] = Cell{Rune: r, FG: st.FG, BG: st.BG, HasFG: st.HasFG, HasBG: st.HasBG, Bold: st.Bold, Dim: st.Dim}
}

// FillRect fills a rectangle with r and style st.
func (s *Screen) FillRect(x, y, w, h int, r rune, st Style) {
	for dy := 0; dy < h; dy++ {
		for dx := 0; dx < w; dx++ {
			s.Set(x+dx, y+dy, r, st)
		}
	}
}

// DrawText renders plain text starting at (x, y), stopping at maxW columns.
func (s *Screen) DrawText(x, y, maxW int, text string, st Style) {
	col := 0
	for _, r := range term.Sanitize(text) {
		rw := term.RuneWidth(r)
		if maxW > 0 && col+rw > maxW {
			break
		}
		if rw > 0 {
			s.Set(x+col, y, r, st)
			col += rw
		}
	}
}

// DrawBox draws a rounded window frame with optional title and inner fill.
func (s *Screen) DrawBox(x, y, w, h int, title string, border, fill Style) {
	if w < 2 || h < 2 {
		return
	}
	s.FillRect(x+1, y+1, w-2, h-2, ' ', fill)
	s.Set(x, y, '╭', border)
	s.Set(x+w-1, y, '╮', border)
	s.Set(x, y+h-1, '╰', border)
	s.Set(x+w-1, y+h-1, '╯', border)
	for dx := 1; dx < w-1; dx++ {
		s.Set(x+dx, y, '─', border)
		s.Set(x+dx, y+h-1, '─', border)
	}
	for dy := 1; dy < h-1; dy++ {
		s.Set(x, y+dy, '│', border)
		s.Set(x+w-1, y+dy, '│', border)
	}
	if title != "" && w > 4 {
		clean := " " + term.Sanitize(title) + " "
		tStyle := border
		tStyle.Bold = true
		s.DrawText(x+2, y, w-4, clean, tStyle)
	}
}

// DrawProgressBar renders a smooth horizontal gauge at (x, y).
func (s *Screen) DrawProgressBar(x, y, w, value, total int, fillCol, trackCol term.RGB, bg Style) {
	if w <= 0 {
		return
	}
	if total <= 0 {
		total = 1
	}
	if value < 0 {
		value = 0
	}
	if value > total {
		value = total
	}
	filled := (value * w) / total
	on := bg
	on.FG, on.HasFG, on.Bold = fillCol, true, true
	off := bg
	off.FG, off.HasFG, off.Dim = trackCol, true, true
	for i := 0; i < w; i++ {
		if i < filled {
			s.Set(x+i, y, '█', on)
		} else {
			s.Set(x+i, y, '░', off)
		}
	}
}

// Flush writes only changed cells from the back buffer to the terminal stream.
func (s *Screen) Flush() {
	s.buf.Reset()
	var prevStyle Cell
	hasPrev := false
	lastX, lastY := -2, -2

	for y := 0; y < s.Height; y++ {
		for x := 0; x < s.Width; x++ {
			idx := y*s.Width + x
			c := s.back[idx]
			if c == s.front[idx] {
				continue
			}
			s.front[idx] = c
			if y != lastY || x != lastX+1 {
				s.buf.WriteString("\x1b[")
				s.buf.WriteString(strconv.Itoa(y + 1))
				s.buf.WriteByte(';')
				s.buf.WriteString(strconv.Itoa(x + 1))
				s.buf.WriteByte('H')
			}
			if !hasPrev || c.FG != prevStyle.FG || c.BG != prevStyle.BG || c.HasFG != prevStyle.HasFG || c.HasBG != prevStyle.HasBG || c.Bold != prevStyle.Bold || c.Dim != prevStyle.Dim {
				s.buf.WriteString("\x1b[0")
				if c.Bold {
					s.buf.WriteString(";1")
				}
				if c.Dim {
					s.buf.WriteString(";2")
				}
				if c.HasFG {
					s.buf.WriteString(fmt.Sprintf(";38;2;%d;%d;%d", c.FG.R, c.FG.G, c.FG.B))
				}
				if c.HasBG {
					s.buf.WriteString(fmt.Sprintf(";48;2;%d;%d;%d", c.BG.R, c.BG.G, c.BG.B))
				}
				s.buf.WriteByte('m')
				prevStyle = c
				hasPrev = true
			}
			s.buf.WriteRune(c.Rune)
			lastX, lastY = x, y
		}
	}
	if s.buf.Len() > 0 {
		s.buf.WriteString("\x1b[0m")
		_, _ = s.out.Write(s.buf.Bytes())
	}
}

// ReadEvent blocks until one keyboard or SGR mouse event is read from stdin.
func (s *Screen) ReadEvent() (Event, error) {
	var b [32]byte
	n, err := s.in.Read(b[:])
	if err != nil {
		return Event{}, err
	}
	return DecodeEvent(b[:n]), nil
}

// DecodeEvent parses a raw terminal input byte slice into an Event.
func DecodeEvent(raw []byte) Event {
	if len(raw) == 0 {
		return Event{Kind: EventNone}
	}
	switch raw[0] {
	case 3:
		return Event{Kind: EventCtrlC}
	case 9:
		return Event{Kind: EventTab}
	case 10, 13:
		return Event{Kind: EventEnter}
	case 27:
		if len(raw) == 1 {
			return Event{Kind: EventEsc}
		}
		if len(raw) >= 3 && raw[1] == '[' {
			switch raw[2] {
			case 'A':
				return Event{Kind: EventUp}
			case 'B':
				return Event{Kind: EventDown}
			case 'C':
				return Event{Kind: EventRight}
			case 'D':
				return Event{Kind: EventLeft}
			case '<':
				// SGR mouse: ESC [ < btn ; x ; y (M|m)
				seq := string(raw[3:])
				end := strings.IndexAny(seq, "Mm")
				if end > 0 {
					parts := strings.Split(seq[:end], ";")
					if len(parts) == 3 {
						btn, _ := strconv.Atoi(parts[0])
						mx, _ := strconv.Atoi(parts[1])
						my, _ := strconv.Atoi(parts[2])
						if btn == 64 {
							return Event{Kind: EventScrollUp, X: mx - 1, Y: my - 1}
						}
						if btn == 65 {
							return Event{Kind: EventScrollDown, X: mx - 1, Y: my - 1}
						}
						if seq[end] == 'M' && btn == 0 {
							return Event{Kind: EventMouseClick, X: mx - 1, Y: my - 1}
						}
					}
				}
			}
		}
		return Event{Kind: EventEsc}
	default:
		r := []rune(string(raw))
		if len(r) > 0 {
			return Event{Kind: EventRune, Rune: r[0]}
		}
		return Event{Kind: EventNone}
	}
}
