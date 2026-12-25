package prompt

import (
	"bytes"
	"strings"
	"testing"

	"pkg.krewire.com/go/tui/term"
)

func TestPromptComponentsRenderCleanly(t *testing.T) {
	t.Setenv("COLUMNS", "60")
	var buf bytes.Buffer
	io := &IO{
		Out:  &buf,
		Term: &term.Terminal{Out: &buf, ColorSupported: false},
	}

	if got := io.Badge("critical", "critical"); got != "[CRITICAL]" {
		t.Fatalf("Badge = %q, want [CRITICAL]", got)
	}

	io.Cards([]Card{
		{Label: "Files", Value: "12"},
		{Label: "Packages", Value: "4"},
		{Label: "Critical", Value: "2", Color: term.ColorBrightRed},
		{Label: "High", Value: "5", Color: term.ColorRed},
		{Label: "Medium", Value: "3", Color: term.ColorBrightYellow},
		{Label: "Low", Value: "1", Color: term.ColorBrightCyan},
		{Label: "Info", Value: "0", Color: term.ColorGray},
	})
	io.BarChart([]BarRow{
		{Label: "HIGH", Value: 5, Total: 10, Color: term.ColorRed},
	}, 26)
	io.StyledTable(
		[]string{"Severity", "Rule", "Location", "Message"},
		[][]string{
			{io.Badge("high", "high"), "SEC-008", "cmd/note/mcp.go:141", "This is a very long finding message that must wrap cleanly inside the terminal width"},
		},
	)
	io.KeyValues([][2]string{
		{"Report", ".krewire/audit/latest.json"},
		{"Status", "PASSED"},
	})
	io.Panel("Summary", []string{"All checks completed"}, term.ColorBrightGreen)

	out := buf.String()
	for _, line := range strings.Split(strings.TrimSuffix(out, "\n"), "\n") {
		if w := term.StringWidth(line); w > 60 {
			t.Errorf("line exceeded 60 cols (%d): %q", w, line)
		}
	}
	for _, want := range []string{"Files", "Critical", "50%", ".krewire/audit/latest.json", "Summary", "cleanly inside"} {
		if !strings.Contains(out, want) {
			t.Errorf("missing %q in output:\n%s", want, out)
		}
	}
}
