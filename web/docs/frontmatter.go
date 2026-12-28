package book

import (
	"bytes"
	"fmt"
	"strings"

	"pkg.krewire.com/go/core/yaml"
)

// splitFrontmatter returns the YAML text of a leading --- block, the body
// after it, the number of file lines before the opening --- and whether a
// block was found. It follows parseFrontmatterAndBody exactly.
func splitFrontmatter(raw []byte) (fm string, body []byte, linesBefore int, ok bool) {
	raw = bytes.TrimPrefix(raw, []byte{0xEF, 0xBB, 0xBF})
	s := string(raw)
	text := strings.TrimLeft(s, " \t\r\n")
	if !strings.HasPrefix(text, "---") {
		return "", raw, 0, false
	}
	rest := text[3:]
	idx := strings.Index(rest, "\n---")
	if idx < 0 {
		return "", raw, 0, false
	}
	linesBefore = strings.Count(s[:len(s)-len(text)], "\n")
	after := strings.TrimLeft(rest[idx+4:], "\r\n")
	if after == "" {
		return rest[:idx], []byte("\n"), linesBefore, true
	}
	return rest[:idx], []byte(after), linesBefore, true
}

// ParseFrontmatter decodes the leading YAML frontmatter block of raw into v
// and returns the Markdown body after it. Without a block v is untouched and
// raw is returned. Unlike Load, which tolerates broken frontmatter, a YAML
// error is returned so companion packages (book/help) can fail the build.
func ParseFrontmatter(raw []byte, v any) ([]byte, error) {
	fm, body, before, ok := splitFrontmatter(raw)
	if !ok {
		return body, nil
	}
	if err := yaml.Unmarshal([]byte(fm), v); err != nil {
		return nil, fmt.Errorf("frontmatter (from line %d): %w", before+1, err)
	}
	return body, nil
}

// FrontmatterLine returns the 1-based file line of the frontmatter key at
// path (for example "video", "id"), or 0 when the key is absent. Build
// errors use it to point at the offending line.
func FrontmatterLine(raw []byte, path ...string) int {
	fm, _, before, ok := splitFrontmatter(raw)
	if !ok || len(path) == 0 {
		return 0
	}
	var doc yaml.Node
	if yaml.Unmarshal([]byte(fm), &doc) != nil || len(doc.Content) == 0 {
		return 0
	}
	n := doc.Content[0]
	line := 0
	for _, key := range path {
		if n.Kind != yaml.MappingNode {
			return line
		}
		var next *yaml.Node
		for i := 0; i+1 < len(n.Content); i += 2 {
			if n.Content[i].Value == key {
				line, next = before+n.Content[i].Line, n.Content[i+1]
				break
			}
		}
		if next == nil {
			return line
		}
		n = next
	}
	return line
}

// ContentName returns the slug and numeric ordering prefix book derives from
// a content file or directory name ("10-connect-payments.md" → slug
// "connect-payments", order 10). ok is false when there is no prefix.
func ContentName(name string) (slug string, order int, ok bool) {
	n, _ := splitOrder(name)
	if n == int(^uint(0)>>1) {
		return slugFor(name), 0, false
	}
	return slugFor(name), n, true
}

// MarkdownTitle returns the first H1 heading of body, or fallback.
func MarkdownTitle(body []byte, fallback string) string { return titleFor(body, fallback) }
