package docscheck

import (
	"fmt"
	"regexp"
	"strings"
	"time"
)

// Snippet directives mark fenced code blocks as executable documentation.
// A directive is an HTML comment on the line(s) before the fence, so it is
// invisible on GitHub and the site:
//
//	<!-- docs:run id=quickstart session=quickstart requires=krew,go timeout=5m -->
//	<!-- docs:compile id=router-example imports=fmt,net/http,github.com/krewire/krewire/router -->
//	<!-- docs:pseudocode -->
//
// run       execute the block with bash -euo pipefail in a fresh temp dir;
//           blocks sharing a session run in order in one script and dir.
//           Keys: requires (binaries that must be on PATH), timeout,
//           expect (substring the combined output must contain).
// compile   build a Go block against the Core workspace. A block without a
//           package clause is wrapped in package main / func main with the
//           listed imports.
// pseudocode  illustrative only; never executed (documents intent).
//
// See docs/verification/executable-docs.md.

// Snippet is one marked fenced block.
type Snippet struct {
	File    string
	Line    int    // line of the opening fence
	Kind    string // run, compile, pseudocode
	ID      string
	Session string
	Attrs   map[string]string
	Lang    string
	Body    string
}

// Requires lists the binaries a run snippet needs.
func (s Snippet) Requires() []string {
	if v := s.Attrs["requires"]; v != "" {
		return strings.Split(v, ",")
	}
	return nil
}

// Timeout is the run/compile deadline (default 2m).
func (s Snippet) Timeout() time.Duration {
	if d, err := time.ParseDuration(s.Attrs["timeout"]); err == nil && d > 0 {
		return d
	}
	return 2 * time.Minute
}

var (
	directiveRe = regexp.MustCompile(`^\s*<!--\s*docs:([a-z]+)((?:\s+[a-z]+=(?:"[^"]*"|\S+?))*)\s*-->\s*$`)
	attrRe      = regexp.MustCompile(`([a-z]+)=("[^"]*"|\S+)`)
)

// ParseSnippets returns the marked blocks of a Markdown file. A directive
// that is not followed by a fenced block, or a run/compile directive without
// an id, is an error.
func ParseSnippets(file, src string) ([]Snippet, error) {
	lines := strings.Split(src, "\n")
	var out []Snippet
	for i := 0; i < len(lines); i++ {
		if marker := fenceMarker(lines[i]); marker != "" { // skip unmarked code blocks
			for i++; i < len(lines) && !strings.HasPrefix(strings.TrimSpace(lines[i]), marker); i++ {
			}
			continue
		}
		m := directiveRe.FindStringSubmatch(lines[i])
		if m == nil {
			continue
		}
		s := Snippet{File: file, Kind: m[1], Attrs: map[string]string{}}
		for _, a := range attrRe.FindAllStringSubmatch(m[2], -1) {
			s.Attrs[a[1]] = strings.Trim(a[2], `"`)
		}
		s.ID, s.Session = s.Attrs["id"], s.Attrs["session"]
		switch s.Kind {
		case "run", "compile":
			if s.ID == "" {
				return nil, fmt.Errorf("%s:%d: docs:%s needs id=", file, i+1, s.Kind)
			}
		case "pseudocode":
		default:
			return nil, fmt.Errorf("%s:%d: unknown directive docs:%s", file, i+1, s.Kind)
		}
		j := i + 1
		for j < len(lines) && strings.TrimSpace(lines[j]) == "" {
			j++
		}
		if j >= len(lines) || !strings.HasPrefix(strings.TrimSpace(lines[j]), "```") {
			return nil, fmt.Errorf("%s:%d: docs:%s is not followed by a fenced code block", file, i+1, s.Kind)
		}
		fence := strings.TrimSpace(lines[j])
		s.Line = j + 1
		s.Lang = strings.Fields(strings.TrimLeft(fence, "`") + " ")[0]
		var body []string
		k := j + 1
		for ; k < len(lines) && !strings.HasPrefix(strings.TrimSpace(lines[k]), "```"); k++ {
			body = append(body, lines[k])
		}
		if k >= len(lines) {
			return nil, fmt.Errorf("%s:%d: unterminated code block", file, s.Line)
		}
		s.Body = strings.Join(body, "\n") + "\n"
		out = append(out, s)
		i = k
	}
	return out, nil
}

// GoSource returns a compilable file for a compile snippet.
func (s Snippet) GoSource() string {
	if regexp.MustCompile(`(?m)^package\s+\w+`).MatchString(s.Body) {
		return s.Body
	}
	var b strings.Builder
	b.WriteString("package main\n\n")
	if imps := s.Attrs["imports"]; imps != "" {
		b.WriteString("import (\n")
		for _, imp := range strings.Split(imps, ",") {
			fmt.Fprintf(&b, "\t%q\n", imp)
		}
		b.WriteString(")\n\n")
	}
	b.WriteString("func main() {\n")
	b.WriteString(s.Body)
	b.WriteString("}\n")
	return b.String()
}

// fenceMarker returns the opening fence (``` or ~~~, any length) of a line.
func fenceMarker(line string) string {
	t := strings.TrimSpace(line)
	for _, c := range []string{"`", "~"} {
		n := len(t) - len(strings.TrimLeft(t, c))
		if n >= 3 {
			return strings.Repeat(c, n)
		}
	}
	return ""
}
