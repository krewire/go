package ts

import (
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
