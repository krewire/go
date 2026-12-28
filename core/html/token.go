package html

import (
	"bytes"
	"io"
	"strings"
)

// TokenType is the type of a Token.
type TokenType uint32

// Token types.
const (
	// ErrorToken means an error occurred during tokenization; Err reports
	// it, and it is io.EOF at the end of the input.
	ErrorToken TokenType = iota
	TextToken
	StartTagToken
	EndTagToken
	SelfClosingTagToken
	CommentToken
	DoctypeToken
)

// A Token is a tokenized piece of markup. Data is unescaped text for text,
// comment and doctype tokens, and the lower-cased tag name for tags.
type Token struct {
	Type TokenType
	Data string
	Attr []Attribute
}

type span struct{ start, end int }

// A Tokenizer returns a stream of HTML Tokens.
type Tokenizer struct {
	buf     []byte
	pos     int
	readErr error
	err     error
	tt      TokenType

	data       span // text, comment or doctype data, or the tag name
	attr       [][2]span
	rawTag     string
	textIsRaw  bool
	nulToFFFD  bool
	allowCDATA bool
}

// NewTokenizer returns a Tokenizer over r. The input is read in full on
// the first call to Next.
func NewTokenizer(r io.Reader) *Tokenizer {
	z := &Tokenizer{}
	z.buf, z.readErr = io.ReadAll(r)
	return z
}

// Err returns the error of the last ErrorToken: io.EOF at the end of input.
func (z *Tokenizer) Err() error {
	if z.tt != ErrorToken {
		return nil
	}
	return z.err
}

// NextIsNotRawText stops the tokenizer from treating the content after the
// start tag just returned as raw text, as a parser does for foreign content.
func (z *Tokenizer) NextIsNotRawText() { z.rawTag = "" }

// AllowCDATA sets whether "<![CDATA[...]]>" sections are text (as inside
// SVG and MathML) rather than bogus comments.
func (z *Tokenizer) AllowCDATA(allow bool) { z.allowCDATA = allow }

func isWS(c byte) bool { return c == ' ' || c == '\n' || c == '\r' || c == '\t' || c == '\f' }

func isLetter(c byte) bool { return c >= 'a' && c <= 'z' || c >= 'A' && c <= 'Z' }

// rawTextTags put the tokenizer into raw-text or RCDATA state.
var rawTextTags = map[string]bool{
	"iframe": true, "noembed": true, "noframes": true, "noscript": true, "plaintext": true,
	"script": true, "style": true, "textarea": true, "title": true, "xmp": true,
}

// Next scans the next token and returns its type.
func (z *Tokenizer) Next() TokenType {
	z.tt = z.next()
	return z.tt
}

func (z *Tokenizer) next() TokenType {
	z.attr = z.attr[:0]
	z.data = span{z.pos, z.pos}
	if z.readErr != nil {
		z.err = z.readErr
		return ErrorToken
	}
	if z.pos >= len(z.buf) {
		z.err = io.EOF
		return ErrorToken
	}
	if z.rawTag != "" {
		tag := z.rawTag
		z.rawTag = ""
		start := z.pos
		if tag == "plaintext" {
			z.pos = len(z.buf)
		} else {
			z.pos = z.findRawEnd(tag)
		}
		if z.pos > start {
			z.data = span{start, z.pos}
			z.textIsRaw = tag != "textarea" && tag != "title"
			z.nulToFFFD = true
			return TextToken
		}
	}
	z.textIsRaw, z.nulToFFFD = false, false
	start := z.pos
	for i := z.pos; i < len(z.buf); i++ {
		if z.buf[i] != '<' || i+1 >= len(z.buf) {
			continue
		}
		c := z.buf[i+1]
		if !isLetter(c) && c != '/' && c != '!' && c != '?' {
			continue
		}
		if i > start {
			z.pos = i
			z.data = span{start, i}
			return TextToken
		}
		z.pos = i + 2
		switch {
		case isLetter(c):
			return z.readStartTag()
		case c == '/':
			if z.pos >= len(z.buf) {
				// "</" at EOF is text.
				z.data = span{start, len(z.buf)}
				z.pos = len(z.buf)
				return TextToken
			}
			switch c2 := z.buf[z.pos]; {
			case c2 == '>':
				z.pos++
				z.data = span{z.pos, z.pos}
				return CommentToken
			case isLetter(c2):
				if !z.readTag(false) {
					return z.eofInTag()
				}
				return EndTagToken
			}
			z.readBogusComment(z.pos)
			return CommentToken
		case c == '!':
			return z.readMarkupDeclaration()
		default: // '?'
			z.readBogusComment(z.pos - 1)
			return CommentToken
		}
	}
	z.pos = len(z.buf)
	z.data = span{start, z.pos}
	return TextToken
}

// Results of matchEndTag.
const (
	endTagMismatch = iota
	endTagMatch
	endTagEOF
)

// matchEndTag checks whether buf[i:] continues "</" with the name tag
// (ASCII case-insensitively) and a delimiter. On a mismatch next is the
// offset of the first byte to reconsume; on a match it is just past the
// delimiter.
func (z *Tokenizer) matchEndTag(i int, tag string) (res, next int) {
	b := z.buf
	for k := 0; k < len(tag); k++ {
		if i+k >= len(b) {
			return endTagEOF, len(b)
		}
		if c := b[i+k]; c != tag[k] && c != tag[k]-('a'-'A') {
			return endTagMismatch, i + k
		}
	}
	j := i + len(tag)
	if j >= len(b) {
		return endTagEOF, len(b)
	}
	switch b[j] {
	case ' ', '\n', '\r', '\t', '\f', '/', '>':
		return endTagMatch, j + 1
	}
	return endTagMismatch, j
}

// findRawEnd returns the offset of the "</tag" that ends a raw-text or
// RCDATA element, or the end of input.
func (z *Tokenizer) findRawEnd(tag string) int {
	if tag == "script" {
		return z.findScriptEnd()
	}
	b := z.buf
	for i := z.pos; i < len(b); {
		if b[i] != '<' || i+1 >= len(b) || b[i+1] != '/' {
			i++
			continue
		}
		switch res, next := z.matchEndTag(i+2, tag); res {
		case endTagMatch:
			return i
		case endTagEOF:
			return len(b)
		default:
			i = next
		}
	}
	return len(b)
}

// findScriptEnd returns the offset of the "</script" that ends script data,
// following the standard's escaped ("<!--") and double-escaped
// ("<!--<script>") states, in which "</script>" may be hidden.
func (z *Tokenizer) findScriptEnd() int {
	const (
		data = iota
		lessThan
		escapeStart
		escapeStartDash
		escaped
		escapedDash
		escapedDashDash
		escapedLessThan
		double
		doubleDash
		doubleDashDash
		doubleLessThan
	)
	b, n := z.buf, len(z.buf)
	st := data
	for i := z.pos; i < n; {
		c := b[i]
		i++
		switch st {
		case data:
			if c == '<' {
				st = lessThan
			}
		case lessThan:
			switch c {
			case '/':
				switch res, next := z.matchEndTag(i, "script"); res {
				case endTagMatch:
					return i - 2
				case endTagEOF:
					return n
				default:
					i, st = next, data
				}
			case '!':
				st = escapeStart
			default:
				i, st = i-1, data
			}
		case escapeStart, escapeStartDash:
			switch {
			case c != '-':
				i, st = i-1, data
			case st == escapeStart:
				st = escapeStartDash
			default:
				st = escapedDashDash
			}
		case escaped, escapedDash, escapedDashDash:
			switch {
			case c == '<':
				st = escapedLessThan
			case c == '-' && st == escaped:
				st = escapedDash
			case c == '-':
				st = escapedDashDash
			case c == '>' && st == escapedDashDash:
				st = data
			default:
				st = escaped
			}
		case escapedLessThan:
			switch {
			case c == '/':
				switch res, next := z.matchEndTag(i, "script"); res {
				case endTagMatch:
					return i - 2
				case endTagEOF:
					return n
				default:
					i, st = next, escaped
				}
			case isLetter(c):
				// "<script" followed by a delimiter starts double escaping.
				i--
				st = escaped
				k := 0
				for ; k < 6; k++ {
					if i+k >= n {
						return n
					}
					if d := b[i+k]; d != "script"[k] && d != "SCRIPT"[k] {
						break
					}
				}
				if k < 6 {
					i += k
					break
				}
				if i += 6; i >= n {
					return n
				}
				switch b[i] {
				case ' ', '\n', '\r', '\t', '\f', '/', '>':
					i, st = i+1, double
				}
			default:
				i, st = i-1, data
			}
		case double, doubleDash, doubleDashDash:
			switch {
			case c == '<':
				st = doubleLessThan
			case c == '-' && st == double:
				st = doubleDash
			case c == '-':
				st = doubleDashDash
			case c == '>' && st == doubleDashDash:
				st = data
			default:
				st = double
			}
		case doubleLessThan:
			if c != '/' {
				i, st = i-1, double
				break
			}
			switch res, next := z.matchEndTag(i, "script"); res {
			case endTagMatch:
				i, st = next, escaped
			case endTagEOF:
				return n
			default:
				i, st = next, double
			}
		}
	}
	return n
}

// readBogusComment reads a comment up to the next ">", starting at from.
func (z *Tokenizer) readBogusComment(from int) {
	i := bytes.IndexByte(z.buf[from:], '>')
	if i < 0 {
		z.data = span{from, len(z.buf)}
		z.pos = len(z.buf)
		return
	}
	z.data = span{from, from + i}
	z.pos = from + i + 1
}

// readMarkupDeclaration reads "<!--...-->", "<!DOCTYPE ...>" or a bogus
// comment; z.pos is just past "<!".
func (z *Tokenizer) readMarkupDeclaration() TokenType {
	rest := z.buf[z.pos:]
	switch {
	case bytes.HasPrefix(rest, []byte("--")):
		z.readComment(z.pos + 2)
		return CommentToken
	case len(rest) >= 7 && strings.EqualFold(string(rest[:7]), "doctype"):
		from := z.pos + 7
		i := bytes.IndexByte(z.buf[from:], '>')
		end := len(z.buf)
		if i >= 0 {
			end = from + i
			z.pos = end + 1
		} else {
			z.pos = end
		}
		for from < end && isWS(z.buf[from]) {
			from++
		}
		z.data = span{from, end}
		return DoctypeToken
	case z.allowCDATA && bytes.HasPrefix(rest, []byte("[CDATA[")):
		from := z.pos + 7
		if i := bytes.Index(z.buf[from:], []byte("]]>")); i >= 0 {
			z.data, z.pos = span{from, from + i}, from+i+3
		} else {
			z.data, z.pos = span{from, len(z.buf)}, len(z.buf)
		}
		z.nulToFFFD = true
		return TextToken
	}
	z.readBogusComment(z.pos)
	return CommentToken
}

// readComment reads a comment whose data starts at from (after "<!--").
func (z *Tokenizer) readComment(from int) {
	b := z.buf
	// "<!-->" and "<!--->" are empty comments.
	if from < len(b) && b[from] == '>' {
		z.data, z.pos = span{from, from}, from+1
		return
	}
	if from+1 < len(b) && b[from] == '-' && b[from+1] == '>' {
		z.data, z.pos = span{from, from}, from+2
		return
	}
	for i := from; i < len(b); i++ {
		if b[i] != '-' || i+2 >= len(b) || b[i+1] != '-' {
			continue
		}
		if b[i+2] == '>' {
			z.data, z.pos = span{from, i}, i+3
			return
		}
		if b[i+2] == '!' && i+3 < len(b) && b[i+3] == '>' {
			z.data, z.pos = span{from, i}, i+4
			return
		}
	}
	// Unterminated: the comment runs to EOF, minus a trailing "--!", "--" or "-".
	end := len(b)
	switch rest := b[from:]; {
	case bytes.HasSuffix(rest, []byte("--!")):
		end -= 3
	case bytes.HasSuffix(rest, []byte("--")):
		end -= 2
	case bytes.HasSuffix(rest, []byte("-")):
		end--
	}
	z.data, z.pos = span{from, end}, len(b)
}

// eofInTag drops a tag cut off by the end of input, as the standard does.
func (z *Tokenizer) eofInTag() TokenType {
	z.attr = z.attr[:0]
	z.pos = len(z.buf)
	z.err = io.EOF
	return ErrorToken
}

// readStartTag reads a start tag; z.pos is just past "<" plus the first
// letter of the name.
func (z *Tokenizer) readStartTag() TokenType {
	z.pos--
	if !z.readTag(true) {
		return z.eofInTag()
	}
	name := strings.ToLower(string(z.buf[z.data.start:z.data.end]))
	if rawTextTags[name] {
		z.rawTag = name
	}
	// "/>" closes the tag unless the "/" belongs to an unquoted value.
	if z.pos >= 2 && z.buf[z.pos-1] == '>' && z.buf[z.pos-2] == '/' {
		if n := len(z.attr); n == 0 || z.pos-2 != z.attr[n-1][1].end-1 {
			return SelfClosingTagToken
		}
	}
	return StartTagToken
}

// readTag reads a tag name and, if saveAttr, its attributes, through ">".
// It reports false when the input ends inside the tag.
func (z *Tokenizer) readTag(saveAttr bool) bool {
	b := z.buf
	start := z.pos
	for z.pos < len(b) && !isWS(b[z.pos]) && b[z.pos] != '/' && b[z.pos] != '>' {
		z.pos++
	}
	z.data = span{start, z.pos}
	z.skipWS()
	for z.pos < len(b) {
		if b[z.pos] == '>' {
			z.pos++
			return true
		}
		key := z.readAttrKey()
		val := z.readAttrVal()
		if saveAttr && key.end > key.start && !z.hasAttr(key) {
			z.attr = append(z.attr, [2]span{key, val})
		}
		z.skipWS()
	}
	return false
}

// hasAttr reports whether the tag already has an attribute named key; the
// standard drops repeated attributes, keeping the first.
func (z *Tokenizer) hasAttr(key span) bool {
	k := z.buf[key.start:key.end]
	for _, a := range z.attr {
		if asciiEqualFold(z.buf[a[0].start:a[0].end], k) {
			return true
		}
	}
	return false
}

func asciiEqualFold(a, b []byte) bool {
	if len(a) != len(b) {
		return false
	}
	for i := range a {
		x, y := a[i], b[i]
		if 'A' <= x && x <= 'Z' {
			x += 'a' - 'A'
		}
		if 'A' <= y && y <= 'Z' {
			y += 'a' - 'A'
		}
		if x != y {
			return false
		}
	}
	return true
}

func (z *Tokenizer) skipWS() {
	for z.pos < len(z.buf) && isWS(z.buf[z.pos]) {
		z.pos++
	}
}

func (z *Tokenizer) readAttrKey() span {
	b := z.buf
	start := z.pos
	for z.pos < len(b) {
		c := b[z.pos]
		if c == '=' && z.pos == start {
			z.pos++ // a leading "=" is part of the name
			continue
		}
		if c == '=' || isWS(c) || c == '/' || c == '>' {
			break
		}
		z.pos++
	}
	return span{start, z.pos} // empty before a stray "/", which readAttrVal skips
}

func (z *Tokenizer) readAttrVal() span {
	b := z.buf
	none := span{z.pos, z.pos} // a valueless attribute ends at its name
	z.skipWS()
	if z.pos >= len(b) {
		return none
	}
	if b[z.pos] != '=' {
		if b[z.pos] == '/' {
			z.pos++
		}
		return none
	}
	z.pos++
	z.skipWS()
	if z.pos >= len(b) {
		return none
	}
	switch q := b[z.pos]; q {
	case '>':
		return none
	case '"', '\'':
		start := z.pos + 1
		i := bytes.IndexByte(b[start:], q)
		if i < 0 {
			z.pos = len(b)
			return span{start, len(b)}
		}
		z.pos = start + i + 1
		return span{start, start + i}
	}
	start := z.pos
	for z.pos < len(b) && !isWS(b[z.pos]) && b[z.pos] != '>' {
		z.pos++
	}
	return span{start, z.pos}
}

// Text returns the unescaped text of a text, comment or doctype token.
func (z *Tokenizer) Text() []byte {
	switch z.tt {
	case TextToken, CommentToken, DoctypeToken:
		s := convertNewlines(string(z.buf[z.data.start:z.data.end]))
		if z.nulToFFFD || z.tt == CommentToken {
			s = replaceNUL(s)
		}
		if !z.textIsRaw {
			s = UnescapeString(s)
		}
		return []byte(s)
	}
	return nil
}

// Token returns the current token.
func (z *Tokenizer) Token() Token {
	t := Token{Type: z.tt}
	switch z.tt {
	case TextToken, CommentToken, DoctypeToken:
		t.Data = string(z.Text())
	case StartTagToken, SelfClosingTagToken, EndTagToken:
		t.Data = strings.ToLower(replaceNUL(string(z.buf[z.data.start:z.data.end])))
		if z.tt != EndTagToken {
			for _, a := range z.attr {
				t.Attr = append(t.Attr, Attribute{
					Key: strings.ToLower(replaceNUL(string(z.buf[a[0].start:a[0].end]))),
					Val: unescapeAttr(convertNewlines(replaceNUL(string(z.buf[a[1].start:a[1].end])))),
				})
			}
		}
	}
	return t
}
