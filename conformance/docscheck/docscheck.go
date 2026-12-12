// Package docscheck verifies that Core documentation matches the repository:
// local links resolve, module and workload inventories and counts come from
// code, module reference pages name real import paths, and the krew CLI
// reference agrees with a snapshot of the real command registry.
//
// The checks run as ordinary Go tests (go test ./conformance/docscheck/...)
// and therefore in every CI test job. Intentional deviations are recorded in
// docs/verification/exceptions.json with an owner, rationale, and review
// date; an expired or unused exception fails the suite.
package docscheck

import (
	"bufio"
	"bytes"
	"errors"
	"io/fs"
	"os"
	"path"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
)

// RepoRoot walks up from dir to the directory that holds go.work.
func RepoRoot(dir string) (string, error) {
	dir, err := filepath.Abs(dir)
	if err != nil {
		return "", err
	}
	for {
		if _, err := os.Stat(filepath.Join(dir, "go.work")); err == nil {
			return dir, nil
		}
		parent := filepath.Dir(dir)
		if parent == dir {
			return "", errors.New("docscheck: go.work not found above " + dir)
		}
		dir = parent
	}
}

// skipDir reports directories whose Markdown is not Core documentation.
func skipDir(name string) bool {
	switch name {
	case ".git", "node_modules", "testdata", "dist", "vendor":
		return true
	}
	return false
}

// MarkdownFiles returns repository-relative, slash-separated paths of every
// Markdown file under root, sorted.
func MarkdownFiles(root string) ([]string, error) {
	var out []string
	err := filepath.WalkDir(root, func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if d.IsDir() {
			if p != root && skipDir(d.Name()) {
				return filepath.SkipDir
			}
			return nil
		}
		if strings.HasSuffix(d.Name(), ".md") {
			rel, _ := filepath.Rel(root, p)
			out = append(out, filepath.ToSlash(rel))
		}
		return nil
	})
	sort.Strings(out)
	return out, err
}

// Link is one inline Markdown link or image target.
type Link struct {
	Line   int
	Target string
}

var (
	inlineCode = regexp.MustCompile("`[^`\n]*`")
	linkRe     = regexp.MustCompile(`\]\(\s*<?([^)\s>]+)>?(?:\s+"[^"]*")?\s*\)`)
	refDefRe   = regexp.MustCompile(`^\s{0,3}\[[^\]]+\]:\s*<?(\S+?)>?(?:\s+.*)?$`)
)

// ProseLines returns the lines of a Markdown document with fenced code
// blocks blanked and inline code spans removed, preserving line numbers.
func ProseLines(src []byte) []string {
	var lines []string
	fence := ""
	sc := bufio.NewScanner(bytes.NewReader(src))
	sc.Buffer(make([]byte, 1<<20), 1<<20)
	for sc.Scan() {
		line := sc.Text()
		trim := strings.TrimSpace(line)
		if fence != "" {
			if strings.HasPrefix(trim, fence) {
				fence = ""
			}
			lines = append(lines, "")
			continue
		}
		if strings.HasPrefix(trim, "```") || strings.HasPrefix(trim, "~~~") {
			fence = trim[:3]
			lines = append(lines, "")
			continue
		}
		lines = append(lines, inlineCode.ReplaceAllString(line, "``"))
	}
	return lines
}

// Links extracts inline and reference-definition link targets outside code.
func Links(src []byte) []Link {
	var out []Link
	for i, line := range ProseLines(src) {
		for _, m := range linkRe.FindAllStringSubmatch(line, -1) {
			out = append(out, Link{Line: i + 1, Target: m[1]})
		}
		if m := refDefRe.FindStringSubmatch(line); m != nil {
			out = append(out, Link{Line: i + 1, Target: m[1]})
		}
	}
	return out
}

var schemeRe = regexp.MustCompile(`^[a-zA-Z][a-zA-Z0-9+.-]*:`)

// IsExternal reports whether a link target is an absolute URL (any scheme).
func IsExternal(target string) bool { return schemeRe.MatchString(target) }

// Resolve joins a relative link target against the linking file and returns
// the repository-relative path and fragment. ok is false when the target
// escapes the repository root.
func Resolve(file, target string) (rel, fragment string, ok bool) {
	p, frag, _ := strings.Cut(target, "#")
	if p == "" {
		return file, frag, true
	}
	if strings.HasPrefix(p, "/") {
		rel = path.Clean(strings.TrimPrefix(p, "/"))
	} else {
		rel = path.Clean(path.Join(path.Dir(file), p))
	}
	if rel == ".." || strings.HasPrefix(rel, "../") {
		return rel, frag, false
	}
	return rel, frag, true
}

var (
	headingRe  = regexp.MustCompile(`^\s{0,3}#{1,6}\s+(.*?)\s*#*\s*$`)
	htmlAnchor = regexp.MustCompile(`<a\s+(?:name|id)="([^"]+)"`)
	slugDrop   = regexp.MustCompile(`[^\p{L}\p{N}\- _]`)
)

// Anchors returns the GitHub-style heading anchors defined by a document.
func Anchors(src []byte) map[string]bool {
	out := map[string]bool{}
	seen := map[string]int{}
	fence := false
	for _, line := range strings.Split(string(src), "\n") {
		trim := strings.TrimSpace(line)
		if strings.HasPrefix(trim, "```") || strings.HasPrefix(trim, "~~~") {
			fence = !fence
			continue
		}
		if fence {
			continue
		}
		for _, m := range htmlAnchor.FindAllStringSubmatch(line, -1) {
			out[m[1]] = true
		}
		m := headingRe.FindStringSubmatch(line)
		if m == nil {
			continue
		}
		slug := Slug(m[1])
		if n := seen[slug]; n > 0 {
			out[slug+"-"+itoa(n)] = true
		} else {
			out[slug] = true
		}
		seen[slug]++
	}
	return out
}

var mdLinkText = regexp.MustCompile(`\[([^\]]*)\]\([^)]*\)`)

// Slug converts heading text to its GitHub anchor.
func Slug(heading string) string {
	s := mdLinkText.ReplaceAllString(heading, "$1")
	s = strings.ToLower(s)
	s = slugDrop.ReplaceAllString(s, "")
	return strings.ReplaceAll(s, " ", "-")
}

func itoa(n int) string {
	if n == 0 {
		return "0"
	}
	var b []byte
	for ; n > 0; n /= 10 {
		b = append([]byte{byte('0' + n%10)}, b...)
	}
	return string(b)
}
