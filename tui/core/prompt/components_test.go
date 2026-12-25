package prompt

import (
	"bytes"
	"strings"
	"testing"

	"pkg.krewire.com/go/tui/term"
)

func TestPromptComponentsRenderCleanly(t *testing.T) {
	var buf bytes.Buffer
	io := &IO{
		Out:  &buf,
		Term: &term.Terminal{Out: &buf, ColorSupported: false},
	}

	if got := io.Badge("critical", "critical"); got != "[CRITICAL]" {
		t.Fatalf("Badge = %q, want [CRITICAL]", got)
	}

	io.Cards([]Card{
		{Label: "Critical", Value: "2", Color: term.ColorBrightRed},
		{Label: "High", Value: "5", Color: term.ColorRed},
	})
	io.BarChart([]BarRow{
		{Label: "HIGH", Value: 5, Total: 10, Color: term.ColorRed},
	}, 10)
	io.KeyValues([][2]string{
		{"Report", ".krewire/audit/latest.json"},
		{"Status", "PASSED"},
	})
	io.Panel("Summary", []string{"All checks completed"}, term.ColorBrightGreen)

	out := buf.String()
	for _, want := range []string{"Critical", "High", "█████░░░░░", "50%", ".krewire/audit/latest.json", "Summary", "All checks completed"} {
		if !strings.Contains(out, want) {
			t.Errorf("missing %q in output:\n%s", want, out)
		}
	}
}
