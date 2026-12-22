package ssg

import (
	"errors"
	"strings"
)

// The asset pipeline's minifiers are deliberately conservative and built
// only on the standard library: they remove comments and redundant
// whitespace but never rename, reorder or rewrite tokens, so the output
// means exactly what the input meant. Comments that start with "/*!"
// (licence banners) are kept.

var (
	errUnterminatedComment = errors.New("unterminated comment")
	errUnterminatedString  = errors.New("unterminated string")
	errUnterminatedRegexp  = errors.New("unterminated regular expression")
	errUnterminatedTmpl    = errors.New("unterminated template literal")
)

func isSpace(c byte) bool {
	return c == ' ' || c == '\t' || c == '\n' || c == '\r' || c == '\f' || c == '\v'
}

// minifyCSS strips comments, collapses whitespace, drops whitespace around
// "{", "}", ";" and "," and the last ";" of a block. Strings and url()
// arguments are copied verbatim. Spaces around ":", "+", "-", "*", "/", ">"
// and "~" are kept: they are significant in selectors (descendant
// combinators before pseudo-classes) and in calc().
func minifyCSS(src []byte) ([]byte, error) {
	var out []byte
	pendingSpace := false
	n := len(src)
	tight := func(c byte) bool { return c == '{' || c == '}' || c == ';' || c == ',' }
	emit := func(b ...byte) {
		if pendingSpace && len(out) > 0 && !tight(out[len(out)-1]) && !tight(b[0]) {
			out = append(out, ' ')
		}
		pendingSpace = false
		out = append(out, b...)
	}
	for i := 0; i < n; {
		c := src[i]
		switch {
		case c == '/' && i+1 < n && src[i+1] == '*':
			end := strings.Index(string(src[i+2:]), "*/")
			if end < 0 {
				return nil, errUnterminatedComment
			}
			body := src[i : i+2+end+2]
			if len(body) > 4 && body[2] == '!' {
				emit(body...)
			} else {
				pendingSpace = true
			}
			i += len(body)
		case isSpace(c):
			pendingSpace = true
			i++
		case c == '"' || c == '\'':
			j, err := scanQuoted(src, i)
			if err != nil {
				return nil, err
			}
			emit(src[i:j]...)
			i = j
		case c == '}':
			if len(out) > 0 && out[len(out)-1] == ';' {
				out = out[:len(out)-1]
			}
			pendingSpace = false
			out = append(out, '}')
			i++
		case (c == 'u' || c == 'U') && i+4 <= n && strings.EqualFold(string(src[i:i+4]), "url("):
			// Copy url(...) through its closing parenthesis untouched,
			// honouring quotes and escapes inside it.
			j := i + 4
			for j < n && src[j] != ')' {
				switch src[j] {
				case '"', '\'':
					k, err := scanQuoted(src, j)
					if err != nil {
						return nil, err
					}
					j = k
				case '\\':
					j += 2
				default:
					j++
				}
			}
			if j >= n {
				return nil, errors.New("unterminated url()")
			}
			emit(src[i : j+1]...)
			i = j + 1
		default:
			emit(c)
			i++
		}
	}
	return out, nil
}

// scanQuoted returns the index just past the string literal starting at i,
// honouring backslash escapes (including escaped newlines).
func scanQuoted(src []byte, i int) (int, error) {
	q := src[i]
	for j := i + 1; j < len(src); j++ {
		switch src[j] {
		case '\\':
			j++
		case q:
			return j + 1, nil
		case '\n':
			if q != '`' {
				return 0, errUnterminatedString
			}
		}
	}
	if q == '`' {
		return 0, errUnterminatedTmpl
	}
	return 0, errUnterminatedString
}

// jsRegexpAfterWord reports keywords after which "/" starts a regular
// expression rather than a division.
var jsRegexpAfterWord = map[string]bool{
	"return": true, "typeof": true, "instanceof": true, "in": true, "of": true,
	"new": true, "delete": true, "void": true, "throw": true, "case": true,
	"do": true, "else": true, "yield": true, "await": true,
}

func isIdentByte(c byte) bool {
	return c == '_' || c == '$' || c >= 0x80 ||
		(c >= 'a' && c <= 'z') || (c >= 'A' && c <= 'Z') || (c >= '0' && c <= '9')
}

// minifyJS strips comments, trims every line and drops blank lines, and
// collapses runs of spaces and tabs to one space. Line breaks are kept, so
// automatic semicolon insertion is unaffected. Strings, template literals
// (including nested ${} expressions) and regular-expression literals are
// copied verbatim.
func minifyJS(src []byte) ([]byte, error) {
	m := jsMinifier{src: src}
	if err := m.run(0, false); err != nil {
		return nil, err
	}
	return m.finish(), nil
}

type jsMinifier struct {
	src     []byte
	i       int
	out     []byte
	space   bool // a space is pending before the next token
	newline bool // a line break is pending before the next token
	last    byte // last significant output byte (0 at start)
	word    string
	parens  []bool // per open "(": whether if/while/for/with opened it
	ctrlEnd bool   // the last ")" closed an if/while/for/with head
	trim    bool   // drop whitespace before the next token (after "${")
}

func (m *jsMinifier) emit(b []byte) {
	if m.trim {
		m.space, m.newline, m.trim = false, false, false
	}
	switch {
	case m.newline && len(m.out) > 0:
		m.out = append(m.out, '\n')
	case m.space && len(m.out) > 0:
		m.out = append(m.out, ' ')
	}
	m.space, m.newline = false, false
	m.out = append(m.out, b...)
	m.last = b[len(b)-1]
}

func (m *jsMinifier) finish() []byte { return m.out }

// regexpAllowed reports whether a "/" at this point starts a regexp.
func (m *jsMinifier) regexpAllowed() bool {
	switch {
	case m.last == 0:
		return true
	case isIdentByte(m.last):
		return jsRegexpAfterWord[m.word]
	case m.last == ')':
		return m.ctrlEnd // if (x) /re/.test(s)
	case m.last == ']':
		return false
	case m.last == '}':
		return m.newline // a block ended the previous statement
	case len(m.out) >= 2 && (string(m.out[len(m.out)-2:]) == "++" || string(m.out[len(m.out)-2:]) == "--"):
		return false // i++ / 2
	}
	return true
}

// punct emits a single punctuator, tracking parenthesis context.
func (m *jsMinifier) punct(c byte) {
	switch c {
	case '(':
		m.parens = append(m.parens, m.word == "if" || m.word == "while" || m.word == "for" || m.word == "with")
	case ')':
		m.ctrlEnd = false
		if k := len(m.parens); k > 0 {
			m.ctrlEnd = m.parens[k-1]
			m.parens = m.parens[:k-1]
		}
	}
	m.emit([]byte{c})
	m.word = ""
}

// run copies tokens until EOF, or, inside a template substitution
// (inTmpl), until the matching "}".
func (m *jsMinifier) run(depth int, inTmpl bool) error {
	src := m.src
	n := len(src)
	braces := 0
	for m.i < n {
		c := src[m.i]
		switch {
		case c == '\n' || c == '\r':
			m.newline = true
			m.i++
		case isSpace(c):
			m.space = true
			m.i++
		case c == '/' && m.i+1 < n && src[m.i+1] == '/':
			for m.i < n && src[m.i] != '\n' && src[m.i] != '\r' {
				m.i++
			}
		case c == '/' && m.i+1 < n && src[m.i+1] == '*':
			end := strings.Index(string(src[m.i+2:]), "*/")
			if end < 0 {
				return errUnterminatedComment
			}
			body := src[m.i : m.i+2+end+2]
			m.i += len(body)
			if len(body) > 4 && body[2] == '!' {
				m.emit(body)
				m.word = ""
				continue
			}
			if strings.ContainsAny(string(body), "\n\r") {
				m.newline = true
			} else {
				m.space = true
			}
		case c == '"' || c == '\'':
			j, err := scanQuoted(src, m.i)
			if err != nil {
				return err
			}
			m.emit(src[m.i:j])
			m.word = ""
			m.i = j
		case c == '`':
			if err := m.template(depth); err != nil {
				return err
			}
		case c == '/' && m.regexpAllowed():
			j, err := scanRegexp(src, m.i)
			if err != nil {
				return err
			}
			m.emit(src[m.i:j])
			m.word = ""
			m.i = j
		case isIdentByte(c):
			j := m.i
			for j < n && isIdentByte(src[j]) {
				j++
			}
			m.emit(src[m.i:j])
			m.word = string(src[m.i:j])
			m.i = j
		default:
			if inTmpl {
				if c == '{' {
					braces++
				} else if c == '}' {
					if braces == 0 {
						return nil // the caller consumes the closing brace
					}
					braces--
				}
			}
			m.punct(c)
			m.i++
		}
	}
	if inTmpl {
		return errUnterminatedTmpl
	}
	return nil
}

// template copies a template literal starting at m.i, minifying the
// expressions inside its ${} substitutions.
func (m *jsMinifier) template(depth int) error {
	if depth > 64 {
		return errors.New("template literals nested too deeply")
	}
	src := m.src
	start := m.i
	j := m.i + 1
	for j < len(src) {
		switch src[j] {
		case '\\':
			j += 2
			continue
		case '`':
			m.emit(src[start : j+1])
			m.word = ""
			m.i = j + 1
			return nil
		case '$':
			if j+1 < len(src) && src[j+1] == '{' {
				m.emit(src[start : j+2])
				m.i = j + 2
				m.last, m.word, m.trim = '{', "", true
				if err := m.run(depth+1, true); err != nil {
					return err
				}
				// m.i is at the closing brace of the substitution; the
				// literal resumes right after it, with no space inserted.
				m.space, m.newline = false, false
				start = m.i
				j = m.i + 1
				continue
			}
		}
		j++
	}
	return errUnterminatedTmpl
}

// scanRegexp returns the index just past the regexp literal (with flags)
// starting at i.
func scanRegexp(src []byte, i int) (int, error) {
	inClass := false
	for j := i + 1; j < len(src); j++ {
		switch c := src[j]; {
		case c == '\\':
			j++
		case c == '\n' || c == '\r':
			return 0, errUnterminatedRegexp
		case c == '[':
			inClass = true
		case c == ']':
			inClass = false
		case c == '/' && !inClass:
			j++
			for j < len(src) && isIdentByte(src[j]) {
				j++
			}
			return j, nil
		}
	}
	return 0, errUnterminatedRegexp
}
