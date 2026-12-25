package ts

import "strings"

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
