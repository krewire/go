package docscheck

import (
	"regexp"
	"sort"
	"strings"
	"testing"
)

const commandsDoc = "docs/tools/krew/commands.md"

var (
	cmdHeading = regexp.MustCompile("^###\\s+`([a-z]+) ([a-z][a-z0-9:-]*)")
	flagToken  = regexp.MustCompile(`(?:^|[\s\x60(\[/=,])--([a-z][a-z0-9-]*)`)
	groupLine  = regexp.MustCompile(`^\s{2}([a-z]+)\s{2,}(.+)$`)
)

// globalFlags are accepted by every krew command (handled by the tui App).
var globalFlags = map[string]bool{"help": true, "all": true}

type cmdSection struct {
	binary, name string
	line         int
	text         []string // section lines, including fenced code
}

func commandSections(src string) []cmdSection {
	var out []cmdSection
	var cur *cmdSection
	for i, line := range strings.Split(src, "\n") {
		if strings.HasPrefix(line, "#") {
			if m := cmdHeading.FindStringSubmatch(line); m != nil {
				out = append(out, cmdSection{binary: m[1], name: m[2], line: i + 1})
				cur = &out[len(out)-1]
			} else if strings.HasPrefix(line, "## ") || strings.HasPrefix(line, "### ") {
				cur = nil
			}
		}
		if cur != nil {
			cur.text = append(cur.text, line)
		}
	}
	return out
}

// TestCLIReferenceCommands checks commands.md against the recorded krew
// registry: one section per visible command, no phantom commands, and only
// the krew binary name.
func TestCLIReferenceCommands(t *testing.T) {
	root, ex := repo(t)
	reg, err := LoadRegistry(root)
	if err != nil {
		t.Fatal(err)
	}
	src := string(read(t, root, commandsDoc))
	documented := map[string]bool{}
	for _, s := range commandSections(src) {
		documented[s.name] = true
		if s.binary != "krew" && !ex.Allows("cli-command", commandsDoc, s.binary+" "+s.name) {
			t.Errorf("%s:%d: heading uses binary %q; the CLI is krew", commandsDoc, s.line, s.binary)
		}
		if _, ok := reg.Command(s.name); !ok && !ex.Allows("cli-command", commandsDoc, s.name) {
			t.Errorf("%s:%d: %q is not a registered krew command (phantom)", commandsDoc, s.line, s.name)
		}
	}
	for _, c := range reg.Commands {
		if !c.Hidden && !documented[c.Name] && !ex.Allows("cli-command", commandsDoc, c.Name) {
			t.Errorf("%s: registered command %q (group %s) has no ### `krew %s` section", commandsDoc, c.Name, c.Group, c.Name)
		}
		if c.Hidden && !strings.Contains(src, "krew "+c.Name) && !ex.Allows("cli-command", commandsDoc, c.Name) {
			t.Errorf("%s: hidden alias %q is not mentioned", commandsDoc, c.Name)
		}
	}
}

// TestCLIReferenceFlags fails on any --flag in a command section that the
// command does not register.
func TestCLIReferenceFlags(t *testing.T) {
	root, ex := repo(t)
	reg, err := LoadRegistry(root)
	if err != nil {
		t.Fatal(err)
	}
	for _, s := range commandSections(string(read(t, root, commandsDoc))) {
		c, ok := reg.Command(s.name)
		if !ok {
			continue
		}
		known := map[string]bool{}
		for _, f := range c.Flags {
			known[f] = true
		}
		for i, line := range s.text {
			for _, m := range flagToken.FindAllStringSubmatch(line, -1) {
				f := m[1]
				if known[f] || globalFlags[f] || ex.Allows("cli-flag", commandsDoc, s.name+" --"+f) {
					continue
				}
				t.Errorf("%s:%d: krew %s does not register --%s", commandsDoc, s.line+i, s.name, f)
			}
		}
	}
}

// TestCLIReferenceGroups checks the "Command Groups Overview" block against
// each command's registered group and core flag.
func TestCLIReferenceGroups(t *testing.T) {
	root, _ := repo(t)
	reg, err := LoadRegistry(root)
	if err != nil {
		t.Fatal(err)
	}
	src := string(read(t, root, commandsDoc))
	i := strings.Index(src, "## Command Groups Overview")
	if i < 0 {
		t.Fatalf("%s: Command Groups Overview section missing", commandsDoc)
	}
	block := src[i:]
	start := strings.Index(block, "```text\n")
	end := strings.Index(block[start+8:], "```")
	if start < 0 || end < 0 {
		t.Fatalf("%s: overview text block missing", commandsDoc)
	}
	got := map[string][]string{}
	section := ""
	for _, line := range strings.Split(block[start+8:start+8+end], "\n") {
		switch {
		case strings.HasPrefix(line, "CORE"):
			section = "core"
		case strings.HasPrefix(line, "ADVANCED"):
			section = "advanced"
		case section == "core" && strings.TrimSpace(line) != "":
			got["core"] = append(got["core"], splitDots(line)...)
		case section == "advanced":
			if m := groupLine.FindStringSubmatch(line); m != nil {
				got[m[1]] = append(got[m[1]], splitDots(m[2])...)
			}
		}
	}
	want := map[string][]string{}
	for _, c := range reg.Commands {
		if c.Hidden {
			continue
		}
		if c.Core {
			want["core"] = append(want["core"], c.Name)
		} else {
			want[c.Group] = append(want[c.Group], c.Name)
		}
	}
	for g := range union(got, want) {
		a, b := sorted(got[g]), sorted(want[g])
		if strings.Join(a, " ") != strings.Join(b, " ") {
			t.Errorf("%s overview group %q lists [%s], registry has [%s]", commandsDoc, g, strings.Join(a, " "), strings.Join(b, " "))
		}
	}
}

func splitDots(s string) []string {
	var out []string
	for _, f := range strings.Split(s, "·") {
		if f = strings.TrimSpace(f); f != "" {
			out = append(out, f)
		}
	}
	return out
}

func sorted(s []string) []string {
	s = append([]string(nil), s...)
	sort.Strings(s)
	return s
}

func union(a, b map[string][]string) map[string]bool {
	out := map[string]bool{}
	for k := range a {
		out[k] = true
	}
	for k := range b {
		out[k] = true
	}
	return out
}

var invocation = regexp.MustCompile(`^\s*(?:\$\s+)?krew ([a-z][a-z0-9:-]*)([^|;&#\n]*)`)

type codeSegment struct {
	line int
	text string
}

var inlineSpan = regexp.MustCompile("`([^`\n]+)`")

// codeSegments returns the lines of fenced code blocks and the inline code
// spans of a Markdown document: the places where commands are written to be
// typed, as opposed to prose that merely mentions krew.
func codeSegments(src string) []codeSegment {
	var out []codeSegment
	fence := ""
	for i, line := range strings.Split(src, "\n") {
		trim := strings.TrimSpace(line)
		if fence != "" {
			if strings.HasPrefix(trim, fence) {
				fence = ""
			} else {
				out = append(out, codeSegment{i + 1, line})
			}
			continue
		}
		if strings.HasPrefix(trim, "```") || strings.HasPrefix(trim, "~~~") {
			fence = trim[:3]
			continue
		}
		for _, m := range inlineSpan.FindAllStringSubmatch(line, -1) {
			out = append(out, codeSegment{i + 1, m[1]})
		}
	}
	return out
}

// builtinWords are krew first arguments handled by the tui App itself.
var builtinWords = map[string]bool{"help": true}

// TestCLIInvocations checks every `krew <command> --flag` invocation in
// Core documentation (prose and code blocks): the command must be
// registered (or be a documented hint word) and each flag registered on it.
func TestCLIInvocations(t *testing.T) {
	root, ex := repo(t)
	reg, err := LoadRegistry(root)
	if err != nil {
		t.Fatal(err)
	}
	hints := hintWords(string(read(t, root, commandsDoc)))
	files, err := MarkdownFiles(root)
	if err != nil {
		t.Fatal(err)
	}
	n := 0
	for _, f := range files {
		if strings.HasPrefix(f, "templates/") {
			continue
		}
		for _, seg := range codeSegments(string(read(t, root, f))) {
			i, line := seg.line-1, seg.text
			for _, m := range invocation.FindAllStringSubmatch(line, -1) {
				name, rest := m[1], m[2]
				if i := strings.Index(rest+" ", " -- "); i >= 0 {
					rest = rest[:i] // arguments after "--" belong to the program, not krew
				}
				if builtinWords[name] || hints[name] {
					continue
				}
				n++
				c, ok := reg.Command(name)
				if !ok {
					if !ex.Allows("cli-command", f, name) {
						t.Errorf("%s:%d: `krew %s` is not a registered command", f, i+1, name)
					}
					continue
				}
				known := map[string]bool{}
				for _, fl := range c.Flags {
					known[fl] = true
				}
				for _, fm := range flagToken.FindAllStringSubmatch(" "+rest, -1) {
					fl := fm[1]
					if !known[fl] && !globalFlags[fl] && !ex.Allows("cli-flag", f, name+" --"+fl) {
						t.Errorf("%s:%d: `krew %s` does not register --%s", f, i+1, name, fl)
					}
				}
			}
		}
	}
	t.Logf("checked %d krew invocations", n)
}

// hintWords returns the "krew <word>" names commands.md documents as hints
// for commands from other tools (they print a suggestion, not run).
func hintWords(src string) map[string]bool {
	out := map[string]bool{}
	i := strings.Index(src, "Typing a command from another tool")
	if i < 0 {
		return out
	}
	para := src[i:]
	if j := strings.Index(para, "\n\n"); j >= 0 {
		para = para[:j]
	}
	for _, m := range regexp.MustCompile("`krew ([a-z]+)` →").FindAllStringSubmatch(para, -1) {
		out[m[1]] = true
	}
	return out
}
