package kiw

import (
	"strings"
)

const formatIndentUnit = "  "

var voidHTMLElements = map[string]bool{
	"area": true, "base": true, "br": true, "col": true, "embed": true,
	"hr": true, "img": true, "input": true, "link": true, "meta": true,
	"param": true, "source": true, "track": true, "wbr": true,
}

var rawBlockNames = map[string]bool{
	"style": true, "script": true, "markdown": true, "pre": true, "textarea": true,
}

// Format formats a .kiw template file with canonical 2-space indentation,
// LF line endings, trimmed trailing whitespace, and a single trailing newline.
// YAML frontmatter, raw blocks (<style>, <script>, <markdown>, <pre>,
// <textarea>), and multi-line HTML comments preserve their inner content.
func Format(src string) string {
	norm := strings.ReplaceAll(src, "\r\n", "\n")
	norm = strings.ReplaceAll(norm, "\r", "\n")
	if strings.TrimSpace(norm) == "" {
		return ""
	}

	lines := strings.Split(norm, "\n")
	out := make([]string, 0, len(lines))

	i := 0
	// Preserve leading YAML frontmatter verbatim (with trailing whitespace trimmed).
	if strings.TrimSpace(lines[0]) == "---" {
		end := -1
		for j := 1; j < len(lines); j++ {
			if strings.TrimSpace(lines[j]) == "---" {
				end = j
				break
			}
		}
		if end > 0 {
			for j := 0; j <= end; j++ {
				out = append(out, strings.TrimRight(lines[j], " \t"))
			}
			i = end + 1
		}
	}

	depth := 0
	blankRun := 0
	rawEndTag := ""
	inComment := false
	inOpenTag := false
	openTagBaseDepth := 0

	emit := func(line string) {
		out = append(out, line)
	}

	for ; i < len(lines); i++ {
		rawLine := strings.TrimRight(lines[i], " \t")
		trimmed := strings.TrimSpace(rawLine)

		// Inside a raw block (<style>, <script>, <markdown>, <pre>, <textarea>).
		if rawEndTag != "" {
			lower := strings.ToLower(trimmed)
			if strings.HasPrefix(lower, rawEndTag) {
				emit(strings.Repeat(formatIndentUnit, depth) + trimmed)
				rawEndTag = ""
			} else {
				emit(rawLine)
			}
			blankRun = 0
			continue
		}

		// Inside a multi-line HTML comment.
		if inComment {
			emit(rawLine)
			if strings.Contains(rawLine, "-->") {
				inComment = false
			}
			blankRun = 0
			continue
		}

		// Inside a multi-line opening tag.
		if inOpenTag {
			if trimmed == "" {
				continue
			}
			if trimmed == ">" || trimmed == "/>" {
				emit(strings.Repeat(formatIndentUnit, openTagBaseDepth) + trimmed)
				inOpenTag = false
				if trimmed == ">" {
					depth = openTagBaseDepth + 1
				} else {
					depth = openTagBaseDepth
				}
			} else {
				emit(strings.Repeat(formatIndentUnit, openTagBaseDepth+1) + trimmed)
				if closed, selfClose, closeIdx := openTagLineCloses(trimmed); closed {
					inOpenTag = false
					if selfClose {
						depth = openTagBaseDepth
					} else {
						depth = openTagBaseDepth + 1
						if closeIdx+1 < len(trimmed) {
							rest := analyzeFormatLine(trimmed[closeIdx+1:])
							depth += rest.netDelta
							if depth < 0 {
								depth = 0
							}
						}
					}
				}
			}
			blankRun = 0
			continue
		}

		// Collapse runs of more than one consecutive blank line.
		if trimmed == "" {
			if len(out) == 0 {
				continue
			}
			blankRun++
			if blankRun <= 1 {
				emit("")
			}
			continue
		}
		blankRun = 0

		// Single or multi-line HTML comment starting at this line.
		if strings.HasPrefix(trimmed, "<!--") {
			emit(strings.Repeat(formatIndentUnit, depth) + trimmed)
			if !strings.Contains(trimmed[4:], "-->") {
				inComment = true
			}
			continue
		}

		// Scan tokens on this line to determine indentation before/after.
		stats := analyzeFormatLine(trimmed)

		lineDepth := depth - stats.leadingClose
		if stats.isBranch {
			lineDepth--
		}
		if lineDepth < 0 {
			lineDepth = 0
		}

		emit(strings.Repeat(formatIndentUnit, lineDepth) + trimmed)

		// If this line starts a raw block without closing it on the same line, enter raw mode.
		if stats.unclosedRaw != "" {
			rawEndTag = "</" + stats.unclosedRaw + ">"
			continue
		}

		// If this line leaves a tag open across lines, enter continuation mode.
		if stats.unclosedOpenTag {
			inOpenTag = true
			openTagBaseDepth = lineDepth
			continue
		}

		depth += stats.netDelta
		if depth < 0 {
			depth = 0
		}
	}

	// Trim trailing blank lines and append a single newline.
	for len(out) > 0 && out[len(out)-1] == "" {
		out = out[:len(out)-1]
	}
	if len(out) == 0 {
		return ""
	}
	return strings.Join(out, "\n") + "\n"
}
