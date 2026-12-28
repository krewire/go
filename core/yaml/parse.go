package yaml

import (
	"bytes"
	"fmt"
	"unicode/utf8"
)

// parser is a recursive-descent YAML parser for the block and flow
// subset Krewire reads (see the package documentation). It follows the
// tokenization rules of libyaml, the C library gopkg.in/yaml.v3 ports, so
// that accepted documents produce the same values: where to stop a plain
// scalar, how quoted and block scalars fold, where tabs are allowed, and
// how block indentation opens and closes collections.
type parser struct {
	src       []byte
	pos       int
	line      int // 0-based line of pos
	lineStart int // offset of the first byte of the current line
	flow      int // flow collection depth
	started   bool
	tokenLine int // line where the last token ended, -1 after a block scalar
	err       error
}

// syntaxError aborts parsing; parse recovers it.
type syntaxError struct{ err error }

func newParser(in []byte) (*parser, error) {
	in = bytes.TrimPrefix(in, []byte{0xEF, 0xBB, 0xBF})
	if bytes.IndexByte(in, '\r') >= 0 {
		in = bytes.ReplaceAll(in, []byte("\r\n"), []byte("\n"))
		in = bytes.ReplaceAll(in, []byte("\r"), []byte("\n"))
	}
	line := 1
	for i := 0; i < len(in); {
		r, w := utf8.DecodeRune(in[i:])
		var bad error
		switch {
		case r == utf8.RuneError && w <= 1:
			bad = fmt.Errorf("yaml: line %d: invalid UTF-8 encoding", line)
		case r == '\n':
			line++
		case r == 0x85 || r == 0x2028 || r == 0x2029:
			bad = fmt.Errorf("yaml: line %d: line break character U+%04X is not supported by pkg.krewire.com/go/core/yaml", line, r)
		case !(r == '\t' || r >= 0x20 && r <= 0x7E || r >= 0xA0 && r <= 0xD7FF || r >= 0xE000 && r <= 0xFFFD || r >= 0x10000 && r <= 0x10FFFF):
			bad = fmt.Errorf("yaml: line %d: control characters are not allowed", line)
		}
		if bad != nil {
			return nil, bad
		}
		i += w
	}
	return &parser{src: in}, nil
}

func (p *parser) fail(format string, args ...any) {
	panic(syntaxError{fmt.Errorf("yaml: line %d: %s", p.line+1, fmt.Sprintf(format, args...))})
}

func (p *parser) unsupported(what string) {
	p.fail("%s are not supported by pkg.krewire.com/go/core/yaml", what)
}

// next parses the next document of the stream. It returns nil at the end
// of the stream.
func (p *parser) next() (doc *Node, err error) {
	if p.err != nil {
		return nil, p.err
	}
	defer func() {
		if r := recover(); r != nil {
			se, ok := r.(syntaxError)
			if !ok {
				panic(r)
			}
			doc, err, p.err = nil, se.err, se.err
		}
	}()
	return p.document(), nil
}

// ---- character helpers ----------------------------------------------------

func (p *parser) ch(i int) byte {
	if p.pos+i < len(p.src) {
		return p.src[p.pos+i]
	}
	return 0
}

func (p *parser) eof() bool { return p.pos >= len(p.src) }

// col is the byte column of pos; indentation is made of spaces, so it is
// also the character column wherever indentation is compared.
func (p *parser) col() int { return p.pos - p.lineStart }

func (p *parser) mark() (line, column int) {
	return p.line + 1, utf8.RuneCount(p.src[p.lineStart:p.pos]) + 1
}

// streamMark is mark for something placed at the next token, which at
// the end of the input libyaml puts at the start of a new line.
func (p *parser) streamMark() (line, column int) {
	if p.eof() && p.pos > p.lineStart {
		return p.line + 2, 1
	}
	return p.mark()
}

func isBlank(c byte) bool  { return c == ' ' || c == '\t' }
func isBlankZ(c byte) bool { return c == ' ' || c == '\t' || c == '\n' || c == 0 }

func isFlowIndicator(c byte) bool {
	return c == ',' || c == '[' || c == ']' || c == '{' || c == '}'
}

// advance moves past one character that is not a line break.
func (p *parser) advance() {
	_, w := utf8.DecodeRune(p.src[p.pos:])
	p.pos += w
}

func (p *parser) newline() {
	p.pos++
	p.line++
	p.lineStart = p.pos
}

func (p *parser) atDocMarker() bool {
	if p.col() != 0 {
		return false
	}
	if p.pos+3 > len(p.src) {
		return false
	}
	s := p.src[p.pos : p.pos+3]
	return (string(s) == "---" || string(s) == "...") && isBlankZ(p.ch(3))
}

// skipToToken skips spaces, comments and line breaks. tabOK tells whether
// a tab may separate tokens on the current line; like libyaml, a tab is
// never allowed at the start of a line or right after a block indicator
// in block context.
func (p *parser) skipToToken(tabOK bool) {
	for !p.eof() {
		switch c := p.ch(0); {
		case c == ' ':
			p.pos++
		case c == '\t':
			if !tabOK && p.flow == 0 {
				p.fail("found character that cannot start any token")
			}
			p.pos++
		case c == '#':
			for !p.eof() && p.ch(0) != '\n' {
				p.pos++
			}
		case c == '\n':
			p.newline()
			tabOK = p.flow > 0
		default:
			return
		}
	}
}

// skipLineRest skips blanks and a comment after a node in block context.
func (p *parser) skipLineRest() {
	for isBlank(p.ch(0)) {
		p.pos++
	}
	if p.ch(0) == '#' {
		for !p.eof() && p.ch(0) != '\n' {
			p.pos++
		}
	}
}

// endNode checks that nothing but blanks or a comment follows a node on
// its line, reporting msg otherwise.
func (p *parser) endNode(msg string) {
	p.skipLineRest()
	if !p.eof() && p.ch(0) != '\n' {
		p.fail("%s", msg)
	}
}

// ---- documents --------------------------------------------------------------

func (p *parser) document() *Node {
	for {
		p.skipToToken(false)
		if p.eof() {
			return nil
		}
		if p.col() == 0 && p.ch(0) == '%' {
			p.unsupported("directives")
		}
		if p.atDocMarker() && p.ch(0) == '.' {
			if !p.started {
				// libyaml skips extra "..." only after a document.
				p.fail("did not find expected node content")
			}
			p.pos += 3
			p.endNode("did not find expected <document start>")
			continue
		}
		break
	}
	line, column := p.mark()
	doc := &Node{Kind: DocumentNode, Line: line, Column: column}
	explicit := p.atDocMarker()
	if !explicit && p.started {
		p.fail("did not find expected <document start>")
	}
	p.started = true
	var root *Node
	if explicit {
		p.pos += 3
		p.tokenLine = p.line
		p.skipLineRest()
		if !p.eof() && p.ch(0) != '\n' {
			// Content on the "---" line cannot be a block mapping key.
			root = p.inlineNode(-1, true)
		}
	}
	if root == nil {
		p.skipToToken(false)
		if p.eof() || p.atDocMarker() {
			l, c := p.streamMark()
			root = &Node{Kind: ScalarNode, Tag: nullTag, Line: l, Column: c}
		} else {
			root = p.blockNode(-1)
		}
	}
	doc.Content = []*Node{root}
	p.skipToToken(true)
	// Other content ends the document implicitly and, like "... x", is
	// only an error when the next document is read; Unmarshal, which reads
	// one document, accepts it.
	p.lookahead()
	if p.atDocMarker() && p.ch(0) == '.' {
		p.pos += 3
	}
	return doc
}

// lookahead reports the scanner errors libyaml hits while it reads ahead
// to finish a document. gopkg.in/yaml.v3 keeps two tokens of lookahead past
// the one the parser peeks (more while that one may be a simple key), so
// the three tokens after the document are scanned. pos, at the first of
// them, is not moved.
func (p *parser) lookahead() {
	pos, line, lineStart := p.pos, p.line, p.lineStart
	defer func() { p.pos, p.line, p.lineStart = pos, line, lineStart }()
	allowed := p.line != p.tokenLine // simple keys are allowed on a new line
	indents := []int{-1}
	count := 0
	// A scalar where simple keys are allowed may be a key until the line
	// ends; when it is the first token, reading goes on until that is known.
	key, headKey, keyLine, keyCol := false, false, 0, 0
	for count < 3 || headKey {
		if count > 0 {
			for {
				c := p.ch(0)
				if c == ' ' || c == '\t' && !allowed {
					p.pos++
				} else if c == '#' {
					p.skipLineRest()
				} else if c == '\n' {
					p.newline()
					allowed = true
				} else {
					break
				}
			}
		}
		if key && p.line != keyLine {
			key, headKey = false, false
			if count >= 3 {
				return
			}
		}
		if p.eof() {
			return
		}
		col := p.col()
		for indents[len(indents)-1] > col && !p.atDocMarker() {
			indents = indents[:len(indents)-1]
			count++ // BLOCK-END
		}
		roll := func() {
			if indents[len(indents)-1] < col {
				indents = append(indents, col)
				count++ // BLOCK-SEQUENCE-START or BLOCK-MAPPING-START
			}
		}
		ch, next := p.ch(0), p.ch(1)
		switch {
		case ch == '\t':
			p.fail("found character that cannot start any token")
		case p.atDocMarker():
			indents = indents[:1]
			p.pos += 3
			allowed = false
		case ch == '%' && col == 0:
			p.scanToken(true)
			for !p.eof() && p.ch(0) != '\n' {
				p.pos++
			}
			allowed = false
		case (ch == '-' || ch == '?' || ch == ':') && isBlankZ(next):
			if ch == ':' && key {
				// KEY, and the mapping start if needed, go in front of
				// the scalar.
				key, headKey = false, false
				if indents[len(indents)-1] < keyCol {
					indents = append(indents, keyCol)
					count++
				}
				count += 2
				p.pos++
				allowed = false
				continue
			}
			if !allowed {
				p.scanToken(false) // fails with libyaml's message
			}
			roll()
			p.pos++
			allowed = true
		case ch == '[' || ch == '{':
			count++
			return // flow content is not simulated
		case ch == ']' || ch == '}' || ch == ',':
			p.pos++
			allowed = ch == ','
		case ch == '|' || ch == '>':
			p.blockHeader()
			return // its content is not simulated
		case ch == '!' || ch == '&' || ch == '*':
			return // rejected when the document is read
		case ch == '"' || ch == '\'' || p.scanToken(allowed) == 0:
			if allowed {
				key, headKey, keyLine, keyCol = true, count == 0, p.line, col
			}
			if ch == '"' || ch == '\'' {
				p.quoted()
				allowed = false
			} else {
				p.plain(indents[len(indents)-1])
				allowed = p.line != p.tokenLine // it ate a line break
			}
		default:
			return
		}
		count++
	}
}

// scanToken fails like the libyaml scanner on a token at pos that cannot
// start there. Simple keys, and so "-", "?" and ":" indicators, are
// allowed only on a new line (newLine), not after "---" or another token
// on the same line. It returns the first byte of a quoted scalar, 0 for a
// plain scalar and 1 for anything else.
func (p *parser) scanToken(newLine bool) byte {
	ch, next := p.ch(0), p.ch(1)
	switch {
	case p.eof():
		return 1
	case ch == '@' || ch == '`' || ch == '%' && p.col() != 0:
		p.fail("found character that cannot start any token")
	case ch == '%':
		end := p.pos + 1
		for end < len(p.src) && (isAlnum(p.src[end]) || p.src[end] == '-' || p.src[end] == '_') {
			end++
		}
		switch name := string(p.src[p.pos+1 : end]); {
		case name == "":
			p.fail("could not find expected directive name")
		case name != "YAML" && name != "TAG":
			p.fail("found unknown directive name")
		}
		return 1
	case ch == '"' || ch == '\'':
		return ch
	case newLine && (ch == '-' || ch == '?' || ch == ':') && isBlankZ(next):
		return 1
	case ch == '-' && isBlankZ(next):
		p.fail("block sequence entries are not allowed in this context")
	case ch == ':' && isBlankZ(next):
		p.fail("mapping values are not allowed in this context")
	case ch == '?' && isBlankZ(next):
		p.fail("mapping keys are not allowed in this context")
	case ch == '[' || ch == '{' || ch == ']' || ch == '}' || ch == ',' || ch == '|' || ch == '>' ||
		ch == '!' || ch == '&' || ch == '*' || ch == '#' || ch == '%':
		return 1
	}
	return 0
}

// ---- block context ----------------------------------------------------------

// blockNode parses the node that starts at pos, where parent is the
// indentation of the enclosing block collection (-1 at the root). A block
// mapping or sequence found here is indented at the current column.
func (p *parser) blockNode(parent int) *Node {
	c := p.col()
	switch ch := p.ch(0); {
	case ch == '-' && isBlankZ(p.ch(1)):
		return p.blockSequence(c, false)
	case ch == '[' || ch == '{':
		n := p.flowCollection()
		p.skipLineRest()
		if p.ch(0) == ':' {
			p.unsupported("flow collections used as mapping keys")
		}
		if parent != -1 {
			p.endNode("did not find expected key")
		}
		return n // at the root, content after it is read by lookahead
	case ch == '"' || ch == '\'':
		startLine := p.line
		n := p.quoted()
		if p.keyFollows() {
			if p.line != startLine {
				p.fail("could not find expected ':'")
			}
			return p.blockMapping(c, n)
		}
		return n
	case ch == '|' || ch == '>':
		return p.blockScalar(parent)
	case ch == '?' && isBlankZ(p.ch(1)):
		return p.blockMapping(c, nil)
	}
	p.checkNodeStart(false)
	startLine := p.line
	n, colon := p.plain(parent)
	if colon {
		if p.line != startLine {
			if parent == -1 && p.lineIsBlankBefore() {
				// libyaml drops the stale key and reads ": ..." as the
				// start of content after the document.
				return n
			}
			p.fail("could not find expected ':'")
		}
		return p.blockMapping(c, n)
	}
	return n
}

// lineIsBlankBefore reports whether only blanks precede pos on its line.
func (p *parser) lineIsBlankBefore() bool {
	for i := p.lineStart; i < p.pos; i++ {
		if !isBlank(p.src[i]) {
			return false
		}
	}
	return true
}

// checkNodeStart rejects characters that cannot start a node at pos.
func (p *parser) checkNodeStart(flow bool) {
	ch, next := p.ch(0), p.ch(1)
	switch {
	case ch == '&':
		p.unsupported("anchors")
	case ch == '*':
		p.unsupported("aliases")
	case ch == '!':
		p.unsupported("tags")
	case ch == '?' && flow:
		p.unsupported("explicit keys (?) in flow collections")
	case ch == '?' && isBlankZ(next):
		p.fail("mapping keys are not allowed in this context")
	case ch == ':' && (flow || isBlankZ(next)):
		p.unsupported("empty mapping keys")
	case ch == '-' && isBlankZ(next):
		p.fail("block sequence entries are not allowed in this context")
	case ch == ',' || ch == '[' || ch == ']' || ch == '{' || ch == '}':
		p.fail("did not find expected node content")
	case ch == '#' || ch == '|' || ch == '>' || ch == '\'' || ch == '"' || ch == '%' || ch == '@' || ch == '`':
		p.fail("found character that cannot start any token")
	}
}

// keyFollows reports, after a single-line scalar, whether a ':' mapping
// value indicator follows on the same line; it consumes the blanks before
// the ':' but not the ':' itself.
func (p *parser) keyFollows() bool {
	save := p.pos
	for isBlank(p.ch(0)) {
		p.pos++
	}
	if p.ch(0) == ':' && isBlankZ(p.ch(1)) {
		return true
	}
	p.pos = save
	return false
}

// blockMapping parses a block mapping indented at column c. Either its
// first key has been read and pos is at that key's ':', or key is nil and
// pos is at a '?' explicit key indicator.
func (p *parser) blockMapping(c int, key *Node) *Node {
	line, column := p.mark()
	if key != nil {
		line, column = key.Line, key.Column
	}
	m := &Node{Kind: MappingNode, Tag: mapTag, Line: line, Column: column}
	for {
		if key == nil {
			k, v := p.explicitEntry(c)
			m.Content = append(m.Content, k, v)
		} else {
			p.pos++ // ':'
			m.Content = append(m.Content, key, p.mappingValue(c))
		}
		p.skipToToken(true)
		if p.eof() || p.atDocMarker() || p.col() < c {
			return m
		}
		if p.col() > c {
			p.fail("did not find expected key")
		}
		key = p.mappingKey()
	}
}

// explicitEntry parses a "? key" entry, optionally followed by ": value"
// at the same indentation; pos is at the '?'. Both nodes are read like
// block sequence items, so they may be compact collections. Marshal writes
// this form for keys that are long or span lines.
func (p *parser) explicitEntry(c int) (key, value *Node) {
	p.pos++ // '?'
	afterIndicator := [3]int{p.pos, p.line, p.lineStart}
	key = p.sequenceItem(c)
	end := [3]int{p.pos, p.line, p.lineStart}
	p.skipToToken(true)
	if !p.eof() && !p.atDocMarker() && p.col() == c && p.ch(0) == ':' && isBlankZ(p.ch(1)) {
		p.pos++
		return key, p.sequenceItem(c)
	}
	// libyaml puts a missing value at the next entry's key or, when the
	// mapping ends, where its scanner stopped after the key: past the rest
	// of the line of an empty key, past the blanks and line breaks after a
	// plain key.
	line, column := p.mark()
	if p.eof() || p.atDocMarker() || p.col() < c {
		next := [3]int{p.pos, p.line, p.lineStart}
		switch {
		case key.Kind == ScalarNode && key.Value == "" && key.Tag == nullTag:
			p.pos, p.line, p.lineStart = afterIndicator[0], afterIndicator[1], afterIndicator[2]
			p.skipLineRest()
		case key.Kind == ScalarNode && key.Style == 0:
			p.pos, p.line, p.lineStart = end[0], end[1], end[2]
			for isBlank(p.ch(0)) || p.ch(0) == '\n' {
				if p.ch(0) == '\n' {
					p.newline()
				} else {
					p.pos++
				}
			}
		default:
			p.pos, p.line, p.lineStart = end[0], end[1], end[2]
		}
		line, column = p.streamMark()
		p.pos, p.line, p.lineStart = next[0], next[1], next[2]
	}
	return key, &Node{Kind: ScalarNode, Tag: nullTag, Line: line, Column: column}
}

// mappingKey parses a key at the start of a mapping line. It returns nil
// at a '?' explicit key indicator.
func (p *parser) mappingKey() *Node {
	ch := p.ch(0)
	if ch == '?' && isBlankZ(p.ch(1)) {
		return nil
	}
	if ch == '-' && isBlankZ(p.ch(1)) || ch == '|' || ch == '>' {
		p.fail("did not find expected key")
	}
	if ch == '[' || ch == '{' {
		p.unsupported("flow collections used as mapping keys")
	}
	var key *Node
	startLine := p.line
	if ch == '"' || ch == '\'' {
		key = p.quoted()
		if !p.keyFollows() {
			p.fail("could not find expected ':'")
		}
	} else {
		p.checkNodeStart(false)
		var colon bool
		key, colon = p.plain(-2)
		if !colon {
			p.fail("could not find expected ':'")
		}
	}
	if p.line != startLine {
		p.fail("could not find expected ':'")
	}
	return key
}

// mappingValue parses the value after a mapping key's ':'.
func (p *parser) mappingValue(c int) *Node {
	p.tokenLine = p.line
	line, column := p.mark() // an empty value sits right after the ':'
	for isBlank(p.ch(0)) {   // libyaml allows tabs after ':', not after '-'
		p.pos++
	}
	if p.eof() || p.ch(0) == '\n' || p.ch(0) == '#' {
		p.skipToToken(false)
		switch {
		case p.eof() || p.atDocMarker():
		case p.col() > c:
			return p.blockNode(c)
		case p.col() == c && p.ch(0) == '-' && isBlankZ(p.ch(1)):
			return p.blockSequence(c, true)
		case p.col() == c && (p.ch(0) == '|' || p.ch(0) == '>'):
			return p.blockScalar(c) // libyaml does not check its column
		}
		return &Node{Kind: ScalarNode, Tag: nullTag, Line: line, Column: column}
	}
	return p.inlineNode(c, true)
}

// inlineNode parses a node that follows an indicator on the same line,
// where it cannot be a mapping key.
func (p *parser) inlineNode(c int, noKey bool) *Node {
	switch ch := p.ch(0); {
	case ch == '|' || ch == '>':
		return p.blockScalar(c)
	case ch == '[' || ch == '{':
		n := p.flowCollection()
		p.skipLineRest()
		if p.ch(0) == ':' {
			p.fail("mapping values are not allowed in this context")
		}
		if c != -1 {
			p.endNode("did not find expected key")
		}
		return n // at the root, content after it is read by lookahead
	case ch == '"' || ch == '\'':
		n := p.quoted()
		if p.keyFollows() {
			p.fail("mapping values are not allowed in this context")
		}
		if c != -1 {
			p.endNode("did not find expected key")
		}
		return n
	}
	p.checkNodeStart(false)
	startLine := p.line
	n, colon := p.plain(c)
	if colon && (p.line == startLine || !p.lineIsBlankBefore()) {
		p.fail("mapping values are not allowed in this context")
	}
	return n // a ':' starting a later line is read by the caller
}

// blockSequence parses a block sequence whose "-" indicators are at
// column c; pos is at the first "-". An indentless sequence, the value of
// a mapping key at the same column, ends at the next key.
func (p *parser) blockSequence(c int, indentless bool) *Node {
	line, column := p.mark()
	s := &Node{Kind: SequenceNode, Tag: seqTag, Line: line, Column: column}
	for {
		p.pos++ // '-'
		s.Content = append(s.Content, p.sequenceItem(c))
		p.skipToToken(true)
		if p.eof() || p.atDocMarker() || p.col() < c {
			return s
		}
		if p.col() > c {
			p.fail("did not find expected '-' indicator")
		}
		if p.ch(0) != '-' || !isBlankZ(p.ch(1)) {
			if indentless {
				return s // the next key of the enclosing mapping
			}
			p.fail("did not find expected '-' indicator")
		}
	}
}

func (p *parser) sequenceItem(c int) *Node {
	p.tokenLine = p.line
	line, column := p.mark() // an empty item sits right after the '-'
	for p.ch(0) == ' ' {
		p.pos++
	}
	if p.ch(0) == '\t' {
		p.fail("found character that cannot start any token")
	}
	if p.eof() || p.ch(0) == '\n' || p.ch(0) == '#' {
		p.skipToToken(false)
		if !p.eof() && !p.atDocMarker() && p.col() > c {
			return p.blockNode(c)
		}
		if !p.eof() && p.col() == c && (p.ch(0) == '|' || p.ch(0) == '>') {
			return p.blockScalar(c) // libyaml does not check its column
		}
		return &Node{Kind: ScalarNode, Tag: nullTag, Line: line, Column: column}
	}
	n := p.blockNode(c)
	if n.Kind == ScalarNode && n.Style&(SingleQuotedStyle|DoubleQuotedStyle) != 0 {
		p.endNode("did not find expected '-' indicator")
	}
	return n
}

// ---- scalars ----------------------------------------------------------------

// plain scans a plain scalar. In block context, continuation lines must be
// indented more than parent (parent -2 forbids continuation, for keys).
// colon reports whether the scalar stopped at a ':' value indicator.
func (p *parser) plain(parent int) (n *Node, colon bool) {
	line, column := p.mark()
	start := p.pos
	indent := parent + 1
	var s, whitespaces, trailingBreaks []byte
	leadingBlanks := false
	for {
		if p.atDocMarker() || p.ch(0) == '#' {
			break
		}
		for !isBlankZ(p.ch(0)) {
			c := p.ch(0)
			if c == ':' && isBlankZ(p.ch(1)) {
				colon = true
				break
			}
			if p.flow > 0 && (c == ',' || c == '?' || c == '[' || c == ']' || c == '{' || c == '}') {
				break
			}
			if leadingBlanks {
				if len(trailingBreaks) == 0 {
					s = append(s, ' ')
				} else {
					s = append(s, trailingBreaks...)
				}
				trailingBreaks = trailingBreaks[:0]
				leadingBlanks = false
			} else if len(whitespaces) > 0 {
				s = append(s, whitespaces...)
				whitespaces = whitespaces[:0]
			}
			from := p.pos
			p.advance()
			s = append(s, p.src[from:p.pos]...)
			p.tokenLine = p.line
		}
		if colon || !isBlank(p.ch(0)) && p.ch(0) != '\n' {
			break
		}
		save, saveLine, saveStart := p.pos, p.line, p.lineStart
		endOfKey := false
		for isBlank(p.ch(0)) || p.ch(0) == '\n' {
			if p.ch(0) == '\n' && parent == -2 && p.flow == 0 {
				endOfKey = true // keys never continue on the next line
				break
			}
			if isBlank(p.ch(0)) {
				if leadingBlanks && p.col() < indent && p.ch(0) == '\t' {
					p.fail("found a tab character that violates indentation")
				}
				if !leadingBlanks {
					whitespaces = append(whitespaces, p.ch(0))
				}
				p.pos++
			} else {
				if !leadingBlanks {
					whitespaces = whitespaces[:0]
					leadingBlanks = true
				} else {
					trailingBreaks = append(trailingBreaks, '\n')
				}
				p.newline()
			}
		}
		if endOfKey {
			break
		}
		if p.flow == 0 && p.col() < indent {
			p.pos, p.line, p.lineStart = save, saveLine, saveStart
			break
		}
	}
	if p.pos-start > 1024 && colon && p.flow == 0 {
		p.fail("mapping values are not allowed in this context")
	}
	n = &Node{Kind: ScalarNode, Value: string(s), Line: line, Column: column}
	n.Tag, _ = resolve("", n.Value)
	if n.Value == "<<" {
		n.Tag = mergeTag
	}
	return n, colon
}

// quoted scans a single- or double-quoted scalar.
func (p *parser) quoted() *Node {
	line, column := p.mark()
	single := p.ch(0) == '\''
	quote := p.ch(0)
	p.pos++
	var s, whitespaces, leadingBreak, trailingBreaks []byte
	for {
		if p.atDocMarker() {
			p.fail("found unexpected document indicator while scanning a quoted scalar")
		}
		if p.eof() {
			p.fail("found unexpected end of stream while scanning a quoted scalar")
		}
		leadingBlanks := false
		for !isBlankZ(p.ch(0)) {
			c := p.ch(0)
			switch {
			case single && c == '\'' && p.ch(1) == '\'':
				s = append(s, '\'')
				p.pos += 2
				continue
			case c == quote:
			case !single && c == '\\' && p.ch(1) == '\n':
				p.pos++
				p.newline()
				leadingBlanks = true
			case !single && c == '\\':
				s = p.escape(s)
				continue
			default:
				from := p.pos
				p.advance()
				s = append(s, p.src[from:p.pos]...)
				continue
			}
			break
		}
		if p.ch(0) == quote {
			break
		}
		for isBlank(p.ch(0)) || p.ch(0) == '\n' {
			if isBlank(p.ch(0)) {
				if !leadingBlanks {
					whitespaces = append(whitespaces, p.ch(0))
				}
				p.pos++
			} else {
				if !leadingBlanks {
					whitespaces = whitespaces[:0]
					leadingBreak = append(leadingBreak[:0], '\n')
					leadingBlanks = true
				} else {
					trailingBreaks = append(trailingBreaks, '\n')
				}
				p.newline()
			}
		}
		if leadingBlanks {
			if len(leadingBreak) > 0 && leadingBreak[0] == '\n' {
				if len(trailingBreaks) == 0 {
					s = append(s, ' ')
				} else {
					s = append(s, trailingBreaks...)
				}
			} else {
				s = append(s, leadingBreak...)
				s = append(s, trailingBreaks...)
			}
			leadingBreak, trailingBreaks = leadingBreak[:0], trailingBreaks[:0]
		} else {
			s = append(s, whitespaces...)
			whitespaces = whitespaces[:0]
		}
	}
	p.pos++ // closing quote
	style := DoubleQuotedStyle
	if single {
		style = SingleQuotedStyle
	}
	p.tokenLine = p.line
	return &Node{Kind: ScalarNode, Style: style, Tag: strTag, Value: string(s), Line: line, Column: column}
}

var simpleEscapes = map[byte]string{
	'0': "\x00", 'a': "\a", 'b': "\b", 't': "\t", '\t': "\t", 'n': "\n", 'v': "\v", 'f': "\f",
	'r': "\r", 'e': "\x1b", ' ': " ", '"': "\"", '/': "/", '\'': "'", '\\': "\\",
	'N': "\u0085", '_': "\u00a0", 'L': "\u2028", 'P': "\u2029",
}

// escape decodes the escape sequence at pos inside a double-quoted scalar.
func (p *parser) escape(s []byte) []byte {
	c := p.ch(1)
	if r, ok := simpleEscapes[c]; ok {
		p.pos += 2
		return append(s, r...)
	}
	width := map[byte]int{'x': 2, 'u': 4, 'U': 8}[c]
	if width == 0 {
		p.fail("found unknown escape character while parsing a quoted scalar")
	}
	var v rune
	for k := 0; k < width; k++ {
		d := p.ch(2 + k)
		switch {
		case d >= '0' && d <= '9':
			v = v<<4 + rune(d-'0')
		case d >= 'a' && d <= 'f':
			v = v<<4 + rune(d-'a'+10)
		case d >= 'A' && d <= 'F':
			v = v<<4 + rune(d-'A'+10)
		default:
			p.fail("did not find expected hexdecimal number while parsing a quoted scalar")
		}
	}
	if v >= 0xD800 && v <= 0xDFFF || v > 0x10FFFF {
		p.fail("found invalid Unicode character escape code while parsing a quoted scalar")
	}
	p.pos += 2 + width
	return utf8.AppendRune(s, v)
}

// blockHeader scans a block scalar's indicator line up to its line break.
func (p *parser) blockHeader() (literal bool, chomping, increment int) {
	literal = p.ch(0) == '|'
	p.pos++
	for i := 0; i < 2; i++ {
		switch c := p.ch(0); {
		case (c == '+' || c == '-') && chomping == 0:
			chomping = map[byte]int{'+': 1, '-': -1}[c]
			p.pos++
		case c == '0' && increment == 0:
			p.fail("found an indentation indicator equal to 0 while scanning a block scalar")
		case c >= '1' && c <= '9' && increment == 0:
			increment = int(c - '0')
			p.pos++
		}
	}
	for isBlank(p.ch(0)) {
		p.pos++
	}
	if p.ch(0) == '#' {
		for !p.eof() && p.ch(0) != '\n' {
			p.pos++
		}
	}
	if !p.eof() && p.ch(0) != '\n' {
		p.fail("did not find expected comment or line break while scanning a block scalar")
	}
	return literal, chomping, increment
}

// blockScalar scans a literal (|) or folded (>) block scalar; parent is
// the indentation of the enclosing block collection.
func (p *parser) blockScalar(parent int) *Node {
	line, column := p.mark()
	literal, chomping, increment := p.blockHeader()
	if !p.eof() {
		p.newline()
	}
	indent := 0
	if increment > 0 {
		if parent >= 0 {
			indent = parent + increment
		} else {
			indent = increment
		}
	}
	var s, leadingBreak, trailingBreaks []byte
	p.blockBreaks(&indent, &trailingBreaks, parent)
	leadingBlank := false
	for p.col() == indent && !p.eof() {
		trailingBlank := isBlank(p.ch(0))
		if !literal && len(leadingBreak) > 0 && leadingBreak[0] == '\n' && !leadingBlank && !trailingBlank {
			if len(trailingBreaks) == 0 {
				s = append(s, ' ')
			}
			leadingBreak = leadingBreak[:0]
		} else {
			s = append(s, leadingBreak...)
			leadingBreak = leadingBreak[:0]
		}
		s = append(s, trailingBreaks...)
		trailingBreaks = trailingBreaks[:0]
		leadingBlank = isBlank(p.ch(0))
		for !p.eof() && p.ch(0) != '\n' {
			from := p.pos
			p.advance()
			s = append(s, p.src[from:p.pos]...)
		}
		if p.eof() {
			break
		}
		leadingBreak = append(leadingBreak[:0], '\n')
		p.newline()
		p.blockBreaks(&indent, &trailingBreaks, parent)
	}
	if chomping != -1 {
		s = append(s, leadingBreak...)
	}
	if chomping == 1 {
		s = append(s, trailingBreaks...)
	}
	style := FoldedStyle
	if literal {
		style = LiteralStyle
	}
	p.tokenLine = -1
	return &Node{Kind: ScalarNode, Style: style, Tag: strTag, Value: string(s), Line: line, Column: column}
}

// blockBreaks consumes the indentation and empty lines before block scalar
// content, detecting the content indentation when *indent is 0.
func (p *parser) blockBreaks(indent *int, breaks *[]byte, parent int) {
	maxIndent := 0
	for {
		for (*indent == 0 || p.col() < *indent) && p.ch(0) == ' ' {
			p.pos++
		}
		if p.col() > maxIndent {
			maxIndent = p.col()
		}
		if (*indent == 0 || p.col() < *indent) && p.ch(0) == '\t' {
			p.fail("found a tab character where an indentation space is expected")
		}
		if p.ch(0) != '\n' {
			break
		}
		*breaks = append(*breaks, '\n')
		p.newline()
	}
	if *indent == 0 {
		*indent = maxIndent
		if *indent < parent+1 {
			*indent = parent + 1
		}
		if *indent < 1 {
			*indent = 1
		}
	}
}

// ---- flow context -----------------------------------------------------------

func (p *parser) skipFlow() {
	p.skipToToken(true)
	if p.atDocMarker() {
		p.fail("found unexpected document indicator inside a flow collection")
	}
}

// flowCollection parses a flow sequence or mapping starting at pos.
func (p *parser) flowCollection() *Node {
	line, column := p.mark()
	seq := p.ch(0) == '['
	n := &Node{Kind: MappingNode, Tag: mapTag, Style: FlowStyle, Line: line, Column: column}
	end := byte('}')
	if seq {
		n.Kind, n.Tag, end = SequenceNode, seqTag, ']'
	}
	p.pos++
	p.flow++
	for {
		p.skipFlow()
		if p.ch(0) == end {
			break
		}
		if p.eof() {
			p.fail("did not find expected ',' or '%c'", end)
		}
		key := p.flowNode()
		p.skipFlow()
		var value *Node
		if p.ch(0) == ':' {
			if p.line+1 != key.Line {
				// libyaml only takes a key that ends on its first line.
				p.fail("did not find expected ',' or '%c'", end)
			}
			p.pos++
			p.skipFlow()
			if p.ch(0) == ',' || p.ch(0) == end {
				l, c := p.mark()
				value = &Node{Kind: ScalarNode, Tag: nullTag, Line: l, Column: c}
			} else {
				value = p.flowNode()
				p.skipFlow()
			}
		}
		switch {
		case seq && value == nil:
			n.Content = append(n.Content, key)
		case seq:
			n.Content = append(n.Content, &Node{Kind: MappingNode, Tag: mapTag, Style: FlowStyle,
				Line: key.Line, Column: key.Column, Content: []*Node{key, value}})
		default:
			if value == nil {
				// libyaml puts a missing value at the next token.
				l, c := p.mark()
				value = &Node{Kind: ScalarNode, Tag: nullTag, Line: l, Column: c}
			}
			n.Content = append(n.Content, key, value)
		}
		if p.ch(0) == ',' {
			p.pos++
			continue
		}
		if p.ch(0) != end {
			p.fail("did not find expected ',' or '%c'", end)
		}
		break
	}
	p.pos++
	p.flow--
	p.tokenLine = p.line
	return n
}

// flowNode parses one node inside a flow collection.
func (p *parser) flowNode() *Node {
	switch p.ch(0) {
	case '[', '{':
		return p.flowCollection()
	case '"', '\'':
		return p.quoted()
	}
	p.checkNodeStart(true)
	n, _ := p.plain(-1)
	return n
}

func isAlnum(c byte) bool {
	return c >= '0' && c <= '9' || c >= 'a' && c <= 'z' || c >= 'A' && c <= 'Z'
}
