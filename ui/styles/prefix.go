package styles

import (
	"regexp"
	"strings"
)

var (
	reCSSClassTok = regexp.MustCompile(`\.([a-zA-Z_][a-zA-Z0-9_-]*)`)
)

// pairKuiSelectors transforms any CSS stylesheet so every non-prefixed class
// selector (e.g. `.btn-primary`, `.card`, `.topbar`, `.kiw-table`) is paired
// with its canonical `.kui-*` equivalent on the exact same ruleset (e.g.
// `.kui-btn-primary, .btn-primary`), keeping legacy v0.x selectors working as
// deprecated aliases with zero CSS body duplication.
//
// Safe on nested @media/@keyframes/@supports blocks; preserves strings and
// comments verbatim.
func pairKuiSelectors(css string) string {
	var out strings.Builder
	out.Grow(len(css) + len(css)/3)

	n := len(css)
	i := 0
	for i < n {
		// Pass through comments verbatim
		if css[i] == '/' && i+1 < n && css[i+1] == '*' {
			end := strings.Index(css[i+2:], "*/")
			if end == -1 {
				out.WriteString(css[i:])
				break
			}
			out.WriteString(css[i : i+2+end+2])
			i += 2 + end + 2
			continue
		}

		// Find next `{` or `}`
		openIdx := -1
		closeIdx := -1
		for j := i; j < n; j++ {
			if css[j] == '/' && j+1 < n && css[j+1] == '*' {
				end := strings.Index(css[j+2:], "*/")
				if end == -1 {
					break
				}
				j += 2 + end + 1
				continue
			}
			if css[j] == '{' {
				openIdx = j
				break
			}
			if css[j] == '}' {
				closeIdx = j
				break
			}
		}

		if closeIdx != -1 && (openIdx == -1 || closeIdx < openIdx) {
			out.WriteString(css[i : closeIdx+1])
			i = closeIdx + 1
			continue
		}
		if openIdx == -1 {
			out.WriteString(css[i:])
			break
		}

		prelude := css[i:openIdx]
		trimmed := strings.TrimSpace(prelude)

		// At-rules (@media, @keyframes, @supports, @layer, @charset, etc.) are passed through untouched.
		if strings.HasPrefix(trimmed, "@") {
			out.WriteString(prelude)
			out.WriteByte('{')
			i = openIdx + 1
			continue
		}

		// Check if this is a keyframe stop ("from", "to", "50%")
		if isKeyframeSelector(trimmed) {
			out.WriteString(prelude)
			out.WriteByte('{')
			i = openIdx + 1
			continue
		}

		// Emit paired selector list preserving leading whitespace
		leadEnd := 0
		for leadEnd < len(prelude) && (prelude[leadEnd] == ' ' || prelude[leadEnd] == '\t' || prelude[leadEnd] == '\r' || prelude[leadEnd] == '\n') {
			leadEnd++
		}
		lead := prelude[:leadEnd]
		selText := strings.TrimSpace(prelude[leadEnd:])

		out.WriteString(lead)
		out.WriteString(selText)
		out.WriteString(" {")
		i = openIdx + 1
	}

	return out.String()
}

func isKeyframeSelector(s string) bool {
	if s == "" {
		return false
	}
	for _, part := range strings.Split(s, ",") {
		p := strings.TrimSpace(part)
		if p == "from" || p == "to" {
			continue
		}
		if strings.HasSuffix(p, "%") {
			num := strings.TrimSuffix(p, "%")
			if num != "" {
				ok := true
				for k := 0; k < len(num); k++ {
					if (num[k] < '0' || num[k] > '9') && num[k] != '.' {
						ok = false
						break
					}
				}
				if ok {
					continue
				}
			}
		}
		return false
	}
	return true
}

func expandSelectorListWithKui(selText string) string {
	parts := splitTopLevelCommas(selText)
	seen := make(map[string]bool, len(parts)*2)
	var result []string

	add := func(s string) {
		if s == "" || seen[s] {
			return
		}
		seen[s] = true
		result = append(result, s)
	}

	for _, p := range parts {
		sel := strings.TrimSpace(p)
		if sel == "" {
			continue
		}
		// Skip escaped utility selectors (like .sm\:p-4, .md\:py-6) — JIT compiler handles those directly.
		if strings.Contains(sel, `\:`) || strings.Contains(sel, `\/`) {
			add(sel)
			continue
		}
		kuiSel := prefixClassesWithKui(sel)
		if kuiSel != sel {
			add(kuiSel)
		}
		add(sel)
	}
	return strings.Join(result, ", ")
}

func splitTopLevelCommas(s string) []string {
	var out []string
	depthParen := 0
	depthBracket := 0
	start := 0
	for i := 0; i < len(s); i++ {
		switch s[i] {
		case '(':
			depthParen++
		case ')':
			if depthParen > 0 {
				depthParen--
			}
		case '[':
			depthBracket++
		case ']':
			if depthBracket > 0 {
				depthBracket--
			}
		case ',':
			if depthParen == 0 && depthBracket == 0 {
				out = append(out, s[start:i])
				start = i + 1
			}
		}
	}
	out = append(out, s[start:])
	return out
}

func prefixClassesWithKui(sel string) string {
	// Protect attribute selectors `[...]` and strings `"..."` from class replacement
	var b strings.Builder
	b.Grow(len(sel) + 16)
	i := 0
	n := len(sel)
	for i < n {
		if sel[i] == '[' {
			end := strings.IndexByte(sel[i:], ']')
			if end != -1 {
				b.WriteString(sel[i : i+end+1])
				i += end + 1
				continue
			}
		}
		if sel[i] == '"' || sel[i] == '\'' {
			q := sel[i]
			b.WriteByte(q)
			i++
			for i < n && sel[i] != q {
				b.WriteByte(sel[i])
				i++
			}
			if i < n {
				b.WriteByte(q)
				i++
			}
			continue
		}
		if sel[i] == '.' {
			loc := reCSSClassTok.FindStringSubmatchIndex(sel[i:])
			if loc != nil && loc[0] == 0 {
				name := sel[i+loc[2] : i+loc[3]]
				// Keep state/dark markers unprefixed so `[data-theme="dark"]` / `.dark` continue matching cleanly.
				if strings.HasPrefix(name, "kui-") || name == "dark" || name == "open" || name == "active" ||
					name == "hidden" || name == "is-active" || name == "is-open" || name == "is-completed" ||
					name == "is-read" || name == "is-leaving" || name == "is-hidden" || name == "completed" || name == "copied" || name == "has-active" ||
					name == "sidebar-open" || name == "drawer-open" || name == "drawer-active" ||
					name == "backdrop-open" || name == "group" || name == "peer" || name == "nested" ||
					name == "current" || name == "prev" || name == "next" || name == "icon-sun" || name == "icon-moon" {
					b.WriteByte('.')
					b.WriteString(name)
				} else if strings.HasPrefix(name, "kiw-") {
					// Map legacy kiw-* classes directly to canonical kui-*
					b.WriteString(".kui-")
					b.WriteString(strings.TrimPrefix(name, "kiw-"))
				} else {
					b.WriteString(".kui-")
					b.WriteString(name)
				}
				i += loc[1]
				continue
			}
		}
		b.WriteByte(sel[i])
		i++
	}
	return b.String()
}
