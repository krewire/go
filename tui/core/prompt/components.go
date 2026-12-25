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

// Badge formats a compact color-coded status/severity pill honoring NO_COLOR.
// Safe for embedding in tables when Table calculates visual widths or in KeyValues/Panel.
func (p *IO) Badge(label, variant string) string {
	_, _, t := p.normalize()
	color := variantColor(variant)
	text := strings.ToUpper(strings.TrimSpace(term.Sanitize(label)))
	if text == "" {
		text = "INFO"
	}
	return t.Paint("["+text+"]", color, []term.Style{term.StyleBold})
}

func variantColor(variant string) term.Color {
	switch strings.ToLower(strings.TrimSpace(variant)) {
	case "critical", "error", "fail", "failed", "red":
		return term.ColorBrightRed
	case "high", "orange":
		return term.ColorRed
	case "medium", "warn", "warning", "yellow":
		return term.ColorBrightYellow
	case "low", "cyan":
		return term.ColorBrightCyan
	case "ok", "pass", "passed", "success", "green":
		return term.ColorBrightGreen
	case "navy", "blue", "primary":
		return term.ColorBrightBlue
	case "info", "muted", "dim", "gray":
		return term.ColorGray
	default:
		return term.ColorBrightCyan
	}
}

// Cards renders a responsive horizontal row of framed KPI cards.
func (p *IO) Cards(cards []Card) {
	if len(cards) == 0 {
		return
	}
	_, out, t := p.normalize()
	widths := make([]int, len(cards))
	for i, c := range cards {
		lw := term.StringWidth(term.Sanitize(c.Label))
		vw := term.StringWidth(term.Sanitize(c.Value))
		w := max(lw, vw)
		if w < 8 {
			w = 8
		}
		widths[i] = w
	}

	var top, midLabel, midVal, bot strings.Builder
	top.WriteString(" ")
	midLabel.WriteString(" ")
	midVal.WriteString(" ")
	bot.WriteString(" ")
	for i, c := range cards {
		w := widths[i]
		lbl := term.Sanitize(c.Label)
		val := term.Sanitize(c.Value)
		col := c.Color
		if col == 0 {
			col = term.ColorBrightCyan
		}
		top.WriteString(t.Paint("╭"+strings.Repeat("─", w+2)+"╮", term.ColorCyan, []term.Style{term.StyleDim}))
		midLabel.WriteString(t.Paint("│ ", term.ColorCyan, []term.Style{term.StyleDim}) +
			t.Paint(lbl+strings.Repeat(" ", w-term.StringWidth(lbl)), term.ColorGray, []term.Style{term.StyleDim}) +
			t.Paint(" │", term.ColorCyan, []term.Style{term.StyleDim}))
		midVal.WriteString(t.Paint("│ ", term.ColorCyan, []term.Style{term.StyleDim}) +
			t.Paint(val+strings.Repeat(" ", w-term.StringWidth(val)), col, []term.Style{term.StyleBold}) +
			t.Paint(" │", term.ColorCyan, []term.Style{term.StyleDim}))
		bot.WriteString(t.Paint("╰"+strings.Repeat("─", w+2)+"╯", term.ColorCyan, []term.Style{term.StyleDim}))
		if i < len(cards)-1 {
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

// KeyValues renders aligned key/value metadata pairs.
func (p *IO) KeyValues(pairs [][2]string) {
	if len(pairs) == 0 {
		return
	}
	_, out, t := p.normalize()
	maxKey := 0
	for _, kv := range pairs {
		w := term.StringWidth(term.Sanitize(kv[0]))
		if w > maxKey {
			maxKey = w
		}
	}
	for _, kv := range pairs {
		k := term.Sanitize(kv[0])
		pad := strings.Repeat(" ", maxKey-term.StringWidth(k))
		fmt.Fprintf(out, " %s %s  %s\n",
			t.Paint(k+pad, term.ColorGray, []term.Style{term.StyleDim}),
			t.Paint("│", term.ColorCyan, []term.Style{term.StyleDim}),
			kv[1],
		)
	}
}

// BarChart renders horizontal distribution bars with counts and percentages.
func (p *IO) BarChart(rows []BarRow, width int) {
	if len(rows) == 0 {
		return
	}
	if width <= 0 {
		width = 24
	}
	_, out, t := p.normalize()
	maxLabel := 0
	for _, r := range rows {
		if w := term.StringWidth(term.Sanitize(r.Label)); w > maxLabel {
			maxLabel = w
		}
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
			t.Paint(lbl+strings.Repeat(" ", maxLabel-term.StringWidth(lbl)), term.ColorWhite, []term.Style{term.StyleBold}),
			bar,
			t.Paint(fmt.Sprintf("%4d", r.Value), col, []term.Style{term.StyleBold}),
			t.Paint(fmt.Sprintf("(%3d%%)", pct), term.ColorGray, []term.Style{term.StyleDim}),
		)
	}
}

// Panel renders a titled rounded box enclosing lines.
func (p *IO) Panel(title string, lines []string, accent term.Color) {
	_, out, t := p.normalize()
	if accent == 0 {
		accent = term.ColorCyan
	}
	cleanTitle := term.Sanitize(title)
	width := term.StringWidth(cleanTitle) + 4
	for _, ln := range lines {
		if w := term.StringWidth(ln); w > width {
			width = w
		}
	}
	topFill := max(0, width-term.StringWidth(cleanTitle)-2)
	if cleanTitle != "" {
		fmt.Fprintf(out, " %s %s %s\n",
			t.Paint("╭─", accent, []term.Style{term.StyleDim}),
			t.Paint(cleanTitle, accent, []term.Style{term.StyleBold}),
			t.Paint(strings.Repeat("─", topFill)+"╮", accent, []term.Style{term.StyleDim}),
		)
	} else {
		fmt.Fprintf(out, " %s\n", t.Paint("╭"+strings.Repeat("─", width+2)+"╮", accent, []term.Style{term.StyleDim}))
	}
	for _, ln := range lines {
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
// (such as output from Badge) while aligning columns by visual width.
func (p *IO) StyledTable(headers []string, rows [][]string) {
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

	widths := make([]int, cols)
	for i, h := range headers {
		if w := term.StringWidth(h); w > widths[i] {
			widths[i] = w
		}
	}
	for _, r := range rows {
		for i, cell := range r {
			if w := term.StringWidth(cell); w > widths[i] {
				widths[i] = w
			}
		}
	}

	printRow := func(cells []string, bold bool) {
		var b strings.Builder
		b.WriteString(" ")
		b.WriteString(t.Paint("│", term.ColorCyan, []term.Style{term.StyleDim}))
		for i := 0; i < cols; i++ {
			val := ""
			if i < len(cells) {
				val = cells[i]
			}
			pad := max(0, widths[i]-term.StringWidth(val))
			cell := val + strings.Repeat(" ", pad)
			if bold {
				cell = t.Paint(term.Sanitize(val)+strings.Repeat(" ", pad), term.ColorBrightCyan, []term.Style{term.StyleBold})
			}
			b.WriteString(" ")
			b.WriteString(cell)
			b.WriteString(" ")
			b.WriteString(t.Paint("│", term.ColorCyan, []term.Style{term.StyleDim}))
		}
		fmt.Fprintln(out, b.String())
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
