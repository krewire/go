package kiw

import "strings"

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
