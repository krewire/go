package tui

import (
	"flag"
	"fmt"
	"sort"
	"strings"

	"pkg.krewire.com/go/tui/term"
)

func (a *App) printHelp() { a.printHelpMode(false) }

// printHelpMode prints general help. With core commands registered it uses
// progressive disclosure: core commands in full, every other command by name
// under its group. With all set, every command is listed in full.
func (a *App) printHelpMode(all bool) {
	t := a.terminal
	dim := func(s string) string { return t.Paint(s, term.ColorGray, []term.Style{term.StyleDim}) }
	title := func(s string) string {
		return t.Paint("▸ ", term.ColorBrightGreen, []term.Style{term.StyleBold}) + t.Paint(s, term.ColorBrightCyan, []term.Style{term.StyleBold})
	}
	cleanName := term.Sanitize(a.name)
	cleanVer := term.Sanitize(a.version)
	cleanDesc := term.Sanitize(a.description)
	headerLine := "◈ " + cleanName + " v" + cleanVer
	innerW := max(term.StringWidth(headerLine), term.StringWidth(cleanDesc)) + 2
	if innerW < 36 {
		innerW = 36
	}
	bar := strings.Repeat("─", innerW+2)
	writeLine := func(content string, visW int) {
		pad := max(0, innerW-visW)
		a.stderr.Write([]byte(
			t.Paint("│ ", term.ColorCyan, []term.Style{term.StyleDim}) +
				content + strings.Repeat(" ", pad) +
				t.Paint(" │", term.ColorCyan, []term.Style{term.StyleDim}) + "\n",
		))
	}
	a.stderr.Write([]byte("\n" + t.Paint("╭"+bar+"╮", term.ColorCyan, []term.Style{term.StyleDim}) + "\n"))
	writeLine(
		t.Paint("◈ ", term.ColorBrightGreen, []term.Style{term.StyleBold})+
			t.Paint(cleanName, term.ColorBrightCyan, []term.Style{term.StyleBold})+" "+
			dim("v"+cleanVer),
		term.StringWidth(headerLine),
	)
	if cleanDesc != "" {
		writeLine(dim(cleanDesc), term.StringWidth(cleanDesc))
	}
	a.stderr.Write([]byte(t.Paint("╰"+bar+"╯", term.ColorCyan, []term.Style{term.StyleDim}) + "\n\n"))

	// Usage
	a.stderr.Write([]byte(title("USAGE") + "\n"))
	a.stderr.Write([]byte("  " + t.Paint(a.name, term.ColorBrightCyan, []term.Style{term.StyleBold}) + " " + t.Paint("<command>", term.ColorBrightYellow, nil) + " " + dim("[options]") + "\n"))
	a.stderr.Write([]byte("  " + dim(a.name+" help <command>  ·  "+a.name+" help --all  ·  "+a.name+" -h") + "\n\n"))

	var core []*Command
	maxLen := len("help")
	for _, c := range a.commands {
		if c.Hidden {
			continue
		}
		if c.Core {
			core = append(core, c)
		}
		maxLen = max(maxLen, len(c.Name))
	}
	line := func(cmd *Command) {
		about := cmd.About
		if about == "" {
			about = dim("—")
		}
		about, _, _ = strings.Cut(about, "\n")
		l := "    " + t.Paint(cmd.Name, term.ColorCyan, nil) + strings.Repeat(" ", maxLen-len(cmd.Name)) + "  " + term.Sanitize(about)
		if cmd.Example != "" {
			l += "\n      " + dim("→ "+cmd.Example)
		}
		a.stderr.Write([]byte(l + "\n"))
	}

	if len(core) > 0 {
		a.stderr.Write([]byte(title("CORE WORKFLOW") + "\n"))
		for _, c := range core {
			line(c)
		}
		a.stderr.Write([]byte("\n"))
	}

	groups := a.groupedCommands(len(core) > 0)
	if len(groups) > 0 {
		heading := "COMMANDS"
		if len(core) > 0 {
			heading = "ADVANCED CAPABILITIES"
		}
		a.stderr.Write([]byte(title(heading) + "\n"))
		groupWidth := 0
		for _, g := range groups {
			groupWidth = max(groupWidth, len(g.name))
		}
		for _, g := range groups {
			label := firstNonEmptyStr(g.name, "other")
			icon := groupIcon(label)
			if !all && len(core) > 0 {
				names := make([]string, len(g.cmds))
				for i, c := range g.cmds {
					names[i] = t.Paint(c.Name, term.ColorCyan, nil)
				}
				a.stderr.Write([]byte("  " + t.Paint(icon+" ", term.ColorBrightGreen, nil) +
					t.Paint(fmt.Sprintf("%-*s", groupWidth, strings.ToUpper(label)), term.ColorWhite, []term.Style{term.StyleBold}) +
					"  " + strings.Join(names, dim(" · ")) + "\n"))
				continue
			}
			if g.name != "" {
				a.stderr.Write([]byte("  " + t.Paint(icon+" "+strings.ToUpper(g.name), term.ColorBrightCyan, []term.Style{term.StyleBold}) + "\n"))
			}
			for _, cmd := range g.cmds {
				line(cmd)
			}
			a.stderr.Write([]byte("\n"))
		}
		if !all && len(core) > 0 {
			a.stderr.Write([]byte("\n"))
		}
	}
	a.stderr.Write([]byte("  " + t.Paint("help", term.ColorCyan, nil) + strings.Repeat(" ", maxLen-4) + "  " + dim("Show help") + "\n\n"))

	// Footer
	a.stderr.Write([]byte(dim("Output modes: ") + t.Paint("--colored", term.ColorBrightCyan, nil) + dim(" (default) · ") +
		t.Paint("--plain", term.ColorBrightCyan, nil) + dim(" · ") +
		t.Paint("--ui", term.ColorBrightCyan, nil) + dim(" · ") +
		t.Paint("--json", term.ColorBrightCyan, nil) + dim(" · ") +
		t.Paint("--agent", term.ColorBrightCyan, nil) + dim(" · ") +
		t.Paint("--compact", term.ColorBrightCyan, nil) + "\n"))
	a.stderr.Write([]byte(dim("Run ") + t.Paint(a.name+" help <command>", term.ColorCyan, nil) + dim(" or ") + t.Paint(a.name+" <command> --help", term.ColorCyan, nil) + dim(" for details.") + "\n"))
	if !all && len(core) > 0 {
		a.stderr.Write([]byte(dim("Run ") + t.Paint(a.name+" help --all", term.ColorCyan, nil) + dim(" to describe every command.") + "\n"))
	}
}

func groupIcon(group string) string {
	switch strings.ToLower(group) {
	case "project":
		return "◆"
	case "inspect":
		return "◎"
	case "build":
		return "▲"
	case "develop":
		return "▸"
	case "ship":
		return "↗"
	default:
		return "·"
	}
}

func firstNonEmptyStr(vals ...string) string {
	for _, v := range vals {
		if v != "" {
			return v
		}
	}
	return ""
}

type cmdGroup struct {
	name string
	cmds []*Command
}

func (a *App) groupedCommands(skipCore bool) []cmdGroup {
	// Preserve insertion order of groups as first seen, but sort ungrouped last
	seen := map[string]int{}
	var groups []cmdGroup
	for _, c := range a.commands {
		if c.Hidden || (skipCore && c.Core) {
			continue
		}
		g := c.Group
		if g == "" {
			g = "other"
		}
		if idx, ok := seen[g]; ok {
			groups[idx].cmds = append(groups[idx].cmds, c)
		} else {
			seen[g] = len(groups)
			groups = append(groups, cmdGroup{name: g, cmds: []*Command{c}})
		}
	}
	// Ensure deterministic order for known groups
	order := map[string]int{
		"project": 0,
		"inspect": 1,
		"build":   2,
		"develop": 3,
		"ship":    4,
		"other":   5,
	}
	sort.Slice(groups, func(i, j int) bool {
		oi, okI := order[groups[i].name]
		oj, okJ := order[groups[j].name]
		if okI && okJ {
			return oi < oj
		}
		if okI {
			return true
		}
		if okJ {
			return false
		}
		return groups[i].name < groups[j].name
	})
	// hide "other" label
	for i := range groups {
		if groups[i].name == "other" {
			groups[i].name = ""
		}
	}
	return groups
}

func (a *App) printCommandHelp(cmd *Command) {
	t := a.terminal
	cleanTitle := term.Sanitize(a.name + " " + cmd.Name)
	bar := strings.Repeat("─", len([]rune(cleanTitle))+4)
	a.stderr.Write([]byte(t.Paint("╭"+bar+"╮", term.ColorCyan, []term.Style{term.StyleDim}) + "\n"))
	a.stderr.Write([]byte(
		t.Paint("│ ", term.ColorCyan, []term.Style{term.StyleDim}) +
			t.Paint("◈ ", term.ColorBrightGreen, []term.Style{term.StyleBold}) +
			t.Paint(cleanTitle, term.ColorBrightCyan, []term.Style{term.StyleBold}) +
			t.Paint(" │", term.ColorCyan, []term.Style{term.StyleDim}) + "\n",
	))
	a.stderr.Write([]byte(t.Paint("╰"+bar+"╯", term.ColorCyan, []term.Style{term.StyleDim}) + "\n"))
	if cmd.About != "" {
		a.stderr.Write([]byte("  " + term.Sanitize(cmd.About) + "\n"))
	}
	if cmd.Example != "" {
		a.stderr.Write([]byte("\n" + t.Paint("▸ Example:", term.ColorBrightCyan, []term.Style{term.StyleBold}) + "\n"))
		a.stderr.Write([]byte("  " + t.Paint(cmd.Example, term.ColorBrightGreen, nil) + "\n"))
	}
	a.stderr.Write([]byte("\n"))
	usageTitle := t.Paint("▸ ", term.ColorBrightGreen, []term.Style{term.StyleBold}) + t.Paint("USAGE", term.ColorBrightCyan, []term.Style{term.StyleBold})
	a.stderr.Write([]byte(usageTitle + "\n"))
	a.stderr.Write([]byte("  " + t.Paint(a.name+" "+cmd.Name, term.ColorCyan, nil) + " " + t.Paint("[options]", term.ColorDefault, []term.Style{term.StyleDim}) + "\n"))
	a.stderr.Write([]byte("  " + t.Paint(a.name+" help "+cmd.Name, term.ColorDefault, []term.Style{term.StyleDim}) + t.Paint("          canonical", term.ColorDefault, []term.Style{term.StyleDim}) + "\n"))
	a.stderr.Write([]byte("  " + t.Paint(a.name+" "+cmd.Name+" --help | -h", term.ColorDefault, []term.Style{term.StyleDim}) + t.Paint("    flag alias", term.ColorDefault, []term.Style{term.StyleDim}) + "\n"))
	a.stderr.Write([]byte("\n"))

	fs := flag.NewFlagSet(cmd.Name, flag.ContinueOnError)
	fs.SetOutput(a.stderr)
	if cmd.Register != nil {
		cmd.Register(fs)
	}
	RegisterOutputFlags(fs)
	hasFlags := false
	fs.VisitAll(func(f *flag.Flag) { hasFlags = true })
	if hasFlags {
		optsTitle := t.Paint("▸ ", term.ColorBrightGreen, []term.Style{term.StyleBold}) + t.Paint("OPTIONS", term.ColorBrightCyan, []term.Style{term.StyleBold})
		a.stderr.Write([]byte(optsTitle + "\n"))
		maxFlag := 0
		fs.VisitAll(func(f *flag.Flag) {
			if l := len("--" + f.Name); l > maxFlag {
				maxFlag = l
			}
		})
		fs.VisitAll(func(f *flag.Flag) {
			rawName := "--" + f.Name
			pad := strings.Repeat(" ", max(0, maxFlag-len(rawName)))
			defVal := ""
			if f.DefValue != "" && f.DefValue != "false" {
				defVal = t.Paint(" (default "+f.DefValue+")", term.ColorGray, []term.Style{term.StyleDim})
			}
			a.stderr.Write([]byte("  " + t.Paint(rawName, term.ColorBrightYellow, nil) + pad + "  " + term.Sanitize(f.Usage) + defVal + "\n"))
		})
	} else {
		a.stderr.Write([]byte(t.Paint("No options.", term.ColorDefault, []term.Style{term.StyleDim}) + "\n"))
	}
	if cmd.Example != "" {
		a.stderr.Write([]byte("\n" + t.Paint("Try:", term.ColorDefault, []term.Style{term.StyleBold, term.StyleDim}) + " " + t.Paint(cmd.Example, term.ColorGreen, nil) + "\n"))
	}
}
