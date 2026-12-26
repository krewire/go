package kiw

import (
	"fmt"
	"strings"
)

func desugarOptionalAttrs(src string, loopVars map[string]bool, pad bool) string {
	return optAttrRe.ReplaceAllStringFunc(src, func(match string) string {
		sub := optAttrRe.FindStringSubmatch(match)
		if len(sub) < 4 {
			return match
		}
		return keepLines(match, formatOptionalAttr(sub[1], sub[2], strings.TrimSpace(sub[3]), loopVars, true), pad)
	})
}

func formatOptionalAttr(lead, attr, expr string, loopVars map[string]bool, isFirst bool) string {
	if condPart, truePart, falsePart, ok := splitTernary(expr); ok {
		goCond := desugarInfixExpr(condPart, loopVars)
		tOut := ternaryValueToTemplate(truePart, loopVars)
		kw := "if"
		if !isFirst {
			kw = "else if"
		}
		head := fmt.Sprintf(`{{%s %s}}%s%s="%s"`, kw, goCond, lead, attr, tOut)
		if falsePart == `""` || falsePart == `''` {
			return head + "{{end}}"
		}
		if _, _, _, isNested := splitTernary(falsePart); isNested {
			return head + formatOptionalAttr(lead, attr, falsePart, loopVars, false)
		}
		fOut := ternaryValueToTemplate(falsePart, loopVars)
		return fmt.Sprintf(`%s{{else}}%s%s="%s"{{end}}`, head, lead, attr, fOut)
	}
	goCond := desugarInfixExpr(expr, loopVars)
	if boolAttrs[strings.ToLower(attr)] {
		return fmt.Sprintf("{{if %s}}%s%s{{end}}", goCond, lead, attr)
	}
	goVal := toGoField(expr, loopVars)
	if strings.ContainsAny(expr, " \t=!<>|&") {
		goVal = goCond
	}
	return fmt.Sprintf(`{{if %s}}%s%s="{{%s}}"{{end}}`, goCond, lead, attr, goVal)
}

func splitTernary(expr string) (cond, tBranch, fBranch string, ok bool) {
	var quote byte
	depth := 0
	qIdx, cIdx := -1, -1
	for i := 0; i < len(expr); i++ {
		c := expr[i]
		if quote != 0 {
			if c == quote && (i == 0 || expr[i-1] != '\\') {
				quote = 0
			}
			continue
		}
		switch c {
		case '"', '\'':
			quote = c
		case '(', '{', '[':
			depth++
		case ')', '}', ']':
			if depth > 0 {
				depth--
			}
		case '?':
			if depth == 0 && qIdx == -1 {
				qIdx = i
			}
		case ':':
			if depth == 0 && qIdx != -1 && cIdx == -1 {
				cIdx = i
			}
		}
	}
	if qIdx <= 0 || cIdx <= qIdx+1 {
		return "", "", "", false
	}
	return strings.TrimSpace(expr[:qIdx]), strings.TrimSpace(expr[qIdx+1 : cIdx]), strings.TrimSpace(expr[cIdx+1:]), true
}

func ternaryValueToTemplate(v string, loopVars map[string]bool) string {
	v = strings.TrimSpace(v)
	if nested, ok := desugarTernaryExpr(v, loopVars); ok {
		return nested
	}
	if len(v) >= 2 && ((v[0] == '\'' && v[len(v)-1] == '\'') || (v[0] == '"' && v[len(v)-1] == '"')) {
		return v[1 : len(v)-1]
	}
	if strings.Contains(v, "+") {
		parts := splitPlus(v)
		if len(parts) > 1 {
			var b strings.Builder
			for _, p := range parts {
				b.WriteString(ternaryValueToTemplate(p, loopVars))
			}
			return b.String()
		}
	}
	return "{{" + toGoField(v, loopVars) + "}}"
}

func splitPlus(s string) []string {
	var out []string
	var cur strings.Builder
	var quote byte
	for i := 0; i < len(s); i++ {
		c := s[i]
		if quote != 0 {
			cur.WriteByte(c)
			if c == quote && (i == 0 || s[i-1] != '\\') {
				quote = 0
			}
			continue
		}
		if c == '\'' || c == '"' {
			quote = c
			cur.WriteByte(c)
			continue
		}
		if c == '+' {
			out = append(out, strings.TrimSpace(cur.String()))
			cur.Reset()
			continue
		}
		cur.WriteByte(c)
	}
	if cur.Len() > 0 {
		out = append(out, strings.TrimSpace(cur.String()))
	}
	return out
}

func desugarTernaryExpr(expr string, loopVars map[string]bool) (string, bool) {
	cond, tBranch, fBranch, ok := splitTernary(expr)
	if !ok {
		return "", false
	}
	goCond := desugarInfixExpr(cond, loopVars)
	tOut := ternaryValueToTemplate(tBranch, loopVars)
	fOut := ternaryValueToTemplate(fBranch, loopVars)
	if fOut == "" {
		return fmt.Sprintf("{{if %s}}%s{{end}}", goCond, tOut), true
	}
	return fmt.Sprintf("{{if %s}}%s{{else}}%s{{end}}", goCond, tOut, fOut), true
}

// desugar runs the desugaring passes. With pad set, every replacement keeps
// the line count of the text it replaces (see keepLines).
