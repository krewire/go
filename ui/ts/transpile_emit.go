package ts

import (
	"strconv"
	"strings"
)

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
