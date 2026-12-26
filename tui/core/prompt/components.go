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
