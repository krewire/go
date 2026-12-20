package ts

import (
	"strconv"
	"strings"
	"unicode"
)

type tsTokKind uint8

const (
	tokEOF tsTokKind = iota
	tokSpace
	tokComment
	tokIdent
	tokNumber
	tokString
	tokTemplate
	tokRegex
	tokPunct
)

type tsTok struct {
	kind tsTokKind
	raw  string
}

func tokenizeTS(src string) []tsTok {
	var toks []tsTok
	n := len(src)
	i := 0

	canStartRegex := func() bool {
		for j := len(toks) - 1; j >= 0; j-- {
			k := toks[j].kind
			if k == tokSpace || k == tokComment {
				continue
			}
			r := toks[j].raw
			switch k {
			case tokIdent:
				switch r {
				case "return", "throw", "case", "typeof", "void", "delete",
					"await", "yield", "in", "of", "instanceof", "else", "do", "new":
					return true
				default:
					return false
				}
			case tokNumber, tokString, tokTemplate, tokRegex:
				return false
			case tokPunct:
				switch r {
				case ")", "]", "}", "++", "--":
					return false
				default:
					return true
				}
			}
			return true
		}
		return true
	}

	for i < n {
		c := src[i]

		// Whitespace
		if c == ' ' || c == '\t' || c == '\r' || c == '\n' {
			start := i
			for i < n && (src[i] == ' ' || src[i] == '\t' || src[i] == '\r' || src[i] == '\n') {
				i++
			}
			toks = append(toks, tsTok{kind: tokSpace, raw: src[start:i]})
			continue
		}

		// Line comment
		if c == '/' && i+1 < n && src[i+1] == '/' {
			start := i
			i += 2
			for i < n && src[i] != '\n' {
				i++
			}
			toks = append(toks, tsTok{kind: tokComment, raw: src[start:i]})
			continue
		}

		// Block comment
		if c == '/' && i+1 < n && src[i+1] == '*' {
			start := i
			i += 2
			for i+1 < n && !(src[i] == '*' && src[i+1] == '/') {
				i++
			}
			if i+1 < n {
				i += 2
			} else {
				i = n
			}
			toks = append(toks, tsTok{kind: tokComment, raw: src[start:i]})
			continue
		}

		// Regex literal
		if c == '/' && canStartRegex() {
			start := i
			i++
			inClass := false
			for i < n {
				ch := src[i]
				if ch == '\\' && i+1 < n {
					i += 2
					continue
				}
				if ch == '[' {
					inClass = true
				} else if ch == ']' {
					inClass = false
				} else if ch == '/' && !inClass {
					i++
					for i < n && ((src[i] >= 'a' && src[i] <= 'z') || (src[i] >= 'A' && src[i] <= 'Z')) {
						i++
					}
					break
				} else if ch == '\n' {
					break
				}
				i++
			}
			toks = append(toks, tsTok{kind: tokRegex, raw: src[start:i]})
			continue
		}

		// Single / Double quoted strings
		if c == '\'' || c == '"' {
			start := i
			quote := c
			i++
			for i < n {
				ch := src[i]
				if ch == '\\' && i+1 < n {
					i += 2
					continue
				}
				if ch == quote {
					i++
					break
				}
				i++
			}
			toks = append(toks, tsTok{kind: tokString, raw: src[start:i]})
			continue
		}

		// Template literal (tracks ${...} nesting)
		if c == '`' {
			start := i
			i = scanTemplateLiteral(src, i)
			toks = append(toks, tsTok{kind: tokTemplate, raw: src[start:i]})
			continue
		}

		// Identifier or keyword
		if isIdentStart(c) {
			start := i
			i++
			for i < n && isIdentCont(src[i]) {
				i++
			}
			toks = append(toks, tsTok{kind: tokIdent, raw: src[start:i]})
			continue
		}

		// Numeric literal
		if c >= '0' && c <= '9' {
			start := i
			i++
			for i < n && (isIdentCont(src[i]) || src[i] == '.' || ((src[i] == '+' || src[i] == '-') && i > start && (src[i-1] == 'e' || src[i-1] == 'E'))) {
				i++
			}
			toks = append(toks, tsTok{kind: tokNumber, raw: src[start:i]})
			continue
		}

		// Multi-char punctuators
		matched := ""
		for _, op := range []string{"===", "!==", ">>>", "??=", "&&=", "||=", "**=", "<<=", ">>=", "=>", "??", "?.", "...", "++", "--", "==", "!=", "<=", ">=", "&&", "||", "**", "<<", ">>", "+=", "-=", "*=", "/=", "%=", "&=", "|=", "^="} {
			if strings.HasPrefix(src[i:], op) {
				matched = op
				break
			}
		}
		if matched != "" {
			toks = append(toks, tsTok{kind: tokPunct, raw: matched})
			i += len(matched)
			continue
		}

		toks = append(toks, tsTok{kind: tokPunct, raw: src[i : i+1]})
		i++
	}
	return toks
}

func scanTemplateLiteral(src string, start int) int {
	n := len(src)
	i := start + 1
	for i < n {
		ch := src[i]
		if ch == '\\' && i+1 < n {
			i += 2
			continue
		}
		if ch == '`' {
			return i + 1
		}
		if ch == '$' && i+1 < n && src[i+1] == '{' {
			i += 2
			depth := 1
			for i < n && depth > 0 {
				sc := src[i]
				if sc == '\\' && i+1 < n {
					i += 2
					continue
				}
				if sc == '\'' || sc == '"' {
					q := sc
					i++
					for i < n {
						if src[i] == '\\' && i+1 < n {
							i += 2
							continue
						}
						if src[i] == q {
							i++
							break
						}
						i++
					}
					continue
				}
				if sc == '`' {
					i = scanTemplateLiteral(src, i)
					continue
				}
				if sc == '{' {
					depth++
				} else if sc == '}' {
					depth--
				}
				i++
			}
			continue
		}
		i++
	}
	return n
}

func isIdentStart(c byte) bool {
	return (c >= 'a' && c <= 'z') || (c >= 'A' && c <= 'Z') || c == '_' || c == '$' || c >= 0x80 && unicode.IsLetter(rune(c))
}

func isIdentCont(c byte) bool {
	return isIdentStart(c) || (c >= '0' && c <= '9')
}

// Transpile converts a TypeScript source string into browser-executable
// JavaScript without requiring Node.js or external tooling. It preserves
// comments, string/template/regex literals, and control-flow semantics while
// stripping TypeScript type annotations, interfaces, type aliases, ambient
// declarations, type imports/exports, generics, assertions, and enums.
func Transpile(src string) string {
	if strings.TrimSpace(src) == "" {
		return src
	}
	toks := tokenizeTS(src)
	p := &tsParser{toks: toks}
	p.process(0, len(toks), false)

	var out strings.Builder
	out.Grow(len(src))
	for _, t := range p.out {
		out.WriteString(t.raw)
	}
	return strings.TrimRight(out.String(), "\n") + "\n"
}

type tsParser struct {
	toks []tsTok
	out  []tsTok
}

func (p *tsParser) emit(t tsTok) {
	p.out = append(p.out, t)
}

func (p *tsParser) emitRange(from, to int) {
	for i := from; i < to; i++ {
		p.out = append(p.out, p.toks[i])
	}
}

func (p *tsParser) nextNonTrivia(idx, limit int) int {
	for idx < limit {
		k := p.toks[idx].kind
		if k != tokSpace && k != tokComment {
			return idx
		}
		idx++
	}
	return -1
}

func (p *tsParser) prevOutNonTrivia() (int, tsTok) {
	for i := len(p.out) - 1; i >= 0; i-- {
		k := p.out[i].kind
		if k != tokSpace && k != tokComment {
			return i, p.out[i]
		}
	}
	return -1, tsTok{}
}

func (p *tsParser) hasLineBreak(from, to int) bool {
	for i := from; i < to; i++ {
		if strings.ContainsRune(p.toks[i].raw, '\n') {
			return true
		}
	}
	return false
}

func (p *tsParser) matchPair(openIdx, limit int, openChar, closeChar string) int {
	depth := 0
	for i := openIdx; i < limit; i++ {
		if p.toks[i].kind != tokPunct {
			continue
		}
		if p.toks[i].raw == openChar {
			depth++
		} else if p.toks[i].raw == closeChar {
			depth--
			if depth == 0 {
				return i
			}
		}
	}
	return -1
}

// matchGenericClose matches `<...>` allowing balanced `()`, `[]`, `{}` and nested `<...>`
// while rejecting non-type operators such as `;`, `&&`, `||`, `return`.
func (p *tsParser) matchGenericClose(ltIdx, limit int) int {
	if ltIdx < 0 || ltIdx >= limit || p.toks[ltIdx].raw != "<" {
		return -1
	}
	angleDepth := 1
	roundDepth := 0
	squareDepth := 0
	curlyDepth := 0
	for i := ltIdx + 1; i < limit; i++ {
		t := p.toks[i]
		if t.kind == tokSpace || t.kind == tokComment {
			continue
		}
		if t.kind == tokIdent && (t.raw == "return" || t.raw == "if" || t.raw == "for" || t.raw == "while" || t.raw == "switch") {
			return -1
		}
		if t.kind == tokPunct {
			switch t.raw {
			case "(":
				roundDepth++
			case ")":
				if roundDepth == 0 {
					return -1
				}
				roundDepth--
			case "[":
				squareDepth++
			case "]":
				if squareDepth == 0 {
					return -1
				}
				squareDepth--
			case "{":
				curlyDepth++
			case "}":
				if curlyDepth == 0 {
					return -1
				}
				curlyDepth--
			case "<":
				if roundDepth == 0 && squareDepth == 0 && curlyDepth == 0 {
					angleDepth++
				}
			case ">":
				if roundDepth == 0 && squareDepth == 0 && curlyDepth == 0 {
					angleDepth--
					if angleDepth == 0 {
						return i
					}
				}
			case ">>":
				if roundDepth == 0 && squareDepth == 0 && curlyDepth == 0 && angleDepth >= 2 {
					angleDepth -= 2
					if angleDepth == 0 {
						return i
					}
				}
			case ";":
				if curlyDepth == 0 && roundDepth == 0 {
					return -1
				}
			case "&&", "||", "==", "===", "!=", "!==":
				return -1
			}
		}
	}
	return -1
}

// skipTypeExpr starts at the first token of a TypeScript type expression and
// returns the index of the token immediately AFTER the type expression.
func (p *tsParser) skipTypeExpr(start, limit int, stopAtAssign, stopAtPipe, stopAtBrace bool) int {
	i := start
	round := 0
	square := 0
	curly := 0
	angle := 0

	for i < limit {
		t := p.toks[i]
		if t.kind == tokSpace || t.kind == tokComment {
			i++
			continue
		}

		// Newline when all brackets are closed can terminate ASI-terminated type statements.
		if t.kind == tokPunct {
			r := t.raw
			switch r {
			case "(":
				if closeP := p.matchPair(i, limit, "(", ")"); closeP != -1 {
					afterP := p.nextNonTrivia(closeP+1, limit)
					if afterP != -1 && p.toks[afterP].raw == "=>" {
						// Parenthesized function type `(a: T) => U`: skip atomically to after `=>` return type!
						i = afterP + 1
						continue
					}
				}
				round++
				i++
				continue
			case ")":
				if round == 0 && square == 0 && curly == 0 && angle == 0 {
					return i
				}
				if round > 0 {
					round--
				}
				i++
				continue
			case "[":
				square++
				i++
				continue
			case "]":
				if square == 0 && round == 0 && curly == 0 && angle == 0 {
					return i
				}
				if square > 0 {
					square--
				}
				i++
				continue
			case "{":
				if stopAtBrace && round == 0 && square == 0 && curly == 0 && angle == 0 {
					return i
				}
				curly++
				i++
				continue
			case "}":
				if curly == 0 && round == 0 && square == 0 && angle == 0 {
					return i
				}
				if curly > 0 {
					curly--
				}
				i++
				continue
			case "<":
				if round == 0 && square == 0 && curly == 0 {
					if closeIdx := p.matchGenericClose(i, limit); closeIdx != -1 {
						i = closeIdx + 1
						continue
					}
				}
				angle++
				i++
				continue
			case ">":
				if angle > 0 {
					angle--
					i++
					continue
				}
				if round == 0 && square == 0 && curly == 0 {
					return i
				}
				i++
				continue
			case "=>":
				// Arrow in function type `(x: number) => void` vs arrow function `): void => {`.
				if stopAtBrace && round == 0 && square == 0 && curly == 0 && angle == 0 {
					return i
				}
				i++
				continue
			case ",", ";":
				if round == 0 && square == 0 && curly == 0 && angle == 0 {
					return i
				}
				i++
				continue
			case "=":
				if stopAtAssign && round == 0 && square == 0 && curly == 0 && angle == 0 {
					return i
				}
				i++
				continue
			case "|":
				if stopAtPipe && round == 0 && square == 0 && curly == 0 && angle == 0 {
					return i
				}
				i++
				continue
			case "&&", "||", "?":
				if r == "?" && round == 0 && square == 0 && curly == 0 && angle == 0 {
					// `?` inside conditional type `T extends U ? A : B` vs ternary outer?
					// Only in ternary could `?` terminate if not part of extends, keep simple:
				}
				if (r == "&&" || r == "||") && round == 0 && square == 0 && curly == 0 && angle == 0 {
					return i
				}
				i++
				continue
			case ":":
				if round == 0 && square == 0 && curly == 0 && angle == 0 {
					return i
				}
				i++
				continue
			case "+", "-", "*", "/", "%", "===", "!==", "==", "!=", "<=", ">=", ".", "?.":
				if (r == "===" || r == "!==" || r == "==" || r == "!=" || r == "<=" || r == ">=") &&
					round == 0 && square == 0 && curly == 0 && angle == 0 {
					return i
				}
				i++
				continue
			}
		}

		// Keywords that signal end of type expression at top depth
		if t.kind == tokIdent && round == 0 && square == 0 && curly == 0 && angle == 0 {
			switch t.raw {
			case "in", "of", "from", "return", "const", "let", "var", "function", "class",
				"if", "else", "for", "while", "switch", "case", "try", "catch", "finally",
				"throw", "async", "export", "import":
				return i
			}
			// If previous token (non-trivia) on earlier line ended the type cleanly and there's a newline before next ident:
			if i > start && p.hasLineBreak(i-1, i) {
				prev := p.nextNonTriviaBack(i-1, start)
				if prev >= start {
					pr := p.toks[prev].raw
					if pr != "|" && pr != "&" && pr != "." && pr != "=>" {
						return i
					}
				}
			}
		}
		i++
	}
	return i
}

func (p *tsParser) nextNonTriviaBack(idx, floor int) int {
	for idx >= floor {
		k := p.toks[idx].kind
		if k != tokSpace && k != tokComment {
			return idx
		}
		idx--
	}
	return -1
}

// skipStatementEnd scans forward from i until `;` or an ASI newline at bracket depth 0.
func (p *tsParser) skipStatementEnd(start, limit int) int {
	round, square, curly := 0, 0, 0
	for i := start; i < limit; i++ {
		t := p.toks[i]
		if t.kind == tokPunct {
			switch t.raw {
			case "(":
				round++
			case ")":
				if round > 0 {
					round--
				}
			case "[":
				square++
			case "]":
				if square > 0 {
					square--
				}
			case "{":
				curly++
			case "}":
				if curly > 0 {
					curly--
					if curly == 0 && round == 0 && square == 0 {
						// Check if followed by `;` or not `=`/`|`
						nxt := p.nextNonTrivia(i+1, limit)
						if nxt == -1 || p.hasLineBreak(i+1, nxt) || (p.toks[nxt].kind == tokPunct && p.toks[nxt].raw == ";") {
							if nxt != -1 && p.toks[nxt].raw == ";" {
								return nxt + 1
							}
							return i + 1
						}
					}
				}
			case ";":
				if round == 0 && square == 0 && curly == 0 {
					return i + 1
				}
			}
		}
		if t.kind == tokSpace && strings.ContainsRune(t.raw, '\n') && round == 0 && square == 0 && curly == 0 {
			prev := p.nextNonTriviaBack(i-1, start)
			nxt := p.nextNonTrivia(i+1, limit)
			if prev >= start && nxt != -1 {
				pr := p.toks[prev].raw
				nr := p.toks[nxt].raw
				if pr != "=" && pr != "|" && pr != "&" && pr != ":" && nr != "|" && nr != "&" {
					return i
				}
			} else if nxt == -1 {
				return i
			}
		}
	}
	return limit
}

func (p *tsParser) process(start, limit int, inClass bool) {
	ternaryDepth := 0

	for i := start; i < limit; {
		t := p.toks[i]

		// Preserve trivia directly
		if t.kind == tokSpace || t.kind == tokComment {
			p.emit(t)
			i++
			continue
		}

		// Strip `export` if followed by type-only declaration (`export interface`, `export type`, `export declare`)
		if t.kind == tokIdent && t.raw == "export" {
			nxt := p.nextNonTrivia(i+1, limit)
			if nxt != -1 && p.toks[nxt].kind == tokIdent {
				switch p.toks[nxt].raw {
				case "interface":
					brace := p.findTopBrace(nxt+1, limit)
					if brace != -1 {
						if closeB := p.matchPair(brace, limit, "{", "}"); closeB != -1 {
							i = closeB + 1
							continue
						}
					}
				case "type":
					nxt2 := p.nextNonTrivia(nxt+1, limit)
					if nxt2 != -1 && (p.toks[nxt2].raw == "{" || p.toks[nxt2].kind == tokIdent) {
						i = p.skipStatementEnd(nxt2, limit)
						continue
					}
				case "declare":
					i = p.skipDeclare(nxt, limit)
					continue
				}
			}
		}

		// `import ...` handling (`import type ...`, `import { a, type b } from "./x.ts"`)
		if t.kind == tokIdent && t.raw == "import" {
			nxt := p.nextNonTrivia(i+1, limit)
			if nxt != -1 && p.toks[nxt].kind == tokIdent && p.toks[nxt].raw == "type" {
				// Confirm not `import type from ...`? Wait: `import type Foo from ...` or `import type { ... }`
				nxt2 := p.nextNonTrivia(nxt+1, limit)
				if nxt2 != -1 && p.toks[nxt2].raw != "from" {
					i = p.skipStatementEnd(nxt2, limit)
					continue
				}
			}
			// Check if top-level import statement (not dynamic import(`...`) and not import.meta)
			if nxt != -1 && p.toks[nxt].raw != "(" && p.toks[nxt].raw != "." {
				stmtEnd := p.skipStatementEnd(i+1, limit)
				p.emitRewrittenImport(i, stmtEnd)
				i = stmtEnd
				continue
			}
		}

		// Strip top-level `interface ... { ... }`
		if t.kind == tokIdent && t.raw == "interface" {
			prevIdx, prevTok := p.prevOutNonTrivia()
			_ = prevIdx
			if prevTok.raw == "" || prevTok.raw == ";" || prevTok.raw == "}" || p.hasPrevStmtBreak() {
				if brace := p.findTopBrace(i+1, limit); brace != -1 {
					if closeB := p.matchPair(brace, limit, "{", "}"); closeB != -1 {
						i = closeB + 1
						continue
					}
				}
			}
		}

		// Strip `declare ...`
		if t.kind == tokIdent && t.raw == "declare" && (p.hasPrevStmtBreak()) {
			i = p.skipDeclare(i, limit)
			continue
		}

		// Strip top-level `type Foo = ...;`
		if t.kind == tokIdent && t.raw == "type" && p.hasPrevStmtBreak() {
			nxt := p.nextNonTrivia(i+1, limit)
			if nxt != -1 && p.toks[nxt].kind == tokIdent {
				// Check `<...>` or `=`
				after := p.nextNonTrivia(nxt+1, limit)
				if after != -1 && (p.toks[after].raw == "=" || p.toks[after].raw == "<") {
					i = p.skipStatementEnd(i+1, limit)
					continue
				}
			}
		}

		// Transform `[const] enum Name { ... }` -> `const Name = { ... };`
		if t.kind == tokIdent && t.raw == "const" {
			nxt := p.nextNonTrivia(i+1, limit)
			if nxt != -1 && p.toks[nxt].kind == tokIdent && p.toks[nxt].raw == "enum" {
				if consumed, ok := p.emitEnum(nxt, limit); ok {
					i = consumed
					continue
				}
			}
		}
		if t.kind == tokIdent && t.raw == "enum" {
			if consumed, ok := p.emitEnum(i, limit); ok {
				i = consumed
				continue
			}
		}

		// Strip `implements Foo, Bar` on class declarations
		if t.kind == tokIdent && t.raw == "implements" && p.hasOutIdent() {
			brace := p.findTopBrace(i+1, limit)
			if brace != -1 {
				i = brace
				continue
			}
		}

		// Strip TS accessibility/class modifiers (`readonly`, `public`, `private`, `protected`, `override`, `abstract`)
		if t.kind == tokIdent && (t.raw == "readonly" || t.raw == "public" || t.raw == "private" || t.raw == "protected" || t.raw == "override" || t.raw == "abstract") {
			if p.hasPrevStmtBreak() || inClass {
				nxt := p.nextNonTrivia(i+1, limit)
				if nxt != -1 && p.toks[nxt].kind == tokIdent {
					// If `abstract class ...`, drop `abstract` only; if class method/field, drop modifier
					i = nxt
					continue
				}
			}
		}

		// Class body handling
		if t.kind == tokIdent && t.raw == "class" {
			p.emit(t)
			i++
			// Emit name/extends, skip generic `<...>` and `implements ...`, recurse into `{ ... }` with inClass=true
			for i < limit {
				ct := p.toks[i]
				if ct.kind == tokPunct && ct.raw == "<" {
					if cl := p.matchGenericClose(i, limit); cl != -1 {
						i = cl + 1
						continue
					}
				}
				if ct.kind == tokIdent && ct.raw == "implements" {
					if br := p.findTopBrace(i+1, limit); br != -1 {
						i = br
						continue
					}
				}
				if ct.kind == tokPunct && ct.raw == "{" {
					closeB := p.matchPair(i, limit, "{", "}")
					if closeB != -1 {
						p.emit(ct)
						p.process(i+1, closeB, true)
						p.emit(p.toks[closeB])
						i = closeB + 1
						break
					}
				}
				p.emit(ct)
				i++
			}
			continue
		}

		// Variable declaration `const|let|var ident[!?] : Type`
		if t.kind == tokIdent && (t.raw == "const" || t.raw == "let" || t.raw == "var") {
			p.emit(t)
			i++
			i = p.processVarList(i, limit)
			continue
		}

		// Parameter list after `function` or method or arrow `(...)`
		if t.kind == tokPunct && t.raw == "(" {
			closeP := p.matchPair(i, limit, "(", ")")
			if closeP != -1 && p.looksLikeParamList(i, closeP, limit, inClass) {
				p.emit(t)
				p.processParamList(i+1, closeP)
				p.emit(p.toks[closeP])
				i = closeP + 1
				// Optional return type `: RetType` before `{` or `=>`
				nxt := p.nextNonTrivia(i, limit)
				if nxt != -1 && p.toks[nxt].raw == ":" {
					endT := p.skipTypeExpr(nxt+1, limit, false, false, true)
					afterT := p.nextNonTrivia(endT, limit)
					if afterT != -1 && (p.toks[afterT].raw == "{" || p.toks[afterT].raw == "=>") {
						if endT > i && p.toks[endT-1].kind == tokSpace {
							i = endT - 1
						} else {
							i = endT
						}
					}
				}
				continue
			}
		}

		// Generic `<T>` on function/method declarations or call sites `fn<T>(...)`
		if t.kind == tokPunct && t.raw == "<" {
			if closeG := p.matchGenericClose(i, limit); closeG != -1 {
				_, prev := p.prevOutNonTrivia()
				nxt := p.nextNonTrivia(closeG+1, limit)
				isDeclOrCall := (prev.kind == tokIdent || prev.raw == "=" || prev.raw == ":" || prev.raw == "(" || prev.raw == ",") &&
					nxt != -1 && (p.toks[nxt].raw == "(" || p.toks[nxt].raw == "{" || (p.toks[nxt].kind == tokIdent && p.toks[nxt].raw == "extends"))
				// Avoid treating `a < b && c > (d)` as generic unless next after > is `(` preceded by ident call or arrow `(<T>`
				if isDeclOrCall && !(prev.kind == tokNumber || (prev.kind == tokIdent && nxt != -1 && p.toks[nxt].raw == "(" && p.hasSpaceBetween(i-1, closeG) && false)) {
					// Extra guard: if `prev` is ident like `x < y` followed by `(z)`, usually calls don't put space or inside `<...>` wouldn't have binary expression,
					// and for arrow `<T>(x) =>` check `matchPair` after `(` leads to `=>`!
					if p.isCertainGeneric(prev, i, closeG, nxt, limit) {
						i = closeG + 1
						continue
					}
				}
			}
		}

		// Class field / object property? Only strip `: Type` on class fields (`fieldName[!?] : Type`)
		if inClass && t.kind == tokIdent && p.hasPrevStmtBreak() {
			nxt := p.nextNonTrivia(i+1, limit)
			if nxt != -1 && (p.toks[nxt].raw == "?" || p.toks[nxt].raw == "!") {
				nxt2 := p.nextNonTrivia(nxt+1, limit)
				if nxt2 != -1 && p.toks[nxt2].raw == ":" {
					p.emit(t)
					i = p.skipTypeExpr(nxt2+1, limit, true, false, false)
					continue
				}
				if nxt2 != -1 && (p.toks[nxt2].raw == ";" || p.toks[nxt2].raw == "=" || p.hasLineBreak(nxt+1, nxt2)) {
					p.emit(t)
					i = nxt + 1
					continue
				}
			} else if nxt != -1 && p.toks[nxt].raw == ":" {
				p.emit(t)
				i = p.skipTypeExpr(nxt+1, limit, true, false, false)
				continue
			}
		}

		// `expr as Type` / `expr satisfies Type`
		if t.kind == tokIdent && (t.raw == "as" || t.raw == "satisfies") {
			_, prev := p.prevOutNonTrivia()
			if prev.raw != "" && prev.raw != "." && prev.raw != "," && prev.raw != "(" && prev.raw != "{" && prev.raw != ";" && prev.raw != "import" {
				// Make sure it's not inside `import { a as b }` (handled separately)
				nxt := p.nextNonTrivia(i+1, limit)
				if nxt != -1 && !p.hasLineBreak(i+1, nxt) {
					i = p.skipTypeExpr(nxt, limit, true, false, true)
					continue
				}
			}
		}

		// Postfix non-null assertion `!`
		if t.kind == tokPunct && t.raw == "!" {
			_, prev := p.prevOutNonTrivia()
			if prev.kind == tokIdent || prev.kind == tokNumber || prev.kind == tokString || prev.raw == ")" || prev.raw == "]" {
				nxt := p.nextNonTrivia(i+1, limit)
				if nxt == -1 || p.hasLineBreak(i+1, nxt) || isPostfixBangFollower(p.toks[nxt].raw) {
					i++
					continue
				}
			}
		}

		// Track `?` / `:` depth for ternary guard
		if t.kind == tokPunct && t.raw == "?" {
			ternaryDepth++
		} else if t.kind == tokPunct && t.raw == ":" && ternaryDepth > 0 {
			ternaryDepth--
		}

		p.emit(t)
		i++
	}
}

func isPostfixBangFollower(tok string) bool {
	switch tok {
	case ".", "?.", "[", "(", ",", ";", ")", "]", "}", "=", ":", "+", "-", "*", "/", "%", "&&", "||", "??":
		return true
	}
	return false
}

func (p *tsParser) hasSpaceBetween(a, b int) bool {
	for i := a + 1; i < b; i++ {
		if p.toks[i].kind == tokSpace {
			return true
		}
	}
	return false
}

func (p *tsParser) hasOutIdent() bool {
	_, prev := p.prevOutNonTrivia()
	return prev.kind == tokIdent
}

func (p *tsParser) hasPrevStmtBreak() bool {
	idx, prev := p.prevOutNonTrivia()
	if idx == -1 {
		return true
	}
	if prev.raw == ";" || prev.raw == "{" || prev.raw == "}" {
		return true
	}
	// Check if there was a newline after prev in p.out
	for j := idx + 1; j < len(p.out); j++ {
		if strings.ContainsRune(p.out[j].raw, '\n') {
			return true
		}
	}
	return false
}

func (p *tsParser) findTopBrace(start, limit int) int {
	for i := start; i < limit; i++ {
		if p.toks[i].kind == tokPunct {
			if p.toks[i].raw == "{" {
				return i
			}
			if p.toks[i].raw == ";" {
				return -1
			}
		}
	}
	return -1
}

func (p *tsParser) skipDeclare(declIdx, limit int) int {
	nxt := p.nextNonTrivia(declIdx+1, limit)
	if nxt == -1 {
		return limit
	}
	brace := p.findTopBrace(nxt, limit)
	stmtEnd := p.skipStatementEnd(nxt, limit)
	if brace != -1 && brace < stmtEnd {
		if closeB := p.matchPair(brace, limit, "{", "}"); closeB != -1 {
			return closeB + 1
		}
	}
	return stmtEnd
}

func (p *tsParser) emitRewrittenImport(start, limit int) {
	// Collect specifier string if we have `{ a, type b, c }`
	// First check if `{ ... }` exists before `from`
	i := start
	for i < limit {
		t := p.toks[i]
		if t.kind == tokPunct && t.raw == "{" {
			closeB := p.matchPair(i, limit, "{", "}")
			if closeB != -1 {
				// Filter out `type X` and rewrite clean named imports
				p.emitFilteredNamedImports(i, closeB)
				i = closeB + 1
				continue
			}
		}
		if t.kind == tokString {
			// Rewrite .ts / .mts relative imports to .js
			if unq, err := strconv.Unquote(t.raw); err == nil {
				if strings.HasSuffix(unq, ".ts") {
					t.raw = strconv.Quote(strings.TrimSuffix(unq, ".ts") + ".js")
				} else if strings.HasSuffix(unq, ".mts") {
					t.raw = strconv.Quote(strings.TrimSuffix(unq, ".mts") + ".mjs")
				}
			}
		}
		p.emit(t)
		i++
	}
}

func (p *tsParser) emitFilteredNamedImports(openB, closeB int) {
	p.emit(p.toks[openB])
	// Split tokens between openB+1 and closeB on `,`
	segStart := openB + 1
	kept := 0
	for i := openB + 1; i <= closeB; i++ {
		isSep := i == closeB || (p.toks[i].kind == tokPunct && p.toks[i].raw == ",")
		if !isSep {
			continue
		}
		first := p.nextNonTrivia(segStart, i)
		if first != -1 && p.toks[first].kind == tokIdent && p.toks[first].raw == "type" {
			nxt := p.nextNonTrivia(first+1, i)
			if nxt != -1 && p.toks[nxt].kind == tokIdent && p.toks[nxt].raw != "as" {
				segStart = i + 1
				continue
			}
		}
		if first != -1 {
			if kept > 0 {
				p.emit(tsTok{kind: tokPunct, raw: ","})
			}
			p.emitRange(segStart, i)
			kept++
		}
		segStart = i + 1
	}
	p.emit(p.toks[closeB])
}

func (p *tsParser) emitEnum(enumIdx, limit int) (int, bool) {
	nameIdx := p.nextNonTrivia(enumIdx+1, limit)
	if nameIdx == -1 || p.toks[nameIdx].kind != tokIdent {
		return 0, false
	}
	openB := p.nextNonTrivia(nameIdx+1, limit)
	if openB == -1 || p.toks[openB].raw != "{" {
		return 0, false
	}
	closeB := p.matchPair(openB, limit, "{", "}")
	if closeB == -1 {
		return 0, false
	}

	p.emit(tsTok{kind: tokIdent, raw: "const"})
	p.emit(tsTok{kind: tokSpace, raw: " "})
	p.emit(p.toks[nameIdx])
	p.emit(tsTok{kind: tokSpace, raw: " "})
	p.emit(tsTok{kind: tokPunct, raw: "="})
	p.emit(tsTok{kind: tokSpace, raw: " "})
	p.emit(tsTok{kind: tokPunct, raw: "{"})

	nextNum := 0
	segStart := openB + 1
	emitted := 0
	for i := openB + 1; i <= closeB; i++ {
		isSep := i == closeB || (p.toks[i].kind == tokPunct && p.toks[i].raw == ",")
		if !isSep {
			continue
		}
		keyIdx := p.nextNonTrivia(segStart, i)
		if keyIdx == -1 {
			segStart = i + 1
			continue
		}
		if emitted > 0 {
			p.emit(tsTok{kind: tokPunct, raw: ","})
		}
		p.emit(tsTok{kind: tokSpace, raw: " "})
		p.emit(p.toks[keyIdx])
		p.emit(tsTok{kind: tokPunct, raw: ":"})
		p.emit(tsTok{kind: tokSpace, raw: " "})

		eqIdx := p.nextNonTrivia(keyIdx+1, i)
		if eqIdx != -1 && p.toks[eqIdx].raw == "=" {
			valStart := p.nextNonTrivia(eqIdx+1, i)
			if valStart != -1 {
				p.emitRange(valStart, i)
				if p.toks[valStart].kind == tokNumber {
					if v, err := strconv.Atoi(p.toks[valStart].raw); err == nil {
						nextNum = v + 1
					}
				}
			}
		} else {
			p.emit(tsTok{kind: tokNumber, raw: strconv.Itoa(nextNum)})
			nextNum++
		}
		emitted++
		segStart = i + 1
	}
	if emitted > 0 {
		p.emit(tsTok{kind: tokSpace, raw: " "})
	}
	p.emit(tsTok{kind: tokPunct, raw: "}"})
	p.emit(tsTok{kind: tokPunct, raw: ";"})
	return closeB + 1, true
}

func (p *tsParser) processVarList(start, limit int) int {
	i := start
	round, square, curly := 0, 0, 0
	for i < limit {
		t := p.toks[i]
		if t.kind == tokSpace || t.kind == tokComment {
			p.emit(t)
			i++
			continue
		}
		if t.kind == tokPunct {
			switch t.raw {
			case "(":
				round++
			case ")":
				if round > 0 {
					round--
				}
			case "[":
				square++
			case "]":
				if square > 0 {
					square--
				}
			case "{":
				curly++
			case "}":
				if curly > 0 {
					curly--
				}
			case ";":
				if round == 0 && square == 0 && curly == 0 {
					p.emit(t)
					return i + 1
				}
				// Variable declaration `const|let|var ident[!?] : Type`
			case "!", "?":
				if round == 0 && square == 0 && curly == 0 {
					nxt := p.nextNonTrivia(i+1, limit)
					if nxt != -1 && p.toks[nxt].raw == ":" {
						i = p.skipTypeExpr(nxt+1, limit, true, false, false)
						if i > 0 && p.toks[i-1].kind == tokSpace {
							i--
						}
						continue
					}
				}
			case ":":
				if round == 0 && square == 0 && curly == 0 {
					i = p.skipTypeExpr(i+1, limit, true, false, false)
					if i > 0 && p.toks[i-1].kind == tokSpace {
						i--
					}
					continue
				}
			case "=":
				// Right-hand side may itself contain type assertions/functions -> hand back to main process from `=` onward
				if round == 0 && square == 0 && curly == 0 {
					return i
				}
			}
		}
		if t.kind == tokIdent && (t.raw == "in" || t.raw == "of") && round == 0 && square == 0 && curly == 0 {
			return i
		}
		if p.hasSpaceNewlineBreak(i, start) && round == 0 && square == 0 && curly == 0 {
			// New statement
			return i
		}
		p.emit(t)
		i++
	}
	return i
}

func (p *tsParser) hasSpaceNewlineBreak(i, start int) bool {
	if i <= start {
		return false
	}
	if strings.ContainsRune(p.toks[i-1].raw, '\n') {
		prev := p.nextNonTriviaBack(i-1, start)
		if prev >= start && p.toks[prev].raw != "," && p.toks[prev].raw != "=" {
			return true
		}
	}
	return false
}

func (p *tsParser) looksLikeParamList(openP, closeP, limit int, inClass bool) bool {
	// If preceded by `function`, arrow check, or inside class method `foo(...) {` or `foo(...): Ret {`
	nxtAfter := p.nextNonTrivia(closeP+1, limit)
	if nxtAfter != -1 {
		r := p.toks[nxtAfter].raw
		if r == "=>" || r == ":" {
			if r == ":" {
				endT := p.skipTypeExpr(nxtAfter+1, limit, false, false, true)
				afterT := p.nextNonTrivia(endT, limit)
				if afterT != -1 && (p.toks[afterT].raw == "{" || p.toks[afterT].raw == "=>") {
					return true
				}
				return false
			}
			return true
		}
		if r == "{" {
			_, prev := p.prevOutNonTrivia()
			if prev.kind == tokIdent && prev.raw != "if" && prev.raw != "for" && prev.raw != "while" && prev.raw != "switch" && prev.raw != "catch" && prev.raw != "with" {
				return true
			}
			if prev.raw == ")" || prev.raw == ">" || inClass {
				return true
			}
		}
	}
	return false
}

func (p *tsParser) processParamList(start, closeP int) {
	i := start
	round, square, curly := 0, 0, 0
	for i < closeP {
		t := p.toks[i]
		if t.kind == tokSpace || t.kind == tokComment {
			p.emit(t)
			i++
			continue
		}
		if round == 0 && square == 0 && curly == 0 {
			if t.kind == tokIdent && (t.raw == "public" || t.raw == "private" || t.raw == "protected" || t.raw == "readonly") {
				nxt := p.nextNonTrivia(i+1, closeP)
				if nxt != -1 && p.toks[nxt].kind == tokIdent {
					i = nxt
					continue
				}
			}
			if t.kind == tokPunct && t.raw == "?" {
				nxt := p.nextNonTrivia(i+1, closeP)
				if nxt != -1 && (p.toks[nxt].raw == ":" || p.toks[nxt].raw == "," || nxt >= closeP) {
					i++
					continue
				}
			}
			if t.kind == tokPunct && t.raw == ":" {
				i = p.skipTypeExpr(i+1, closeP, true, false, false)
				if i > start && p.toks[i-1].kind == tokSpace {
					i--
				}
				continue
			}
			if t.kind == tokPunct && t.raw == "=" {
				p.emit(t)
				// Default value expression up to `,` at top param depth
				defEnd := p.findParamComma(i+1, closeP)
				p.process(i+1, defEnd, false)
				i = defEnd
				continue
			}
		}
		if t.kind == tokPunct {
			switch t.raw {
			case "(":
				round++
			case ")":
				if round > 0 {
					round--
				}
			case "[":
				square++
			case "]":
				if square > 0 {
					square--
				}
			case "{":
				curly++
			case "}":
				if curly > 0 {
					curly--
				}
			}
		}
		p.emit(t)
		i++
	}
}

func (p *tsParser) findParamComma(start, closeP int) int {
	round, square, curly := 0, 0, 0
	for i := start; i < closeP; i++ {
		t := p.toks[i]
		if t.kind != tokPunct {
			continue
		}
		switch t.raw {
		case "(":
			round++
		case ")":
			if round > 0 {
				round--
			}
		case "[":
			square++
		case "]":
			if square > 0 {
				square--
			}
		case "{":
			curly++
		case "}":
			if curly > 0 {
				curly--
			}
		case ",":
			if round == 0 && square == 0 && curly == 0 {
				return i
			}
		}
	}
	return closeP
}

func (p *tsParser) isCertainGeneric(prev tsTok, ltIdx, closeG, nxt, limit int) bool {
	// Function/method declaration: `function foo<T>(...)`
	if prev.kind == tokIdent && p.toks[nxt].raw == "(" {
		// Check if previous tokens or balanced inner tokens make it a type list:
		// Binary expression `a < b && c > (d)` has `>` followed by `(` only in weird expressions,
		// whereas `new Set<string>()` or `fn<Foo, Bar>()` has NO spaces inside `<string>` or follows `new` / `function` / `.ident`.
		// Reject `a < b` where there is `=`, `return` etc. Already rejected `&&`/`||` inside matchGenericClose.
		// Check if `prev` is lowercase `a < b`? Wait: `fn<string>(x)` vs `x < y` followed by `(a)` doesn't happen in valid JS (`x < y (a)` is SyntaxError in JS!).
		// Because in JS `identifier < expr > (args)` is ONLY valid if `(expr > (args))` which means `<` has NO matching binary semantics with `y` followed by `(` unless it's `x < y > (z)` where `y` is a number and `>` compares `(y) > (z)`!
		// Distinguish `fn<Type>(args)` from `(a < b > (c))` by checking the token before `closeG` or whether inside `<...>` looks like type names (no operators `+`, `-`, `*`, `/`).
		for k := ltIdx + 1; k < closeG; k++ {
			if p.toks[k].kind == tokPunct {
				switch p.toks[k].raw {
				case "+", "-", "*", "/", "%":
					return false
				}
			}
		}
		return true
	}
	// Generic arrow `<T>(...) => ...`
	if p.toks[nxt].raw == "(" {
		if closeP := p.matchPair(nxt, limit, "(", ")"); closeP != -1 {
			afterP := p.nextNonTrivia(closeP+1, limit)
			if afterP != -1 && (p.toks[afterP].raw == "=>" || p.toks[afterP].raw == ":") {
				return true
			}
		}
	}
	// `class Foo<T> {`
	if p.toks[nxt].raw == "{" || (p.toks[nxt].kind == tokIdent && p.toks[nxt].raw == "extends") {
		return true
	}
	return false
}
