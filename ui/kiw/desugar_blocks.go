package kiw

import (
	"fmt"
	"regexp"
	"strings"
)

func matchingEachClose(src string, from int) int {
	depth := 1
	for i := from; i < len(src); {
		open := eachOpenRe.FindStringIndex(src[i:])
		closeIdx := strings.Index(src[i:], eachClose)
		if closeIdx < 0 {
			return -1
		}
		if open != nil && open[0] < closeIdx {
			depth++
			i += open[1]
			continue
		}
		depth--
		if depth == 0 {
			return i + closeIdx
		}
		i += closeIdx + len(eachClose)
	}
	return -1
}

// desugarLoops translates both <for item, index in={items}>...</for> and
// {#each items as item, index}...{/each} blocks, always choosing whichever
// opener appears first so mixed nested loops preserve inner lexical scopes.
// Unclosed blocks are left untouched so Lint reports them.
func desugarLoops(src string, scope map[string]bool, pad bool, cm *commentMask) string {
	var b strings.Builder
	rest := src
	for {
		eachMatch := eachOpenRe.FindStringSubmatchIndex(rest)
		forMatch := forTagOpenRe.FindStringSubmatchIndex(rest)

		useFor := false
		var m []int
		switch {
		case eachMatch == nil && forMatch == nil:
			b.WriteString(rest)
			return b.String()
		case eachMatch == nil:
			m = forMatch
			useFor = true
		case forMatch == nil:
			m = eachMatch
		case forMatch[0] < eachMatch[0]:
			m = forMatch
			useFor = true
		default:
			m = eachMatch
		}

		var end int
		var closeLen int
		var itemsExpr, itemVar, indexVar string
		if useFor {
			end = matchingForTagClose(rest, m[1])
			closeLen = len(forTagClose)
			itemVar = strings.TrimSpace(rest[m[2]:m[3]])
			if m[4] != -1 && m[5] != -1 {
				indexVar = strings.TrimSpace(rest[m[4]:m[5]])
			}
			itemsExpr = strings.TrimSpace(rest[m[6]:m[7]])
		} else {
			end = matchingEachClose(rest, m[1])
			closeLen = len(eachClose)
			itemsExpr = strings.TrimSpace(rest[m[2]:m[3]])
			itemVar = strings.TrimSpace(rest[m[4]:m[5]])
			if m[6] != -1 && m[7] != -1 {
				indexVar = strings.TrimSpace(rest[m[6]:m[7]])
			}
		}
		if end < 0 {
			b.WriteString(rest[:m[1]])
			rest = rest[m[1]:]
			continue
		}

		inner := make(map[string]bool, len(scope)+2)
		for k, v := range scope {
			inner[k] = v
		}
		inner[itemVar] = true
		if indexVar != "" {
			inner[indexVar] = true
		}

		goItems := toGoField(itemsExpr, scope)
		header := fmt.Sprintf("{{range $%s := %s}}", itemVar, goItems)
		if indexVar != "" {
			header = fmt.Sprintf("{{range $%s, $%s := %s}}", indexVar, itemVar, goItems)
		}
		b.WriteString(rest[:m[0]])
		b.WriteString(keepLines(rest[m[0]:m[1]], header, pad))
		b.WriteString(desugarScoped(rest[m[1]:end], inner, pad, cm))
		b.WriteString("{{end}}")
		rest = rest[end+closeLen:]
	}
}

const forTagClose = "</for>"

func matchingForTagClose(src string, from int) int {
	depth := 1
	for i := from; i < len(src); {
		open := forTagOpenRe.FindStringIndex(src[i:])
		closeIdx := strings.Index(src[i:], forTagClose)
		if closeIdx < 0 {
			return -1
		}
		if open != nil && open[0] < closeIdx {
			depth++
			i += open[1]
			continue
		}
		depth--
		if depth == 0 {
			return i + closeIdx
		}
		i += closeIdx + len(forTagClose)
	}
	return -1
}

// desugarForTags translates <for item in={items}>...</for> and
// <for item, index in={items}>...</for> blocks to Go template range loops.
func desugarForTags(src string, scope map[string]bool, pad bool) string {
	var b strings.Builder
	rest := src
	for {
		m := forTagOpenRe.FindStringSubmatchIndex(rest)
		if m == nil {
			break
		}
		end := matchingForTagClose(rest, m[1])
		if end < 0 {
			break
		}
		itemVar := strings.TrimSpace(rest[m[2]:m[3]])
		indexVar := ""
		if m[4] != -1 && m[5] != -1 {
			indexVar = strings.TrimSpace(rest[m[4]:m[5]])
		}
		itemsExpr := strings.TrimSpace(rest[m[6]:m[7]])

		inner := make(map[string]bool, len(scope)+2)
		for k, v := range scope {
			inner[k] = v
		}
		inner[itemVar] = true
		if indexVar != "" {
			inner[indexVar] = true
		}

		goItems := toGoField(itemsExpr, scope)
		header := fmt.Sprintf("{{range $%s := %s}}", itemVar, goItems)
		if indexVar != "" {
			header = fmt.Sprintf("{{range $%s, $%s := %s}}", indexVar, itemVar, goItems)
		}
		b.WriteString(rest[:m[0]])
		b.WriteString(keepLines(rest[m[0]:m[1]], header, pad))
		b.WriteString(desugar(rest[m[1]:end], inner, pad))
		b.WriteString("{{end}}")
		rest = rest[end+len(forTagClose):]
	}
	b.WriteString(rest)
	return b.String()
}

// keepLines returns repl followed by the newlines it dropped from orig when
// pad is set. Line-preserving desugaring (used only to locate errors) keeps
// every template line at its .kiw source line this way.
func keepLines(orig, repl string, pad bool) string {
	if !pad {
		return repl
	}
	if d := strings.Count(orig, "\n") - strings.Count(repl, "\n"); d > 0 {
		return repl + strings.Repeat("\n", d)
	}
	return repl
}

// desugarConditionals converts tag-style <if={expr}>, <else if={expr}>,
// <else>, </if> and deprecated {#if expr}, {:else if expr}, {:else}, {/if}.
func desugarConditionals(src string, loopVars map[string]bool, pad bool) string {
	res := ifTagRe.ReplaceAllStringFunc(src, func(match string) string {
		sub := ifTagRe.FindStringSubmatch(match)
		if len(sub) < 2 {
			return match
		}
		expr := strings.TrimSpace(sub[1])
		return keepLines(match, fmt.Sprintf("{{if %s}}", desugarInfixExpr(expr, loopVars)), pad)
	})

	res = ifElemTagRe.ReplaceAllStringFunc(res, func(match string) string {
		sub := ifElemTagRe.FindStringSubmatch(match)
		if len(sub) < 2 {
			return match
		}
		expr := strings.TrimSpace(sub[1])
		return keepLines(match, fmt.Sprintf("{{if %s}}", desugarInfixExpr(expr, loopVars)), pad)
	})

	res = elseIfTagRe.ReplaceAllStringFunc(res, func(match string) string {
		sub := elseIfTagRe.FindStringSubmatch(match)
		if len(sub) < 2 {
			return match
		}
		expr := strings.TrimSpace(sub[1])
		return keepLines(match, fmt.Sprintf("{{else if %s}}", desugarInfixExpr(expr, loopVars)), pad)
	})

	res = elseIfElemTagRe.ReplaceAllStringFunc(res, func(match string) string {
		sub := elseIfElemTagRe.FindStringSubmatch(match)
		if len(sub) < 2 {
			return match
		}
		expr := strings.TrimSpace(sub[1])
		return keepLines(match, fmt.Sprintf("{{else if %s}}", desugarInfixExpr(expr, loopVars)), pad)
	})

	res = elseTagRe.ReplaceAllString(res, "{{else}}")
	res = elseElemTagRe.ReplaceAllString(res, "{{else}}")
	res = endIfTagRe.ReplaceAllString(res, "{{end}}")
	res = endIfElemTagRe.ReplaceAllString(res, "{{end}}")
	return res
}

var (
	slotFallbackRe = regexp.MustCompile(`(?s)<slot(?:\s+name=["']([a-zA-Z0-9_-]+)["'])?\s*>(.*?)</slot>`)
	slotEmptyRe    = regexp.MustCompile(`<slot(?:\s+name=["']([a-zA-Z0-9_-]+)["'])?\s*/>`)
	snippetDefRe   = regexp.MustCompile(`(?s)\{#snippet\s+([a-zA-Z0-9_$]+)\s*(?:\(([^)]*)\))?\s*\}([\s\S]*?)\{/snippet\}`)
	renderCallRe   = regexp.MustCompile(`\{@render\s+([a-zA-Z0-9_$]+)\s*(?:\(([^)]*)\))?\s*\}`)
)

// slotFieldName maps a slot name (including kebab-case or snake_case) to its
// Go template field name. Empty or "default" maps to "Body".
func slotFieldName(slotName string) string {
	if slotName == "" || slotName == "default" {
		return "Body"
	}
	if strings.ContainsAny(slotName, "-_") {
		parts := strings.FieldsFunc(slotName, func(r rune) bool { return r == '-' || r == '_' })
		for i := range parts {
			parts[i] = capitalize(parts[i])
		}
		return strings.Join(parts, "")
	}
	return capitalize(slotName)
}

func desugarSlots(src string, pad bool) string {
	res := slotFallbackRe.ReplaceAllStringFunc(src, func(m string) string {
		sub := slotFallbackRe.FindStringSubmatch(m)
		if len(sub) < 3 {
			return m
		}
		targetField := "." + slotFieldName(sub[1])
		fallback := sub[2]

		trimmedFallback := strings.TrimSpace(fallback)
		if trimmedFallback == "" {
			return keepLines(m, fmt.Sprintf("{{%s}}", targetField), pad)
		}
		return keepLines(m, fmt.Sprintf("{{if %s}}{{%s}}{{else}}%s{{end}}", targetField, targetField, fallback), pad)
	})

	res = slotEmptyRe.ReplaceAllStringFunc(res, func(m string) string {
		sub := slotEmptyRe.FindStringSubmatch(m)
		if len(sub) < 2 {
			return m
		}
		targetField := "." + slotFieldName(sub[1])
		return keepLines(m, fmt.Sprintf("{{%s}}", targetField), pad)
	})

	return res
}

func desugarSnippets(src string, loopVars map[string]bool, pad bool, cm *commentMask) string {
	snippetParams := make(map[string][]string)

	res := snippetDefRe.ReplaceAllStringFunc(src, func(m string) string {
		sub := snippetDefRe.FindStringSubmatch(m)
		if len(sub) < 4 {
			return m
		}
		name := sub[1]
		paramsRaw := sub[2]
		body := sub[3]

		var paramList []string
		scope := make(map[string]bool, len(loopVars))
		for k, v := range loopVars {
			scope[k] = v
		}

		if strings.TrimSpace(paramsRaw) != "" {
			for _, p := range strings.Split(paramsRaw, ",") {
				p = strings.TrimSpace(p)
				if p != "" {
					paramList = append(paramList, p)
					scope[p] = true
				}
			}
		}
		snippetParams[name] = paramList

		// Desugar snippet body
		desugaredBody := desugarScoped(body, scope, pad, cm)
		replacement := fmt.Sprintf(`{{define %q}}%s{{end}}`, name, desugaredBody)
		return keepLines(m, replacement, pad)
	})

	res = renderCallRe.ReplaceAllStringFunc(res, func(m string) string {
		sub := renderCallRe.FindStringSubmatch(m)
		if len(sub) < 2 {
			return m
		}
		name := sub[1]
		argsRaw := ""
		if len(sub) > 2 {
			argsRaw = strings.TrimSpace(sub[2])
		}

		if argsRaw == "" {
			return keepLines(m, fmt.Sprintf(`{{template %q .}}`, name), pad)
		}

		params := snippetParams[name]
		args := splitArgs(argsRaw)
		var pairs []string

		for i, arg := range args {
			arg = strings.TrimSpace(arg)
			if arg == "" {
				continue
			}
			key := ""
			val := arg
			if strings.Contains(arg, "=") {
				kv := strings.SplitN(arg, "=", 2)
				key = capitalize(strings.TrimSpace(kv[0]))
				val = strings.TrimSpace(kv[1])
			} else if i < len(params) {
				key = capitalize(params[i])
			} else {
				key = fmt.Sprintf("Arg%d", i)
			}

			// Format val for dict
			if identPathRe.MatchString(val) && val != "true" && val != "false" && !strings.HasPrefix(val, ".") && !strings.HasPrefix(val, "$") && !isNumeric(val) {
				val = toGoField(val, loopVars)
			} else if !strings.HasPrefix(val, `"`) && !strings.HasPrefix(val, `'`) && !isNumeric(val) && val != "true" && val != "false" && !strings.HasPrefix(val, ".") && !strings.HasPrefix(val, "$") {
				val = fmt.Sprintf("%q", val)
			}
			pairs = append(pairs, fmt.Sprintf("%q %s", key, val))
		}

		if len(pairs) == 0 {
			return keepLines(m, fmt.Sprintf(`{{template %q .}}`, name), pad)
		}
		return keepLines(m, fmt.Sprintf(`{{template %q (dict %s)}}`, name, strings.Join(pairs, " ")), pad)
	})

	return res
}

func splitArgs(s string) []string {
	var args []string
	var cur strings.Builder
	depth := 0
	inQuote := rune(0)

	for _, r := range s {
		switch {
		case inQuote != 0:
			if r == inQuote {
				inQuote = 0
			}
			cur.WriteRune(r)
		case r == '"' || r == '\'':
			inQuote = r
			cur.WriteRune(r)
		case r == '(' || r == '{' || r == '[':
			depth++
			cur.WriteRune(r)
		case r == ')' || r == '}' || r == ']':
			if depth > 0 {
				depth--
			}
			cur.WriteRune(r)
		case r == ',' && depth == 0:
			args = append(args, strings.TrimSpace(cur.String()))
			cur.Reset()
		default:
			cur.WriteRune(r)
		}
	}
	if cur.Len() > 0 {
		args = append(args, strings.TrimSpace(cur.String()))
	}
	return args
}

// DesugarTemplate translates modern Svelte-style .kiw 2.0 syntax
// (interpolation, conditionals, loops, class directives, and JSX-like component tags)
// into Go template invocations.
