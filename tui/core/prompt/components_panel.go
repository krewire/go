package prompt

import (
	"fmt"
	"strings"

	"pkg.krewire.com/go/tui/term"
)

func (p *IO) Panel(title string, lines []string, accent term.Color) {
	_, out, t := p.normalize()
	if accent == 0 {
		accent = term.ColorCyan
	}
	maxInner := max(20, t.Width()-5)
	cleanTitle := term.Sanitize(title)
	width := term.StringWidth(cleanTitle) + 4
	wrapped := make([]string, 0, len(lines))
	for _, ln := range lines {
		if term.StringWidth(ln) > maxInner {
			for _, part := range strings.Split(term.Wrap(ln, maxInner), "\n") {
				wrapped = append(wrapped, part)
				if w := term.StringWidth(part); w > width {
					width = w
				}
			}
			continue
		}
		wrapped = append(wrapped, ln)
		if w := term.StringWidth(ln); w > width {
			width = w
		}
	}
	if width > maxInner {
		width = maxInner
	}
	if cleanTitle != "" {
		topFill := max(0, width-term.StringWidth(cleanTitle)-1)
		fmt.Fprintf(out, " %s %s %s\n",
			t.Paint("╭─", accent, []term.Style{term.StyleDim}),
			t.Paint(cleanTitle, accent, []term.Style{term.StyleBold}),
			t.Paint(strings.Repeat("─", topFill)+"╮", accent, []term.Style{term.StyleDim}),
		)
	} else {
		fmt.Fprintf(out, " %s\n", t.Paint("╭"+strings.Repeat("─", width+2)+"╮", accent, []term.Style{term.StyleDim}))
	}
	for _, ln := range wrapped {
		pad := max(0, width-term.StringWidth(ln))
		fmt.Fprintf(out, " %s %s%s %s\n",
			t.Paint("│", accent, []term.Style{term.StyleDim}),
			ln,
			strings.Repeat(" ", pad),
			t.Paint("│", accent, []term.Style{term.StyleDim}),
		)
	}
	fmt.Fprintf(out, " %s\n", t.Paint("╰"+strings.Repeat("─", width+2)+"╯", accent, []term.Style{term.StyleDim}))
}

// StyledTable renders a rounded-border table that preserves trusted ANSI styling
// (such as Badge output) and automatically fits & wraps wide columns so borders
// never break across terminal lines.
func (p *IO) StyledTable(headers []string, rows [][]string) {
	p.renderTable(headers, rows, true)
}

func (p *IO) renderTable(headers []string, rows [][]string, preserveANSI bool) {
	_, out, t := p.normalize()
	cols := len(headers)
	for _, r := range rows {
		if len(r) > cols {
			cols = len(r)
		}
	}
	if cols == 0 {
		return
	}
	if p.Plain {
		plainCell := func(s string) string { return term.Sanitize(s) }
		widths := make([]int, cols)
		for i, h := range headers {
			if w := term.StringWidth(plainCell(h)); w > widths[i] {
				widths[i] = w
			}
		}
		for _, r := range rows {
			for i, cell := range r {
				if w := term.StringWidth(plainCell(cell)); w > widths[i] {
					widths[i] = w
				}
			}
		}
		writePlainRow := func(cells []string) {
			var b strings.Builder
			for i := 0; i < cols; i++ {
				val := ""
				if i < len(cells) {
					val = plainCell(cells[i])
				}
				if i > 0 {
					b.WriteString("  ")
				}
				b.WriteString(val)
				if i < cols-1 {
					b.WriteString(strings.Repeat(" ", max(0, widths[i]-term.StringWidth(val))))
				}
			}
			fmt.Fprintln(out, b.String())
		}
		if len(headers) > 0 {
			writePlainRow(headers)
		}
		for _, r := range rows {
			writePlainRow(r)
		}
		return
	}

	clean := func(s string) string {
		if preserveANSI {
			return s
		}
		return term.Sanitize(s)
	}

	widths := make([]int, cols)
	for i, h := range headers {
		if w := term.StringWidth(clean(h)); w > widths[i] {
			widths[i] = w
		}
	}
	for _, r := range rows {
		for i, cell := range r {
			if w := term.StringWidth(clean(cell)); w > widths[i] {
				widths[i] = w
			}
		}
	}

	// Auto-fit total table width to terminal width by shrinking the widest column(s).
	// Frame overhead: leading " " (1) + (cols+1) borders + 2*cols cell spaces.
	overhead := 1 + (cols + 1) + 2*cols
	maxTotal := t.Width()
	if maxTotal < overhead+cols*4 {
		maxTotal = overhead + cols*4
	}
	sumWidths := func() int {
		s := 0
		for _, w := range widths {
			s += w
		}
		return s
	}
	for overhead+sumWidths() > maxTotal {
		widest := 0
		for i := 1; i < cols; i++ {
			if widths[i] > widths[widest] {
				widest = i
			}
		}
		minW := 6
		if widest < len(headers) {
			if hw := term.StringWidth(clean(headers[widest])); hw > minW && hw < widths[widest] {
				minW = hw
			}
		}
		if widths[widest] <= minW {
			break
		}
		widths[widest]--
	}

	printRow := func(cells []string, bold bool) {
		colLines := make([][]string, cols)
		maxLines := 1
		for i := 0; i < cols; i++ {
			val := ""
			if i < len(cells) {
				val = clean(cells[i])
			}
			var parts []string
			if term.StringWidth(val) > widths[i] {
				parts = strings.Split(term.Wrap(val, widths[i]), "\n")
			} else {
				parts = []string{val}
			}
			colLines[i] = parts
			if len(parts) > maxLines {
				maxLines = len(parts)
			}
		}

		for lineIdx := 0; lineIdx < maxLines; lineIdx++ {
			var b strings.Builder
			b.WriteString(" ")
			b.WriteString(t.Paint("│", term.ColorCyan, []term.Style{term.StyleDim}))
			for i := 0; i < cols; i++ {
				part := ""
				if lineIdx < len(colLines[i]) {
					part = colLines[i][lineIdx]
				}
				pad := max(0, widths[i]-term.StringWidth(part))
				if bold {
					part = t.Paint(term.Sanitize(part)+strings.Repeat(" ", pad), term.ColorBrightCyan, []term.Style{term.StyleBold})
				} else {
					part = part + strings.Repeat(" ", pad)
				}
				b.WriteString(" ")
				b.WriteString(part)
				b.WriteString(" ")
				b.WriteString(t.Paint("│", term.ColorCyan, []term.Style{term.StyleDim}))
			}
			fmt.Fprintln(out, b.String())
		}
	}

	writeBorder := func(left, mid, right string) {
		var b strings.Builder
		b.WriteString(" ")
		b.WriteString(left)
		for i, w := range widths {
			b.WriteString(strings.Repeat("─", w+2))
			if i < cols-1 {
				b.WriteString(mid)
			} else {
				b.WriteString(right)
			}
		}
		fmt.Fprintln(out, t.Paint(b.String(), term.ColorCyan, []term.Style{term.StyleDim}))
	}

	writeBorder("╭", "┬", "╮")
	if len(headers) > 0 {
		printRow(headers, true)
		writeBorder("├", "┼", "┤")
	}
	for _, r := range rows {
		printRow(r, false)
	}
	writeBorder("╰", "┴", "╯")
}
