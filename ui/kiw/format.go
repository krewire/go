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

type formatLineStats struct {
	leadingClose    int
	isBranch        bool
	netDelta        int
	unclosedRaw     string
	unclosedOpenTag bool
}

func openTagLineCloses(s string) (closed bool, selfClose bool, closeIdx int) {
	var quote byte
	brace := 0
	for i := 0; i < len(s); i++ {
		c := s[i]
		if quote != 0 {
			if c == quote && (i == 0 || s[i-1] != '\\') {
				quote = 0
			}
			continue
		}
		switch c {
		case '"', '\'':
			quote = c
		case '{':
			brace++
		case '}':
			if brace > 0 {
				brace--
			}
		case '>':
			if brace == 0 {
				j := i - 1
				for j >= 0 && (s[j] == ' ' || s[j] == '\t') {
					j--
				}
				return true, j >= 0 && s[j] == '/', i
			}
		}
	}
	return false, false, -1
}

func isBranchToken(s string) bool {
	lower := strings.ToLower(s)
	return strings.HasPrefix(lower, "<else>") ||
		strings.HasPrefix(lower, "<else/>") ||
		strings.HasPrefix(lower, "<else ") ||
		strings.HasPrefix(lower, "{:else}") ||
		strings.HasPrefix(lower, "{:else ") ||
		strings.HasPrefix(lower, "{{else}}") ||
		strings.HasPrefix(lower, "{{else ") ||
		strings.HasPrefix(lower, "{{- else}}") ||
		strings.HasPrefix(lower, "{{- else ")
}

func analyzeFormatLine(line string) formatLineStats {
	var st formatLineStats
	if isBranchToken(line) {
		st.isBranch = true
	}

	n := len(line)
	seenContent := false
	leadingPhase := true
	branchConsumed := false

	i := 0
	for i < n {
		c := line[i]
		if c == ' ' || c == '\t' {
			i++
			continue
		}

		// Go template action: {{ ... }}
		if i+1 < n && c == '{' && line[i+1] == '{' {
			end := strings.Index(line[i+2:], "}}")
			if end < 0 {
				break
			}
			inner := strings.TrimSpace(strings.TrimSuffix(strings.TrimPrefix(line[i+2:i+2+end], "-"), "-"))
			// Skip template comments {{/* ... */}}
			if strings.HasPrefix(inner, "/*") {
				i += end + 4
				continue
			}
			fields := strings.Fields(inner)
			if len(fields) > 0 {
				kw := fields[0]
				switch kw {
				case "if", "range", "with", "define", "block":
					st.netDelta++
					leadingPhase = false
				case "else":
					if !branchConsumed && !seenContent {
						branchConsumed = true
					}
					leadingPhase = false
				case "end":
					st.netDelta--
					if leadingPhase {
						st.leadingClose++
					}
				}
			}
			seenContent = true
			i += end + 4
			continue
		}

		// Legacy block tokens: {#if}, {#each}, {#snippet}, {:else}, {/if}, {/each}, {/snippet}
		if c == '{' && i+1 < n && (line[i+1] == '#' || line[i+1] == ':' || line[i+1] == '/') {
			end := findClosingBrace(line, i)
			if end < 0 {
				break
			}
			inner := strings.TrimSpace(line[i+1 : end])
			switch {
			case strings.HasPrefix(inner, "#if") || strings.HasPrefix(inner, "#each") || strings.HasPrefix(inner, "#snippet"):
				st.netDelta++
				leadingPhase = false
			case strings.HasPrefix(inner, ":else"):
				if !branchConsumed && !seenContent {
					branchConsumed = true
				}
				leadingPhase = false
			case strings.HasPrefix(inner, "/if") || strings.HasPrefix(inner, "/each") || strings.HasPrefix(inner, "/snippet"):
				st.netDelta--
				if leadingPhase {
					st.leadingClose++
				}
			}
			seenContent = true
			i = end + 1
			continue
		}

		// HTML comment inline
		if strings.HasPrefix(line[i:], "<!--") {
			end := strings.Index(line[i+4:], "-->")
			if end < 0 {
				break
			}
			i += end + 7
			continue
		}

		// XML / HTML doctype or processing instruction
		if strings.HasPrefix(line[i:], "<!") || strings.HasPrefix(line[i:], "<?") {
			end := strings.IndexByte(line[i:], '>')
			if end < 0 {
				break
			}
			leadingPhase = false
			seenContent = true
			i += end + 1
			continue
		}

		// HTML / component / control tag: <...>
		if c == '<' && i+1 < n && (line[i+1] == '/' || isTagNameStart(line[i+1])) {
			isClose := line[i+1] == '/'
			nameStart := i + 1
			if isClose {
				nameStart++
			}
			nameEnd := nameStart
			for nameEnd < n && isTagNameChar(line[nameEnd]) {
				nameEnd++
			}
			tagName := line[nameStart:nameEnd]
			lowerName := strings.ToLower(tagName)

			gt := findTagClose(line, nameEnd)
			if gt < 0 {
				if !isClose && !voidHTMLElements[lowerName] && lowerName != "else" {
					st.unclosedOpenTag = true
				}
				break
			}

			beforeGT := gt - 1
			for beforeGT >= nameEnd && (line[beforeGT] == ' ' || line[beforeGT] == '\t') {
				beforeGT--
			}
			selfClose := !isClose && line[beforeGT] == '/'

			if isClose {
				st.netDelta--
				if leadingPhase {
					st.leadingClose++
				}
			} else if lowerName == "else" {
				if !branchConsumed && !seenContent {
					branchConsumed = true
				}
				leadingPhase = false
			} else if !selfClose && !voidHTMLElements[lowerName] {
				if rawBlockNames[lowerName] {
					closePat := "</" + lowerName + ">"
					if idx := strings.Index(strings.ToLower(line[gt+1:]), closePat); idx >= 0 {
						// Raw block opens and closes on the same line.
						leadingPhase = false
						seenContent = true
						i = gt + 1 + idx + len(closePat)
						continue
					}
					st.unclosedRaw = lowerName
					leadingPhase = false
					seenContent = true
					break
				}
				st.netDelta++
				leadingPhase = false
			} else {
				leadingPhase = false
			}

			seenContent = true
			i = gt + 1
			continue
		}

		// Plain text content.
		leadingPhase = false
		seenContent = true
		i++
	}

	return st
}

func isTagNameStart(b byte) bool {
	return (b >= 'a' && b <= 'z') || (b >= 'A' && b <= 'Z') || b == '_'
}

func isTagNameChar(b byte) bool {
	return isTagNameStart(b) || (b >= '0' && b <= '9') || b == '-' || b == '_' || b == '.' || b == ':'
}

func findClosingBrace(s string, from int) int {
	depth := 0
	var quote byte
	for i := from; i < len(s); i++ {
		c := s[i]
		if quote != 0 {
			if c == quote && (i == 0 || s[i-1] != '\\') {
				quote = 0
			}
			continue
		}
		switch c {
		case '"', '\'':
			quote = c
		case '{':
			depth++
		case '}':
			depth--
			if depth == 0 {
				return i
			}
		}
	}
	return -1
}

func findTagClose(s string, from int) int {
	var quote byte
	brace := 0
	for i := from; i < len(s); i++ {
		c := s[i]
		if quote != 0 {
			if c == quote && (i == 0 || s[i-1] != '\\') {
				quote = 0
			}
			continue
		}
		switch c {
		case '"', '\'':
			quote = c
		case '{':
			brace++
		case '}':
			if brace > 0 {
				brace--
			}
		case '>':
			if brace == 0 {
				return i
			}
		}
	}
	return -1
}
