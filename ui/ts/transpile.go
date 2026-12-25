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
