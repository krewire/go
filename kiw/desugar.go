package kiw

import (
	"fmt"
	"regexp"
	"strings"
	"unicode"
)

var (
	identPathRe       = regexp.MustCompile(`^[a-zA-Z_$][a-zA-Z0-9_$]*(?:\.[a-zA-Z0-9_$]+)*$`)
	funcCallRe        = regexp.MustCompile(`^[a-zA-Z_$][a-zA-Z0-9_$]*(?:\.[a-zA-Z0-9_$]+)*\([\s\S]*\)$`)
	safeExprCharsRe   = regexp.MustCompile(`^[a-zA-Z0-9_$."'()\[\]\s+\-!<>=&|?]+$`)
	forTagOpenRe      = regexp.MustCompile(`<for\s+([a-zA-Z0-9_$]+)(?:\s*,\s*([a-zA-Z0-9_$]+))?\s+in\s*=\s*\{([^}]+)\}\s*>`)
	ifElemTagRe       = regexp.MustCompile(`<if\s*=\s*\{([^}]+)\}\s*>`)
	elseIfElemTagRe   = regexp.MustCompile(`<else\s+if\s*=\s*\{([^}]+)\}\s*>`)
	elseElemTagRe     = regexp.MustCompile(`<else\s*/?>`)
	endIfElemTagRe    = regexp.MustCompile(`</if\s*>`)
	classDirRe        = regexp.MustCompile(`class:([a-zA-Z0-9_-]+)(?:=\{([^}]*)\}|="([^"]*)"|='([^']*)')?`)
	classAttrRe       = regexp.MustCompile(`\bclass=(?:"([^"]*)"|'([^']*)')`)
	tagWithClassDirRe = regexp.MustCompile(`(?s)<([a-zA-Z0-9_-]+)([^>]*?\sclass:[^>]*?)>`)
	punnedPropRe      = regexp.MustCompile(`(?:^|[\s/])\{([a-zA-Z_][a-zA-Z0-9_]*)\}`)
)

func capitalize(s string) string {
	if s == "" {
		return ""
	}
	r := []rune(s)
	r[0] = unicode.ToUpper(r[0])
	return string(r)
}

func toGoField(path string, loopVars map[string]bool) string {
	if path == "" {
		return ""
	}
	if strings.ContainsAny(path, " \t") {
		return path
	}
	parts := strings.Split(path, ".")
	root := parts[0]

	// Preserve explicit $ variables
	if strings.HasPrefix(root, "$") {
		var res []string
		res = append(res, root)
		for _, p := range parts[1:] {
			res = append(res, capitalize(p))
		}
		return strings.Join(res, ".")
	}

	// Loop variable reference (e.g. item -> $item)
	if loopVars != nil && loopVars[root] {
		var res []string
		res = append(res, "$"+root)
		for _, p := range parts[1:] {
			res = append(res, capitalize(p))
		}
		return strings.Join(res, ".")
	}

	// Preserve leading dot if already present
	if strings.HasPrefix(root, ".") {
		var res []string
		res = append(res, root)
		for _, p := range parts[1:] {
			res = append(res, capitalize(p))
		}
		return strings.Join(res, ".")
	}

	// In loop context, outer variables need $. prefix to escape shifting scope
	prefix := "."
	if len(loopVars) > 0 {
		prefix = "$."
	}

	var res []string
	res = append(res, prefix+capitalize(root))
	for _, p := range parts[1:] {
		res = append(res, capitalize(p))
	}
	return strings.Join(res, ".")
}

// desugarInterpolation converts single-brace {var} and {path.field} to Go template {{.Path.Field}}.
func desugarInterpolation(src string, loopVars map[string]bool) string {
	buf := GetBuffer()
	defer PutBuffer(buf)
	n := len(src)
	i := 0

	for i < n {
		// Preserve double-brace {{...}} verbatim
		if i+1 < n && src[i] == '{' && src[i+1] == '{' {
			end := strings.Index(src[i+2:], "}}")
			if end != -1 {
				buf.WriteString(src[i : i+2+end+2])
				i += 2 + end + 2
				continue
			}
		}

		// Check for single brace {expr}
		if src[i] == '{' && (i+1 < n && src[i+1] != '{') {
			closeIdx := -1
			depth := 1
			for j := i + 1; j < n; j++ {
				if src[j] == '{' {
					depth++
				} else if src[j] == '}' {
					depth--
					if depth == 0 {
						closeIdx = j
						break
					}
				}
			}

			if closeIdx != -1 {
				content := src[i+1 : closeIdx]
				trimmed := strings.TrimSpace(content)
				if identPathRe.MatchString(trimmed) && trimmed != "true" && trimmed != "false" && trimmed != "nil" && trimmed != "null" {
					goField := toGoField(trimmed, loopVars)
					buf.WriteString("{{")
					buf.WriteString(goField)
					buf.WriteString("}}")
					i = closeIdx + 1
					continue
				}
				if funcCallRe.MatchString(trimmed) {
					buf.WriteString("{{")
					buf.WriteString(desugarInfixExpr(trimmed, loopVars))
					buf.WriteString("}}")
					i = closeIdx + 1
					continue
				}
				if isSafeInterpExpr(trimmed) {
					buf.WriteString("{{")
					buf.WriteString(desugarInfixExpr(trimmed, loopVars))
					buf.WriteString("}}")
					i = closeIdx + 1
					continue
				}
				if tern, ok := desugarTernaryExpr(trimmed, loopVars); ok {
					buf.WriteString(tern)
					i = closeIdx + 1
					continue
				}
			}
		}

		buf.WriteByte(src[i])
		i++
	}

	return buf.String()
}

func isSafeInterpExpr(s string) bool {
	if s == "" || strings.ContainsAny(s, ":;{}\n\r?") && !strings.Contains(s, "??") {
		return false
	}
	if strings.ContainsAny(s, ":;{}\n\r") {
		return false
	}
	if !safeExprCharsRe.MatchString(s) {
		return false
	}
	if strings.Contains(s, "??") || strings.Contains(s, "||") || strings.Contains(s, "&&") ||
		strings.Contains(s, "==") || strings.Contains(s, "!=") || strings.Contains(s, "<=") ||
		strings.Contains(s, ">=") || strings.Contains(s, "[") || strings.HasPrefix(s, "!") {
		// Exclude ternaries containing single '?' (handled by desugarTernaryExpr)
		cleaned := strings.ReplaceAll(s, "??", "")
		return !strings.Contains(cleaned, "?")
	}
	return false
}

// desugarClassDirectives handles class:name={cond} on HTML tags.
func desugarClassDirectives(src string, loopVars map[string]bool, pad bool) string {
	return tagWithClassDirRe.ReplaceAllStringFunc(src, func(tagMatch string) string {
		sub := tagWithClassDirRe.FindStringSubmatch(tagMatch)
		if len(sub) < 3 {
			return tagMatch
		}
		tagName := sub[1]
		attrContent := sub[2]

		cleanAttr := classDirRe.ReplaceAllString(attrContent, "")
		cleanAttr = strings.TrimRight(cleanAttr, " \t\r\n")

		hasClassAttr := classAttrRe.MatchString(cleanAttr)
		var condClasses []string
		classDirs := classDirRe.FindAllStringSubmatch(attrContent, -1)
		for i, m := range classDirs {
			className := m[1]
			expr := ""
			if len(m) > 2 && m[2] != "" {
				expr = m[2]
			} else if len(m) > 3 && m[3] != "" {
				expr = m[3]
			} else if len(m) > 4 && m[4] != "" {
				expr = m[4]
			}
			expr = strings.TrimSpace(expr)
			if expr == "" {
				expr = className
			}
			goCond := desugarInfixExpr(expr, loopVars)
			space := " "
			if i == 0 && !hasClassAttr {
				space = ""
			}
			condClasses = append(condClasses, fmt.Sprintf("{{if %s}}%s%s{{end}}", goCond, space, className))
		}

		joinedConds := strings.Join(condClasses, "")
		if classMatch := classAttrRe.FindStringSubmatchIndex(cleanAttr); classMatch != nil {
			valStart := classMatch[2]
			valEnd := classMatch[3]
			quote := `"`
			if valStart == -1 {
				valStart = classMatch[4]
				valEnd = classMatch[5]
				quote = `'`
			}
			origVal := cleanAttr[valStart:valEnd]
			newClassVal := fmt.Sprintf(`class=%s%s%s%s`, quote, origVal, joinedConds, quote)
			cleanAttr = cleanAttr[:classMatch[0]] + newClassVal + cleanAttr[classMatch[1]:]
		} else {
			cleanAttr += fmt.Sprintf(` class="%s"`, joinedConds)
		}

		return keepLines(tagMatch, fmt.Sprintf("<%s%s>", tagName, cleanAttr), pad)
	})
}

func DesugarTemplate(src string) (string, error) {
	return DesugarTemplateWithScope(src, nil)
}

// DesugarTemplateWithScope translates .kiw 2.0 syntax within a given variable scope.
func DesugarTemplateWithScope(src string, loopVars map[string]bool) (string, error) {
	return desugar(src, loopVars, false), nil
}

var (
	htmlCommentRe = regexp.MustCompile(`(?s)<!--.*?-->`)
	optAttrRe     = regexp.MustCompile(`([ \t]*)([a-zA-Z0-9_:-]+)\?=\{([^}]*)\}`)
	boolAttrs     = map[string]bool{"disabled": true, "checked": true, "required": true, "readonly": true, "multiple": true, "selected": true, "open": true, "hidden": true, "autofocus": true, "novalidate": true}
)

type commentMask struct {
	prefix string
	items  []string
}

func newCommentMask(src string, pad bool) (string, *commentMask) {
	if !strings.Contains(src, "<!--") {
		return src, nil
	}
	prefix := "__KWCMT_"
	for strings.Contains(src, prefix) {
		prefix += "X"
	}
	cm := &commentMask{prefix: prefix}
	masked := htmlCommentRe.ReplaceAllStringFunc(src, func(match string) string {
		tok := fmt.Sprintf("%s%d__", cm.prefix, len(cm.items))
		cm.items = append(cm.items, match)
		return keepLines(match, tok, pad)
	})
	if len(cm.items) == 0 {
		return src, nil
	}
	return masked, cm
}

func (cm *commentMask) restore(s string) string {
	if cm == nil || len(cm.items) == 0 || !strings.Contains(s, cm.prefix) {
		return s
	}
	out := s
	for i, orig := range cm.items {
		tok := fmt.Sprintf("%s%d__", cm.prefix, i)
		out = strings.ReplaceAll(out, tok, orig)
	}
	return out
}

func desugar(src string, loopVars map[string]bool, pad bool) string {
	masked, cm := newCommentMask(src, pad)
	return cm.restore(desugarScoped(masked, loopVars, pad, cm))
}

func desugarScoped(src string, loopVars map[string]bool, pad bool, cm *commentMask) string {
	// 1. Desugar loops first so every directive, component, and expression inside
	// a loop body executes with its lexical loopVars scope.
	res := desugarLoops(src, loopVars, pad, cm)

	// 2. Desugar class directives on HTML tags: class:active={isActive}
	res = desugarClassDirectives(res, loopVars, pad)

	// 2.5. Desugar optional attributes: id?={id}, disabled?={disabled}
	res = desugarOptionalAttrs(res, loopVars, pad)

	// 3. Desugar conditionals: <if={...}>, <else if={...}>, <else>, </if>
	res = desugarConditionals(res, loopVars, pad)

	// 3.5. Desugar inline snippets and render invocations
	res = desugarSnippets(res, loopVars, pad, cm)

	// 4. Desugar self-closing components: <Navbar ... />
	res = selfClosingCompRe.ReplaceAllStringFunc(res, func(match string) string {
		sm := selfClosingCompRe.FindStringSubmatch(match)
		if len(sm) < 3 {
			return match
		}
		name := sm[1]
		attrStr := sm[2]
		replacement, _ := desugarComponentScoped(name, attrStr, "", match, loopVars, cm)
		return keepLines(match, replacement, pad)
	})

	// 5. Desugar paired components: <Card ...>...</Card>
	res = desugarPairedComponents(res, loopVars, pad, cm)

	// 5.5. Desugar component slot outlets with fallbacks (<slot>, <slot name="xyz">)
	res = desugarSlots(res, pad)

	// 6. Desugar clean expression interpolation: {var} -> {{.Var}}
	return desugarInterpolation(res, loopVars)
}
