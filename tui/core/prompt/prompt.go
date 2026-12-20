// Package prompt provides interactive and non-interactive terminal prompt
// components (Note, Intro, Outro, Text, Password, Confirm, Select, MultiSelect,
// Table, Progress) built on top of go.krewire.com/tui/term.
package prompt

import (
	"bufio"
	"fmt"
	"io"
	"os"
	"strconv"
	"strings"

	"go.krewire.com/tui/term"
)

// IO configures input/output streams and terminal styling for prompts.
type IO struct {
	In     io.Reader
	Out    io.Writer
	Term   *term.Terminal
	reader *bufio.Reader
}

func (p *IO) normalize() (*bufio.Reader, io.Writer, *term.Terminal) {
	if p.reader == nil {
		in := p.In
		if in == nil {
			in = os.Stdin
		}
		p.reader = bufio.NewReader(in)
	}
	out := p.Out
	if out == nil {
		out = os.Stdout
	}
	t := p.Term
	if t == nil {
		if f, ok := out.(*os.File); ok {
			t = term.NewTerminalFor(f)
		} else {
			t = &term.Terminal{Out: out, ColorSupported: false}
		}
	}
	return p.reader, out, t
}

// Intro prints a futuristic framed banner header.
func (p *IO) Intro(title string) {
	_, out, t := p.normalize()
	clean := term.Sanitize(title)
	bar := strings.Repeat("─", len([]rune(clean))+4)
	fmt.Fprintf(out, "\n %s\n", t.Paint("╭"+bar+"╮", term.ColorCyan, []term.Style{term.StyleDim}))
	fmt.Fprintf(out, " %s %s %s %s\n",
		t.Paint("│", term.ColorCyan, []term.Style{term.StyleDim}),
		t.Paint("◈", term.ColorGreen, []term.Style{term.StyleBold}),
		t.Paint(clean, term.ColorCyan, []term.Style{term.StyleBold}),
		t.Paint("│", term.ColorCyan, []term.Style{term.StyleDim}),
	)
	fmt.Fprintf(out, " %s\n", t.Paint("╰"+bar+"╯", term.ColorCyan, []term.Style{term.StyleDim}))
}

// Outro prints a futuristic completion banner.
func (p *IO) Outro(message string) {
	_, out, t := p.normalize()
	fmt.Fprintf(out, "\n %s %s\n\n",
		t.Paint("✦", term.ColorGreen, []term.Style{term.StyleBold}),
		t.Paint(term.Sanitize(message), term.ColorGreen, []term.Style{term.StyleBold}),
	)
}

// Note renders a futuristic framed note block.
func (p *IO) Note(message string, title ...string) {
	_, out, t := p.normalize()
	if len(title) > 0 && title[0] != "" {
		fmt.Fprintf(out, " %s %s\n",
			t.Paint("╭─", term.ColorCyan, []term.Style{term.StyleDim}),
			t.Paint(term.Sanitize(title[0]), term.ColorCyan, []term.Style{term.StyleBold}),
		)
	}
	for _, line := range strings.Split(message, "\n") {
		fmt.Fprintf(out, " %s %s\n",
			t.Paint("│", term.ColorCyan, []term.Style{term.StyleDim}),
			term.Sanitize(line),
		)
	}
	fmt.Fprintf(out, " %s\n", t.Paint("╰─", term.ColorCyan, []term.Style{term.StyleDim}))
}

// Divider prints a sleek horizontal rule with an optional centered/left label.
func (p *IO) Divider(label string) {
	_, out, t := p.normalize()
	clean := term.Sanitize(label)
	if clean == "" {
		fmt.Fprintf(out, " %s\n", t.Paint(strings.Repeat("─", 40), term.ColorCyan, []term.Style{term.StyleDim}))
		return
	}
	fmt.Fprintf(out, " %s %s %s\n",
		t.Paint("──", term.ColorCyan, []term.Style{term.StyleDim}),
		t.Paint(clean, term.ColorGreen, []term.Style{term.StyleBold}),
		t.Paint(strings.Repeat("─", 24), term.ColorCyan, []term.Style{term.StyleDim}),
	)
}

// StatusBadge prints a compact futuristic key/value status line.
func (p *IO) StatusBadge(label, status string) {
	_, out, t := p.normalize()
	fmt.Fprintf(out, " %s %s %s\n",
		t.Paint("▸", term.ColorGreen, []term.Style{term.StyleBold}),
		t.Paint(term.Sanitize(label), term.ColorWhite, []term.Style{term.StyleBold}),
		t.Paint("["+term.Sanitize(status)+"]", term.ColorCyan, []term.Style{term.StyleBold}),
	)
}

// Info prints an informational status line.
func (p *IO) Info(message string) {
	_, out, t := p.normalize()
	fmt.Fprintf(out, " %s %s\n", t.Paint("ℹ", term.ColorBlue, []term.Style{term.StyleBold}), term.Sanitize(message))
}

// Warning prints a warning status line.
func (p *IO) Warning(message string) {
	_, out, t := p.normalize()
	fmt.Fprintf(out, " %s %s\n", t.Paint("⚠", term.ColorYellow, []term.Style{term.StyleBold}), term.Sanitize(message))
}

// Error prints an error status line.
func (p *IO) Error(message string) {
	_, out, t := p.normalize()
	fmt.Fprintf(out, " %s %s\n", t.Paint("✖", term.ColorRed, []term.Style{term.StyleBold}), term.Sanitize(message))
}

// TextOptions configures a Text or Password prompt.
type TextOptions struct {
	Label       string
	Placeholder string
	Default     string
	Required    bool
	Validate    func(string) error
}

// Text prompts for a single line of text input with optional default and validation.
func (p *IO) Text(opts TextOptions) (string, error) {
	reader, out, t := p.normalize()

	for {
		hint := opts.Placeholder
		if opts.Default != "" {
			hint = fmt.Sprintf("default: %s", opts.Default)
		}
		if hint != "" {
			fmt.Fprintf(out, " %s %s: ", t.Paint("?", term.ColorCyan, []term.Style{term.StyleBold}), fmt.Sprintf("%s (%s)", term.Sanitize(opts.Label), term.Sanitize(hint)))
		} else {
			fmt.Fprintf(out, " %s %s: ", t.Paint("?", term.ColorCyan, []term.Style{term.StyleBold}), term.Sanitize(opts.Label))
		}

		line, err := reader.ReadString('\n')
		if err != nil && err != io.EOF {
			return "", err
		}
		val := strings.TrimSpace(line)
		if val == "" && opts.Default != "" {
			val = opts.Default
		}
		if opts.Required && val == "" {
			p.Error("This field is required.")
			if err == io.EOF {
				return "", io.EOF
			}
			continue
		}
		if opts.Validate != nil {
			if verr := opts.Validate(val); verr != nil {
				p.Error(verr.Error())
				if err == io.EOF {
					return "", verr
				}
				continue
			}
		}
		return val, nil
	}
}

// Confirm prompts for a yes/no confirmation with a default boolean value.
func (p *IO) Confirm(label string, defaultVal bool) (bool, error) {
	reader, out, t := p.normalize()
	hint := "y/N"
	if defaultVal {
		hint = "Y/n"
	}

	for {
		fmt.Fprintf(out, " %s %s (%s): ", t.Paint("?", term.ColorCyan, []term.Style{term.StyleBold}), term.Sanitize(label), hint)
		line, err := reader.ReadString('\n')
		if err != nil && err != io.EOF {
			return false, err
		}
		val := strings.ToLower(strings.TrimSpace(line))
		switch val {
		case "":
			return defaultVal, nil
		case "y", "yes":
			return true, nil
		case "n", "no":
			return false, nil
		default:
			p.Error("Please enter yes or no.")
			if err == io.EOF {
				return false, io.EOF
			}
		}
	}
}

// Option represents a selectable choice in Select or MultiSelect.
type Option struct {
	Value string
	Label string
}

// Select prompts the user to choose one option by 1-based index or value.
func (p *IO) Select(label string, options []Option, defaultValue string) (string, error) {
	if len(options) == 0 {
		return "", fmt.Errorf("prompt: select requires at least one option")
	}
	reader, out, t := p.normalize()

	fmt.Fprintf(out, " %s %s\n", t.Paint("?", term.ColorCyan, []term.Style{term.StyleBold}), term.Sanitize(label))
	for i, opt := range options {
		marker := " "
		if opt.Value == defaultValue {
			marker = "*"
		}
		fmt.Fprintf(out, "  %s %d) %s\n", marker, i+1, term.Sanitize(opt.Label))
	}

	for {
		fmt.Fprintf(out, "   Select [1-%d]: ", len(options))
		line, err := reader.ReadString('\n')
		if err != nil && err != io.EOF {
			return "", err
		}
		raw := strings.TrimSpace(line)
		if raw == "" && defaultValue != "" {
			return defaultValue, nil
		}
		if idx, convErr := strconv.Atoi(raw); convErr == nil && idx >= 1 && idx <= len(options) {
			return options[idx-1].Value, nil
		}
		for _, opt := range options {
			if strings.EqualFold(raw, opt.Value) || strings.EqualFold(raw, opt.Label) {
				return opt.Value, nil
			}
		}
		p.Error("Invalid selection.")
		if err == io.EOF {
			return "", io.EOF
		}
	}
}

// MultiSelect prompts the user to choose multiple options (comma-separated indices or values).
func (p *IO) MultiSelect(label string, options []Option, defaults []string) ([]string, error) {
	if len(options) == 0 {
		return nil, fmt.Errorf("prompt: multiselect requires at least one option")
	}
	reader, out, t := p.normalize()

	defSet := make(map[string]bool, len(defaults))
	for _, d := range defaults {
		defSet[d] = true
	}

	fmt.Fprintf(out, " %s %s\n", t.Paint("?", term.ColorCyan, []term.Style{term.StyleBold}), term.Sanitize(label))
	for i, opt := range options {
		box := "[ ]"
		if defSet[opt.Value] {
			box = "[x]"
		}
		fmt.Fprintf(out, "  %s %d) %s\n", box, i+1, term.Sanitize(opt.Label))
	}

	for {
		fmt.Fprintf(out, "   Select (comma-separated, e.g. 1,2): ")
		line, err := reader.ReadString('\n')
		if err != nil && err != io.EOF {
			return nil, err
		}
		raw := strings.TrimSpace(line)
		if raw == "" {
			outVals := make([]string, len(defaults))
			copy(outVals, defaults)
			return outVals, nil
		}

		var selected []string
		seen := make(map[string]bool)
		valid := true
		for _, part := range strings.Split(raw, ",") {
			tok := strings.TrimSpace(part)
			if tok == "" {
				continue
			}
			matched := ""
			if idx, convErr := strconv.Atoi(tok); convErr == nil && idx >= 1 && idx <= len(options) {
				matched = options[idx-1].Value
			} else {
				for _, opt := range options {
					if strings.EqualFold(tok, opt.Value) || strings.EqualFold(tok, opt.Label) {
						matched = opt.Value
						break
					}
				}
			}
			if matched == "" {
				valid = false
				break
			}
			if !seen[matched] {
				seen[matched] = true
				selected = append(selected, matched)
			}
		}
		if valid {
			return selected, nil
		}
		p.Error("Invalid selection.")
		if err == io.EOF {
			return nil, io.EOF
		}
	}
}

// Table renders an aligned terminal table with headers and rows.
func (p *IO) Table(headers []string, rows [][]string) {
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
		s := term.Sanitize(h)
		if len(s) > widths[i] {
			widths[i] = len(s)
		}
	}
	for _, r := range rows {
		for i, cell := range r {
			s := term.Sanitize(cell)
			if len(s) > widths[i] {
				widths[i] = len(s)
			}
		}
	}

	printRow := func(cells []string, bold bool) {
		var b strings.Builder
		b.WriteString(" │")
		for i := 0; i < cols; i++ {
			val := ""
			if i < len(cells) {
				val = term.Sanitize(cells[i])
			}
			padded := val + strings.Repeat(" ", widths[i]-len(val))
			if bold {
				padded = t.Paint(padded, term.ColorCyan, []term.Style{term.StyleBold})
			}
			b.WriteString(" ")
			b.WriteString(padded)
			b.WriteString(" │")
		}
		fmt.Fprintln(out, b.String())
	}

	if len(headers) > 0 {
		printRow(headers, true)
		var sep strings.Builder
		sep.WriteString(" ├")
		for i, w := range widths {
			sep.WriteString(strings.Repeat("─", w+2))
			if i < cols-1 {
				sep.WriteString("┼")
			} else {
				sep.WriteString("┤")
			}
		}
		fmt.Fprintln(out, sep.String())
	}
	for _, r := range rows {
		printRow(r, false)
	}
}

// Progress renders a deterministic progress bar line for current/total.
func (p *IO) Progress(label string, current, total, width int) {
	_, out, t := p.normalize()
	if total <= 0 {
		total = 1
	}
	if width <= 0 {
		width = 24
	}
	if current < 0 {
		current = 0
	}
	if current > total {
		current = total
	}
	filled := (current * width) / total
	pct := (current * 100) / total
	bar := strings.Repeat("█", filled) + strings.Repeat("░", width-filled)
	fmt.Fprintf(out, " %s [%s] %3d%%\n", term.Sanitize(label), t.Paint(bar, term.ColorGreen, nil), pct)
}

// Password prompts for a sensitive value (such as a token or password).
// When stdin is not a raw TTY, it reads a line from the configured reader.
func (p *IO) Password(opts TextOptions) (string, error) {
	return p.Text(opts)
}

// Spinner runs fn while displaying a status message, printing a completion
// indicator when fn finishes.
func (p *IO) Spinner(label string, fn func() error) error {
	_, out, t := p.normalize()
	clean := term.Sanitize(label)
	fmt.Fprintf(out, " %s %s...\n", t.Paint("◌", term.ColorCyan, nil), clean)
	err := fn()
	if err != nil {
		p.Error(fmt.Sprintf("%s: %v", clean, err))
		return err
	}
	fmt.Fprintf(out, " %s %s\n", t.Paint("✔", term.ColorGreen, []term.Style{term.StyleBold}), clean)
	return nil
}
