package ts

import (
	"strings"
)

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
