package styles

import (
	"fmt"
	"regexp"
	"sort"
	"strconv"
	"strings"
)

var (
	cssClassTokenRe = regexp.MustCompile(`\.([a-zA-Z0-9_-]+)`)
	cssCommentRe    = regexp.MustCompile(`(?s)/\*.*?\*/`)
)

// PurgeCSS strips rules from raw CSS whose class selectors are not referenced in used.
// Rules without any .class selector (e.g. :root, [data-theme="dark"], html, body) and
// @keyframes blocks are always preserved. Nested @media/@supports/@layer blocks are
// purged recursively and dropped when empty.
func PurgeCSS(css string, used map[string]bool) string {
	clean := cssCommentRe.ReplaceAllString(css, "")
	return purgeBlock(clean, used)
}

func purgeBlock(src string, used map[string]bool) string {
	var out strings.Builder
	i := 0
	n := len(src)

	for i < n {
		// Skip leading whitespace
		for i < n && (src[i] == ' ' || src[i] == '\t' || src[i] == '\n' || src[i] == '\r') {
			i++
		}
		if i >= n {
			break
		}

		// Read header up to '{' or ';'
		start := i
		for i < n && src[i] != '{' && src[i] != ';' {
			i++
		}
		if i >= n {
			break
		}
		header := strings.TrimSpace(src[start:i])
		if src[i] == ';' {
			// At-rule statement like @import / @charset / @layer ordering
			if strings.HasPrefix(header, "@") {
				out.WriteString(header)
				out.WriteString(";\n")
			}
			i++
			continue
		}

		// Find matching closing '}'
		i++ // skip '{'
		bodyStart := i
		depth := 1
		for i < n && depth > 0 {
			switch src[i] {
			case '{':
				depth++
			case '}':
				depth--
			}
			i++
		}
		body := src[bodyStart : i-1]

		lowHeader := strings.ToLower(header)
		if strings.HasPrefix(lowHeader, "@keyframes") || strings.HasPrefix(lowHeader, "@font-face") {
			out.WriteString(header)
			out.WriteString(" {\n")
			out.WriteString(strings.TrimSpace(body))
			out.WriteString("\n}\n")
			continue
		}

		if strings.HasPrefix(lowHeader, "@media") || strings.HasPrefix(lowHeader, "@supports") || strings.HasPrefix(lowHeader, "@layer") || strings.HasPrefix(lowHeader, "@container") {
			inner := strings.TrimSpace(purgeBlock(body, used))
			if inner != "" {
				out.WriteString(header)
				out.WriteString(" {\n")
				out.WriteString(inner)
				out.WriteString("\n}\n")
			}
			continue
		}

		// Standard CSS rule
		if selectorIsUsed(header, used) {
			trimmedBody := strings.TrimSpace(body)
			if trimmedBody != "" {
				out.WriteString(header)
				out.WriteString(" { ")
				out.WriteString(trimmedBody)
				out.WriteString(" }\n")
			}
		}
	}

	return out.String()
}

// selectorIsUsed returns true if the selector list has no class tokens at all
// or if any selector in the comma-separated list matches a class in used.
func selectorIsUsed(header string, used map[string]bool) bool {
	if !strings.ContainsRune(header, '.') {
		return true
	}
	matches := cssClassTokenRe.FindAllStringSubmatch(header, -1)
	if len(matches) == 0 {
		return true
	}
	for _, m := range matches {
		name := strings.ToLower(m[1])
		if used[name] {
			return true
		}
		if strings.HasPrefix(name, "kui-") && used[strings.TrimPrefix(name, "kui-")] {
			return true
		}
		if strings.HasPrefix(name, "kui-") && used[strings.TrimPrefix(name, "kui-")] {
			return true
		}
	}
	return false
}

// ResolveJITUtility handles Tailwind-like JIT utilities not covered by static tables:
//   - color opacity modifiers: bg-primary/20, text-fg/60, border-primary/40
//   - universal arbitrary values: grid-cols-[200px_1fr], bg-[#123456], w-[320px], etc.
//   - data-[...]: and aria-expanded: variants
func ResolveJITUtility(cls, prefix string) (*Rule, bool) {
	if cls == "" {
		return nil, false
	}

	media := ""
	dark := false
	pseudo := ""
	attrVariant := ""
	core := cls

	// Strip prefix if present
	if prefix != "" && strings.HasPrefix(core, prefix) {
		core = strings.TrimPrefix(core, prefix)
	}

	// Parse composable variants
	for {
		idx := strings.IndexByte(core, ':')
		if idx <= 0 {
			break
		}
		v := core[:idx]
		rest := core[idx+1:]
		switch {
		case v == "sm":
			media = "min-width: 640px"
		case v == "md":
			media = "min-width: 768px"
		case v == "lg":
			media = "min-width: 1024px"
		case v == "xl":
			media = "min-width: 1280px"
		case v == "2xl":
			media = "min-width: 1536px"
		case v == "dark":
			dark = true
		case v == "hover":
			pseudo = ":hover"
		case v == "focus":
			pseudo = ":focus"
		case v == "active":
			pseudo = ":active"
		case v == "disabled":
			pseudo = ":disabled"
		case strings.HasPrefix(v, "data-[") && strings.HasSuffix(v, "]"):
			attrVariant = "[" + v[len("data-["):len(v)-1] + "]"
		case v == "aria-expanded":
			attrVariant = `[aria-expanded="true"]`
		case v == "aria-selected":
			attrVariant = `[aria-selected="true"]`
		case v == "aria-disabled":
			attrVariant = `[aria-disabled="true"]`
		default:
			return nil, false
		}
		core = rest
	}

	decl := resolveOpacityDecl(core)
	if decl == "" {
		decl = resolveArbitraryDecl(core)
	}
	if decl == "" {
		return nil, false
	}

	sel := "." + escapeJITSelector(cls)
	if attrVariant != "" {
		sel += attrVariant
	}
	if pseudo != "" {
		sel += pseudo
	}
	if dark {
		sel = `[data-theme="dark"] ` + sel
	}

	return &Rule{
		Selector:    sel,
		Declaration: decl,
		Media:       media,
	}, true
}

func resolveOpacityDecl(core string) string {
	slash := strings.LastIndexByte(core, '/')
	if slash <= 0 || slash >= len(core)-1 {
		return ""
	}
	base := core[:slash]
	alphaStr := core[slash+1:]
	alpha, err := strconv.Atoi(alphaStr)
	if err != nil || alpha < 0 || alpha > 100 {
		return ""
	}

	var prop, token string
	switch {
	case strings.HasPrefix(base, "bg-"):
		prop = "background-color"
		token = strings.TrimPrefix(base, "bg-")
	case strings.HasPrefix(base, "text-"):
		prop = "color"
		token = strings.TrimPrefix(base, "text-")
	case strings.HasPrefix(base, "border-"):
		prop = "border-color"
		token = strings.TrimPrefix(base, "border-")
	default:
		return ""
	}

	colorVal := fmt.Sprintf("var(--%s)", token)
	return fmt.Sprintf("%s: color-mix(in srgb, %s %d%%, transparent);", prop, colorVal, alpha)
}

func resolveArbitraryDecl(core string) string {
	open := strings.IndexByte(core, '[')
	if open <= 0 || !strings.HasSuffix(core, "]") {
		return ""
	}
	key := strings.TrimSuffix(core[:open], "-")
	val := strings.ReplaceAll(core[open+1:len(core)-1], "_", " ")
	if val == "" {
		return ""
	}

	switch key {
	case "grid-cols":
		return fmt.Sprintf("grid-template-columns: %s;", val)
	case "grid-rows":
		return fmt.Sprintf("grid-template-rows: %s;", val)
	case "max-w":
		return fmt.Sprintf("max-width: %s;", val)
	case "min-w":
		return fmt.Sprintf("min-width: %s;", val)
	case "max-h":
		return fmt.Sprintf("max-height: %s;", val)
	case "min-h":
		return fmt.Sprintf("min-height: %s;", val)
	case "w":
		return fmt.Sprintf("width: %s;", val)
	case "h":
		return fmt.Sprintf("height: %s;", val)
	case "p":
		return fmt.Sprintf("padding: %s;", val)
	case "px":
		return fmt.Sprintf("padding-inline: %s;", val)
	case "py":
		return fmt.Sprintf("padding-block: %s;", val)
	case "pt":
		return fmt.Sprintf("padding-top: %s;", val)
	case "pr":
		return fmt.Sprintf("padding-right: %s;", val)
	case "pb":
		return fmt.Sprintf("padding-bottom: %s;", val)
	case "pl":
		return fmt.Sprintf("padding-left: %s;", val)
	case "m":
		return fmt.Sprintf("margin: %s;", val)
	case "mx":
		return fmt.Sprintf("margin-inline: %s;", val)
	case "my":
		return fmt.Sprintf("margin-block: %s;", val)
	case "gap":
		return fmt.Sprintf("gap: %s;", val)
	case "rounded":
		return fmt.Sprintf("border-radius: %s;", val)
	case "z":
		return fmt.Sprintf("z-index: %s;", val)
	case "bg":
		return fmt.Sprintf("background-color: %s;", val)
	case "border":
		return fmt.Sprintf("border-color: %s;", val)
	case "text":
		if strings.HasPrefix(val, "#") || strings.HasPrefix(val, "rgb") || strings.HasPrefix(val, "hsl") || strings.HasPrefix(val, "var(") {
			return fmt.Sprintf("color: %s;", val)
		}
		return fmt.Sprintf("font-size: %s;", val)
	default:
		return ""
	}
}

func escapeJITSelector(cls string) string {
	var b strings.Builder
	b.Grow(len(cls) + 8)
	for _, r := range cls {
		switch r {
		case ':', '.', '/', '[', ']', '#', '%', '=', '(', ')':
			b.WriteByte('\\')
		}
		b.WriteRune(r)
	}
	return b.String()
}

// DetectMissingClasses returns a sorted list of candidate classes that do not
// appear in compiledCSS (neither directly nor with CSS-escaped punctuation).
func DetectMissingClasses(classes []string, compiledCSS string) []string {
	seen := make(map[string]bool, len(classes))
	var missing []string
	for _, raw := range classes {
		cls := strings.TrimSpace(raw)
		if cls == "" || seen[cls] || strings.ContainsAny(cls, "{} \t\n") {
			continue
		}
		seen[cls] = true
		esc := escapeJITSelector(cls)
		if strings.Contains(compiledCSS, "."+esc) || strings.Contains(compiledCSS, "."+cls) {
			continue
		}
		if strings.HasPrefix(cls, "kui-") {
			bare := strings.TrimPrefix(cls, "kui-")
			if strings.Contains(compiledCSS, "."+escapeJITSelector(bare)) || strings.Contains(compiledCSS, "."+bare) {
				continue
			}
		}
		missing = append(missing, cls)
	}
	sort.Strings(missing)
	return missing
}
