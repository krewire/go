package ts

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
