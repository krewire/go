package kiw

import (
	"fmt"
	"regexp"
	"strings"
	"unicode/utf8"
)

var (
	blockTokRe      = regexp.MustCompile(`\{(#if|#each|#snippet|:else\s+if|:else|/if|/each|/snippet)\b[^}]*\}`)
	tagBlockRe      = regexp.MustCompile(`(?i)<(if|else\s+if|else|for)\b|</(if|for)\s*>`)
	compStartRe     = regexp.MustCompile(`<` + compNamePattern)
	rawBlockRe      = regexp.MustCompile(`(?is)<(style|script)[^>]*>.*?</(?:style|script)>`)
	yamlLineErrR    = regexp.MustCompile(`line (\d+): (.*)`)
	deprecatedTokRe = regexp.MustCompile(`(\{\{-?\s*(?:if|else|range|end)\b|\{#(?:if|each|for)\b|\{:else\b|\{/(?:if|each|for)\b)`)
	htmlTagRe       = regexp.MustCompile(`(?s)<([a-z][a-z0-9-]*)\b((?:"[^"]*"|'[^']*'|\{[^}]*\}|[^'">])*)>`)
	lintAttrRe      = regexp.MustCompile(`(?i)\b([a-z][a-z0-9:-]*)\s*(?:=\s*(?:"([^"]*)"|'([^']*)'|\{[^}]*\}|([^\s>]+)))?`)
)

// LintQuality reports authoring, markup, and accessibility issues in a .kiw
// template: images missing alt text, duplicate static id attributes, and
// <button> elements missing an explicit type.
func LintQuality(file, src string) []Diagnostic {
	var out []Diagnostic
	at := func(off int, msg, hint string) {
		line := strings.Count(src[:off], "\n") + 1
		start := strings.LastIndexByte(src[:off], '\n') + 1
		out = append(out, Diagnostic{File: file, Line: line, Col: utf8.RuneCountInString(src[start:off]) + 1, Message: msg, Hint: hint})
	}

	markup := stripFrontmatterAndRaw(src)
	seenIDs := make(map[string]int)

	for _, loc := range htmlTagRe.FindAllStringSubmatchIndex(markup, -1) {
		tag := strings.ToLower(markup[loc[2]:loc[3]])
		attrsStr := markup[loc[4]:loc[5]]
		attrsOff := loc[4]
		if strings.HasPrefix(markup[loc[0]:loc[0]+2], "</") {
			continue
		}

		hasAttr := make(map[string]bool)
		attrVals := make(map[string]string)
		for _, am := range lintAttrRe.FindAllStringSubmatchIndex(attrsStr, -1) {
			name := strings.ToLower(attrsStr[am[2]:am[3]])
			hasAttr[name] = true
			val := ""
			switch {
			case am[4] >= 0:
				val = attrsStr[am[4]:am[5]]
			case am[6] >= 0:
				val = attrsStr[am[6]:am[7]]
			case am[8] >= 0:
				val = attrsStr[am[8]:am[9]]
			}
			attrVals[name] = val
			if name == "id" && val != "" && !strings.ContainsAny(val, "{}") {
				if prevLine, dup := seenIDs[val]; dup {
					at(attrsOff+am[0], fmt.Sprintf("[KIW-HTML-001] duplicate id %q (first declared at line %d)", val, prevLine),
						"make element ids unique within a template")
				} else {
					seenIDs[val] = strings.Count(src[:attrsOff+am[0]], "\n") + 1
				}
			}
		}

		switch tag {
		case "img":
			if !hasAttr["alt"] {
				at(loc[0], "[KIW-A11Y-001] <img> is missing an alt attribute",
					`add alt="description" or alt="" for decorative images`)
			}
		case "button":
			if !hasAttr["type"] {
				at(loc[0], "[KIW-HTML-002] <button> is missing an explicit type attribute",
					`add type="button", type="submit", or type="reset"`)
			}
		case "a":
			if strings.EqualFold(attrVals["target"], "_blank") {
				rel := strings.ToLower(attrVals["rel"])
				if !strings.Contains(rel, "noopener") && !strings.Contains(rel, "noreferrer") {
					at(loc[0], `[KIW-SEC-001] <a target="_blank"> is missing rel="noopener"`,
						`add rel="noopener noreferrer" to prevent tabnabbing`)
				}
			}
		}
	}
	return out
}

func blankKeepingNewlines(s string) string {
	return strings.Map(func(r rune) rune {
		if r == '\n' {
			return r
		}
		return ' '
	}, s)
}

func stripFrontmatterAndRaw(src string) string {
	markup := src
	if trimmed := strings.TrimLeft(src, "\r\n\t "); strings.HasPrefix(trimmed, "---") {
		lead := len(src) - len(trimmed)
		if end := strings.Index(trimmed[3:], "\n---"); end >= 0 {
			markup = blankKeepingNewlines(src[:lead+3+end]) + trimmed[3+end:]
		}
	}
	markup = rawBlockRe.ReplaceAllStringFunc(markup, blankKeepingNewlines)
	return htmlCommentRe.ReplaceAllStringFunc(markup, blankKeepingNewlines)
}

// LintDeprecations reports legacy .kiw template syntax ({{if}}, {{range}},
// {#if}, {#each}) that is deprecated in favor of tag-style <if={...}>,
// <else if={...}>, <else>, </if> and <for item in={...}>...</for>.
func LintDeprecations(file, src string) []Diagnostic {
	var out []Diagnostic
	markup := stripFrontmatterAndRaw(src)
	for _, loc := range deprecatedTokRe.FindAllStringIndex(markup, -1) {
		tok := markup[loc[0]:loc[1]]
		line := strings.Count(src[:loc[0]], "\n") + 1
		start := strings.LastIndexByte(src[:loc[0]], '\n') + 1
		out = append(out, Diagnostic{
			File:    file,
			Line:    line,
			Col:     utf8.RuneCountInString(src[start:loc[0]]) + 1,
			Message: fmt.Sprintf("deprecated syntax %q", tok),
			Hint:    "use <if={...}>/<else if={...}>/<else>/</if> or <for item in={...}>...</for>",
		})
	}
	return out
}

// Lint reports .kiw mistakes that desugaring cannot recover from, positioned in
// src: invalid YAML frontmatter, control blocks inside component tag
// attributes, and unbalanced {#if}/{#each} blocks. file is used in messages.
func Lint(file, src string) []Diagnostic {
	var out []Diagnostic
	at := func(off int, msg, hint string) {
		line := strings.Count(src[:off], "\n") + 1
		start := strings.LastIndexByte(src[:off], '\n') + 1
		out = append(out, Diagnostic{File: file, Line: line, Col: utf8.RuneCountInString(src[start:off]) + 1, Message: msg, Hint: hint})
	}

	// Frontmatter: ParseKiw ignores invalid YAML, which silently drops page data.
	markup := src
	if trimmed := strings.TrimLeft(src, "\r\n\t "); strings.HasPrefix(trimmed, "---") {
		lead := len(src) - len(trimmed)
		if end := strings.Index(trimmed[3:], "\n---"); end >= 0 {
			var fm map[string]any
			if err := unmarshalYAML([]byte(trimmed[3:3+end]), &fm); err != nil {
				line := 1
				msg := err.Error()
				if m := yamlLineErrR.FindStringSubmatch(msg); m != nil {
					fmt.Sscan(m[1], &line)
					msg = m[2]
				}
				off := lead
				for i := 1; i < line && off < len(src); i++ { // yaml line 1 is the rest of the --- line
					if nl := strings.IndexByte(src[off:], '\n'); nl >= 0 {
						off += nl + 1
					}
				}
				at(off, "invalid frontmatter: "+msg, "frontmatter is YAML between the leading --- lines")
			}
			markup = strings.Repeat(" ", lead+3+end) + trimmed[3+end:]
		}
	}
	// Blank out <style>/<script> content and HTML comments, keeping offsets.
	markup = rawBlockRe.ReplaceAllStringFunc(markup, blankKeepingNewlines)
	markup = htmlCommentRe.ReplaceAllStringFunc(markup, blankKeepingNewlines)

	// Control blocks inside component attributes.
	for _, loc := range compStartRe.FindAllStringIndex(markup, -1) {
		end := tagEnd(markup, loc[1])
		attrs := markup[loc[1]:end]
		if bm := blockTokRe.FindStringIndex(attrs); bm != nil {
			tag := markup[loc[0]+1 : loc[1]]
			at(loc[1]+bm[0], fmt.Sprintf("%s inside an attribute of <%s>: component props cannot contain control blocks", attrs[bm[0]:bm[1]], tag),
				"pass the value as a prop (label={label}) and branch inside the component, or wrap the whole tag in <if={...}>…<else>…</if>")
		}
	}

	// Balanced blocks.
	type open struct {
		kind string
		off  int
	}
	var stack []open
	for _, loc := range blockTokRe.FindAllStringSubmatchIndex(markup, -1) {
		tok := markup[loc[2]:loc[3]]
		switch {
		case tok == "#if" || tok == "#each" || tok == "#snippet":
			stack = append(stack, open{tok[1:], loc[0]})
		case strings.HasPrefix(tok, ":else"):
			isElseIf := tok != ":else"
			if len(stack) == 0 || (isElseIf && stack[len(stack)-1].kind != "if") {
				at(loc[0], fmt.Sprintf("{%s} without an enclosing {#if}", tok), "")
			}
		default: // /if or /each
			want := tok[1:]
			if len(stack) == 0 {
				at(loc[0], fmt.Sprintf("{%s} without a matching {#%s}", tok, want), "")
				continue
			}
			top := stack[len(stack)-1]
			stack = stack[:len(stack)-1]
			if top.kind != want {
				at(loc[0], fmt.Sprintf("{%s} closes {#%s} opened at line %d", tok, top.kind, strings.Count(src[:top.off], "\n")+1),
					fmt.Sprintf("close {#%s} with {/%s} first", top.kind, top.kind))
			}
		}
	}
	for _, o := range stack {
		at(o.off, fmt.Sprintf("{#%s} is never closed", o.kind), fmt.Sprintf("add {/%s}", o.kind))
	}

	// Balanced tag-style <if=...>/<for ...> blocks.
	var tagStack []open
	for _, loc := range tagBlockRe.FindAllStringSubmatchIndex(markup, -1) {
		switch {
		case loc[2] >= 0:
			kw := strings.ToLower(strings.Join(strings.Fields(markup[loc[2]:loc[3]]), " "))
			switch kw {
			case "if", "for":
				tagStack = append(tagStack, open{kw, loc[0]})
			case "else", "else if":
				if len(tagStack) == 0 || tagStack[len(tagStack)-1].kind != "if" {
					at(loc[0], fmt.Sprintf("<%s> without an enclosing <if={...}>", kw), "wrap branches inside <if={...}>...</if>")
				}
			}
		case loc[4] >= 0:
			want := strings.ToLower(markup[loc[4]:loc[5]])
			if len(tagStack) == 0 {
				at(loc[0], fmt.Sprintf("</%s> without a matching <%s>", want, want), "")
				continue
			}
			top := tagStack[len(tagStack)-1]
			tagStack = tagStack[:len(tagStack)-1]
			if top.kind != want {
				at(loc[0], fmt.Sprintf("</%s> closes <%s> opened at line %d", want, top.kind, strings.Count(src[:top.off], "\n")+1),
					fmt.Sprintf("close <%s> with </%s> first", top.kind, top.kind))
			}
		}
	}
	for _, o := range tagStack {
		at(o.off, fmt.Sprintf("<%s> is never closed", o.kind), fmt.Sprintf("add </%s>", o.kind))
	}
	return out
}

// tagEnd returns the offset of the '>' that ends the tag whose attributes start
// at from, skipping quoted values and {…} expressions.
func tagEnd(s string, from int) int {
	var quote byte
	depth := 0
	for i := from; i < len(s); i++ {
		c := s[i]
		switch {
		case quote != 0:
			if c == quote {
				quote = 0
			}
		case c == '"' || c == '\'':
			quote = c
		case c == '{':
			depth++
		case c == '}':
			if depth > 0 {
				depth--
			}
		case c == '>' && depth == 0:
			return i
		}
	}
	return len(s)
}
