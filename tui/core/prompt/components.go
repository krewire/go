package prompt

import (
	"fmt"
	"strings"

	"pkg.krewire.com/go/tui/term"
)

// Card describes a single KPI/summary metric card rendered side by side.
type Card struct {
	Label string
	Value string
	Color term.Color
}

// BarRow describes one horizontal bar entry for BarChart.
type BarRow struct {
	Label string
	Value int
	Total int
	Color term.Color
}

// Badge formats a GUI-like solid-background TrueColor pill when color is
// supported, degrading cleanly to [LABEL] when NO_COLOR or non-TTY.
func (p *IO) Badge(label, variant string) string {
	_, _, t := p.normalize()
	fg, bg := variantRGB(variant)
	return t.PillBadge(label, fg, bg)
}

func variantRGB(variant string) (term.RGB, term.RGB) {
	switch strings.ToLower(strings.TrimSpace(variant)) {
	case "critical", "error", "fail", "failed", "red":
		return term.RGB{R: 255, G: 255, B: 255}, term.RGB{R: 220, G: 38, B: 38}
	case "high", "orange":
		return term.RGB{R: 15, G: 23, B: 42}, term.RGB{R: 249, G: 115, B: 22}
	case "medium", "warn", "warning", "yellow":
		return term.RGB{R: 15, G: 23, B: 42}, term.RGB{R: 250, G: 204, B: 21}
	case "low", "cyan":
		return term.RGB{R: 11, G: 18, B: 32}, term.RGB{R: 0, G: 209, B: 193}
	case "ok", "pass", "passed", "success", "green":
		return term.RGB{R: 11, G: 18, B: 32}, term.RGB{R: 57, G: 211, B: 83}
	case "navy", "blue", "primary":
		return term.RGB{R: 226, G: 232, B: 240}, term.RGB{R: 30, G: 58, B: 138}
	case "info", "muted", "dim", "gray":
		return term.RGB{R: 226, G: 232, B: 240}, term.RGB{R: 71, G: 85, B: 105}
	default:
		return term.RGB{R: 11, G: 18, B: 32}, term.RGB{R: 0, G: 209, B: 193}
	}
}

// Cards renders a responsive grid of framed KPI cards that wraps cleanly
// into multiple rows so lines never shatter on narrow terminals.
func (p *IO) Cards(cards []Card) {
	if len(cards) == 0 {
		return
	}
	_, out, t := p.normalize()
	if p.Plain {
		parts := make([]string, len(cards))
		for i, c := range cards {
			parts[i] = fmt.Sprintf("%s=%s", term.Sanitize(c.Label), term.Sanitize(c.Value))
		}
		fmt.Fprintln(out, strings.Join(parts, "  "))
		return
	}
	maxCols := t.Width() - 1
	if maxCols < 24 {
		maxCols = 24
	}

	// Calculate natural inner width for each card (compact: min 6).
	natural := make([]int, len(cards))
	for i, c := range cards {
		lw := term.StringWidth(term.Sanitize(c.Label))
		vw := term.StringWidth(term.Sanitize(c.Value))
		w := max(lw, vw)
		if w < 6 {
			w = 6
		}
		natural[i] = w
	}

	// Pack cards into rows that strictly fit within maxCols.
	type cardIdx struct{ idx, w int }
	var rows [][]cardIdx
	var cur []cardIdx
	curW := 1 // leading space
	for i, w := range natural {
		boxW := w + 4 // "│ " + content + " │"
		sep := 0
		if len(cur) > 0 {
			sep = 1
		}
		if len(cur) > 0 && curW+sep+boxW > maxCols {
			rows = append(rows, cur)
			cur = nil
			curW = 1
			sep = 0
		}
		cur = append(cur, cardIdx{idx: i, w: w})
		curW += sep + boxW
	}
	if len(cur) > 0 {
		rows = append(rows, cur)
	}

	// Render each row with clean rounded borders and uniform top-to-bottom alignment.
	for _, row := range rows {
		var top, midLabel, midVal, bot strings.Builder
		top.WriteString(" ")
		midLabel.WriteString(" ")
		midVal.WriteString(" ")
		bot.WriteString(" ")
		for j, item := range row {
			c := cards[item.idx]
			w := item.w
			lbl := term.Sanitize(c.Label)
			val := term.Sanitize(c.Value)
			col := c.Color
			if col == 0 {
				col = term.ColorBrightCyan
			}
			top.WriteString(t.Paint("╭"+strings.Repeat("─", w+2)+"╮", term.ColorCyan, []term.Style{term.StyleDim}))
			midLabel.WriteString(t.Paint("│ ", term.ColorCyan, []term.Style{term.StyleDim}) +
				t.Paint(lbl+strings.Repeat(" ", max(0, w-term.StringWidth(lbl))), term.ColorGray, []term.Style{term.StyleDim}) +
				t.Paint(" │", term.ColorCyan, []term.Style{term.StyleDim}))
			midVal.WriteString(t.Paint("│ ", term.ColorCyan, []term.Style{term.StyleDim}) +
				t.Paint(val+strings.Repeat(" ", max(0, w-term.StringWidth(val))), col, []term.Style{term.StyleBold}) +
				t.Paint(" │", term.ColorCyan, []term.Style{term.StyleDim}))
			bot.WriteString(t.Paint("╰"+strings.Repeat("─", w+2)+"╯", term.ColorCyan, []term.Style{term.StyleDim}))
			if j < len(row)-1 {
				top.WriteString(" ")
				midLabel.WriteString(" ")
				midVal.WriteString(" ")
				bot.WriteString(" ")
			}
		}
		fmt.Fprintln(out, top.String())
		fmt.Fprintln(out, midLabel.String())
		fmt.Fprintln(out, midVal.String())
		fmt.Fprintln(out, bot.String())
	}
}

// KeyValues renders aligned key/value metadata pairs.
func (p *IO) KeyValues(pairs [][2]string) {
	if len(pairs) == 0 {
		return
	}
	_, out, t := p.normalize()
	maxKey := 0
	for _, kv := range pairs {
		if w := term.StringWidth(term.Sanitize(kv[0])); w > maxKey {
			maxKey = w
		}
	}
	for _, kv := range pairs {
		k := term.Sanitize(kv[0])
		pad := strings.Repeat(" ", max(0, maxKey-term.StringWidth(k)))
		if p.Plain {
			fmt.Fprintf(out, "%s:%s %s\n", k, pad, term.Sanitize(kv[1]))
			continue
		}
		fmt.Fprintf(out, " %s %s %s\n",
			t.Paint(k+pad, term.ColorGray, []term.Style{term.StyleDim}),
			t.Paint("│", term.ColorCyan, []term.Style{term.StyleDim}),
			kv[1],
		)
	}
}

// BarChart renders horizontal distribution bars clamped to terminal width.
func (p *IO) BarChart(rows []BarRow, width int) {
	if len(rows) == 0 {
		return
	}
	_, out, t := p.normalize()
	if p.Plain {
		for _, r := range rows {
			total := r.Total
			if total <= 0 {
				total = 1
			}
			pct := (r.Value * 100) / total
			fmt.Fprintf(out, "  %-8s %4d (%3d%%)\n", term.Sanitize(r.Label), r.Value, pct)
		}
		return
	}
	maxLabel := 0
	for _, r := range rows {
		if w := term.StringWidth(term.Sanitize(r.Label)); w > maxLabel {
			maxLabel = w
		}
	}
	// Reserve: leading " " + label + " " + "  " + "1234" + "  " + "(100%)"
	avail := t.Width() - maxLabel - 16
	if width <= 0 || width > avail {
		width = avail
	}
	if width < 8 {
		width = 8
	}
	for _, r := range rows {
		lbl := term.Sanitize(r.Label)
		total := r.Total
		if total <= 0 {
			total = 1
		}
		val := r.Value
		if val < 0 {
			val = 0
		}
		if val > total {
			val = total
		}
		filled := (val * width) / total
		pct := (val * 100) / total
		col := r.Color
		if col == 0 {
			col = term.ColorBrightCyan
		}
		bar := t.Paint(strings.Repeat("█", filled), col, []term.Style{term.StyleBold}) +
			t.Paint(strings.Repeat("░", width-filled), term.ColorGray, []term.Style{term.StyleDim})
		fmt.Fprintf(out, " %s %s  %s  %s\n",
			t.Paint(lbl+strings.Repeat(" ", max(0, maxLabel-term.StringWidth(lbl))), term.ColorWhite, []term.Style{term.StyleBold}),
			bar,
			t.Paint(fmt.Sprintf("%4d", r.Value), col, []term.Style{term.StyleBold}),
			t.Paint(fmt.Sprintf("(%3d%%)", pct), term.ColorGray, []term.Style{term.StyleDim}),
		)
	}
}

// Panel renders a titled rounded box clamped to terminal width.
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
