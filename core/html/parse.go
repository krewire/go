package html

import (
	"errors"

	"io"
	"strings"
)

type insertionMode int

const (
	initialIM insertionMode = iota
	beforeHTMLIM
	beforeHeadIM
	inHeadIM
	afterHeadIM
	inBodyIM
	textIM
	inTableIM
	inCaptionIM
	inColumnGroupIM
	inTableBodyIM
	inRowIM
	inCellIM
	inTemplateIM
	afterBodyIM
	inFramesetIM
	afterFramesetIM
	afterAfterBodyIM
	afterAfterFramesetIM
	ignoreRemainingIM
)

const whitespace = " \t\r\n\f"

// maxOpenElements bounds nesting depth; deeper documents are rejected.
const maxOpenElements = 512

var errTooDeep = errors.New("html: open stack of elements exceeds 512 nodes")

type parser struct {
	z           *Tokenizer
	tok         Token
	selfClosing bool // the current start tag was written "<tag/>"
	doc         *Node
	oe          []*Node // stack of open elements
	afe         []*Node // list of active formatting elements
	im          insertionMode
	originalIM  insertionMode // mode to return to after textIM
	templateIMs []insertionMode
	head, form  *Node
	foster      bool // foster-parent insertions while the top is table structure
	quirks      bool
	framesetOK  bool
	fragment    bool
	context     *Node
}

// Parse returns the parse tree of the HTML document read from r. Like a
// browser it accepts malformed markup; it fails only when reading r fails
// or the elements nest deeper than 512 levels.
func Parse(r io.Reader) (*Node, error) {
	p := &parser{z: NewTokenizer(r), doc: &Node{Type: DocumentNode}, framesetOK: true}
	if err := p.run(); err != nil {
		return nil, err
	}
	return p.doc, nil
}

// ParseFragment parses a fragment of HTML in the context of the element
// context (typically a <body> element) and returns the top-level nodes,
// detached from any parent. A nil context parses a whole document and
// returns its top-level nodes.
func ParseFragment(r io.Reader, context *Node) ([]*Node, error) {
	if context != nil && context.Type != ElementNode {
		return nil, errors.New("html: ParseFragment of non-element Node")
	}
	p := &parser{z: NewTokenizer(r), doc: &Node{Type: DocumentNode}, fragment: true, context: context}
	if context != nil && context.Namespace == "" && rawTextTags[context.Data] {
		p.z.rawTag = context.Data
	}
	root := &Node{Type: ElementNode, Data: "html"}
	p.doc.AppendChild(root)
	p.oe = []*Node{root}
	if context != nil && context.Namespace == "" && context.Data == "template" {
		p.templateIMs = append(p.templateIMs, inTemplateIM)
	}
	p.resetInsertionMode()
	for n := context; n != nil; n = n.Parent {
		if n.Type == ElementNode && n.Namespace == "" && n.Data == "form" {
			p.form = n
			break
		}
	}
	if err := p.run(); err != nil {
		return nil, err
	}
	parent := p.doc
	if context != nil {
		parent = root
	}
	var out []*Node
	for c := parent.FirstChild; c != nil; {
		next := c.NextSibling
		parent.RemoveChild(c)
		out = append(out, c)
		c = next
	}
	return out, nil
}

func (p *parser) run() (err error) {
	defer func() {
		if r := recover(); r != nil {
			if r != errTooDeep {
				panic(r)
			}
			err = errTooDeep
		}
	}()
	for {
		top := p.top()
		p.z.AllowCDATA(top != nil && top.Namespace != "")
		if p.z.Next() == ErrorToken {
			if err := p.z.Err(); err != io.EOF {
				return err
			}
			p.tok = Token{Type: ErrorToken}
			p.parseCurrent()
			return nil
		}
		p.tok = p.z.Token()
		p.parseCurrent()
	}
}

// parseCurrent dispatches the current token until a mode consumes it.
func (p *parser) parseCurrent() {
	if p.tok.Type == SelfClosingTagToken {
		p.selfClosing = true
		p.tok.Type = StartTagToken
	}
	for {
		var done bool
		if p.inForeignContent() {
			done = p.foreign()
		} else {
			done = p.step()
		}
		if done {
			break
		}
	}
	p.selfClosing = false
}

// parseImplied processes a synthesized tag as if it appeared in the input.
func (p *parser) parseImplied(t TokenType, name string) {
	tok, sc := p.tok, p.selfClosing
	p.tok, p.selfClosing = Token{Type: t, Data: name}, false
	p.parseCurrent()
	p.tok, p.selfClosing = tok, sc
}

func (p *parser) step() bool {
	switch p.im {
	case initialIM:
		return p.initial()
	case beforeHTMLIM:
		return p.beforeHTML()
	case beforeHeadIM:
		return p.beforeHead()
	case inHeadIM:
		return p.inHead()
	case afterHeadIM:
		return p.afterHead()
	case inBodyIM:
		return p.inBody()
	case textIM:
		return p.text()
	case inTableIM:
		return p.inTable()
	case inCaptionIM:
		return p.inCaption()
	case inColumnGroupIM:
		return p.inColumnGroup()
	case inTableBodyIM:
		return p.inTableBody()
	case inRowIM:
		return p.inRow()
	case inCellIM:
		return p.inCell()
	case inTemplateIM:
		return p.inTemplate()
	case afterBodyIM:
		return p.afterBody()
	case inFramesetIM:
		return p.inFrameset()
	case afterFramesetIM:
		return p.afterFrameset()
	case afterAfterBodyIM:
		return p.afterAfterBody()
	case afterAfterFramesetIM:
		return p.afterAfterFrameset()
	}
	return true // ignoreRemainingIM
}

// resetInsertionMode picks the mode from the stack of open elements.
func (p *parser) resetInsertionMode() {
	for i := len(p.oe) - 1; i >= 0; i-- {
		n := p.oe[i]
		last := i == 0
		if last && p.context != nil {
			n = p.context
		}
		if n.Namespace != "" {
			if last {
				p.im = inBodyIM
				return
			}
			continue
		}
		switch n.Data {
		case "td", "th":
			p.im = inCellIM
		case "tr":
			p.im = inRowIM
		case "tbody", "thead", "tfoot":
			p.im = inTableBodyIM
		case "caption":
			p.im = inCaptionIM
		case "colgroup":
			p.im = inColumnGroupIM
		case "table":
			p.im = inTableIM
		case "template":
			p.im = p.templateIMs[len(p.templateIMs)-1]
		case "head":
			p.im = inHeadIM
		case "body":
			p.im = inBodyIM
		case "frameset":
			p.im = inFramesetIM
		case "html":
			if p.head == nil {
				p.im = beforeHeadIM
			} else {
				p.im = afterHeadIM
			}
		default:
			if last {
				p.im = inBodyIM
				return
			}
			continue
		}
		return
	}
}

// --- stack and insertion helpers ---

func (p *parser) top() *Node {
	if len(p.oe) == 0 {
		return nil
	}
	return p.oe[len(p.oe)-1]
}

// current is the insertion parent: the top of the stack, or the document.
func (p *parser) current() *Node {
	if n := p.top(); n != nil {
		return n
	}
	return p.doc
}

func (p *parser) pop() *Node {
	n := p.top()
	p.oe = p.oe[:len(p.oe)-1]
	return n
}

func (p *parser) push(n *Node) {
	p.oe = append(p.oe, n)
	if len(p.oe) > maxOpenElements {
		panic(errTooDeep)
	}
}

func isHTML(n *Node, names ...string) bool {
	if n == nil || n.Type != ElementNode || n.Namespace != "" {
		return false
	}
	for _, s := range names {
		if n.Data == s {
			return true
		}
	}
	return false
}

// openHTML reports whether an HTML element named name is on the stack.
func (p *parser) openHTML(name string) bool {
	for _, n := range p.oe {
		if isHTML(n, name) {
			return true
		}
	}
	return false
}

func isTableStructure(n *Node) bool {
	if n == nil || n.Type != ElementNode {
		return false
	}
	switch n.Data {
	case "table", "tbody", "tfoot", "thead", "tr":
		return true
	}
	return false
}

func (p *parser) shouldFoster() bool { return p.foster && isTableStructure(p.top()) }

// fosterParent inserts n before the innermost open table (or into an open
// template that is nested deeper than it).
func (p *parser) fosterParent(n *Node) {
	var table, parent, prev, template *Node
	i := len(p.oe) - 1
	for ; i >= 0; i-- {
		if p.oe[i].Data == "table" {
			table = p.oe[i]
			break
		}
	}
	j := len(p.oe) - 1
	for ; j >= 0; j-- {
		if p.oe[j].Data == "template" {
			template = p.oe[j]
			break
		}
	}
	if template != nil && (table == nil || j > i) {
		template.AppendChild(n)
		return
	}
	if table == nil {
		parent = p.oe[0]
	} else {
		parent = table.Parent
	}
	if parent == nil {
		parent = p.oe[i-1]
	}
	if table != nil {
		prev = table.PrevSibling
	} else {
		prev = parent.LastChild
	}
	if prev != nil && prev.Type == TextNode && n.Type == TextNode {
		prev.Data += n.Data
		return
	}
	parent.InsertBefore(n, table)
}

func (p *parser) addChild(n *Node) {
	if p.shouldFoster() {
		p.fosterParent(n)
	} else {
		p.current().AppendChild(n)
	}
	if n.Type == ElementNode {
		p.push(n)
	}
}

func (p *parser) addText(s string) {
	if s == "" {
		return
	}
	if p.shouldFoster() {
		p.fosterParent(&Node{Type: TextNode, Data: s})
		return
	}
	t := p.current()
	if last := t.LastChild; last != nil && last.Type == TextNode {
		last.Data += s
		return
	}
	t.AppendChild(&Node{Type: TextNode, Data: s})
}

func (p *parser) addComment() {
	p.addChild(&Node{Type: CommentNode, Data: p.tok.Data})
}

func (p *parser) addElement() *Node {
	n := &Node{Type: ElementNode, Data: p.tok.Data, Attr: p.tok.Attr}
	p.addChild(n)
	return n
}

func (p *parser) addVoid() {
	p.addElement()
	p.pop()
}

// addRawText inserts an element whose content the tokenizer returns as
// raw text, and switches to the text mode.
func (p *parser) addRawText() {
	p.addElement()
	p.originalIM = p.im
	p.im = textIM
}

// copyAttributes adds the token's attributes that dst lacks.
func copyAttributes(dst *Node, src Token) {
	if len(src.Attr) == 0 {
		return
	}
	have := map[string]bool{}
	for _, a := range dst.Attr {
		have[a.Key] = true
	}
	for _, a := range src.Attr {
		if !have[a.Key] {
			dst.Attr = append(dst.Attr, a)
			have[a.Key] = true
		}
	}
}

// --- scopes ---

type scope int

const (
	defaultScope scope = iota
	listItemScope
	buttonScope
	tableScope
	tableRowScope
	tableBodyScope
)

func isDefaultScopeStop(n *Node) bool {
	switch n.Namespace {
	case "":
		switch n.Data {
		case "applet", "caption", "html", "table", "td", "th", "marquee", "object", "template", "select":
			return true
		}
	case "math":
		switch n.Data {
		case "annotation-xml", "mi", "mn", "mo", "ms", "mtext":
			return true
		}
	case "svg":
		switch n.Data {
		case "desc", "foreignObject", "title":
			return true
		}
	}
	return false
}

// indexInScope returns the stack index of the innermost HTML element named
// one of tags that is in scope s, or -1.
func (p *parser) indexInScope(s scope, tags ...string) int {
	for i := len(p.oe) - 1; i >= 0; i-- {
		n := p.oe[i]
		if n.Namespace == "" {
			for _, t := range tags {
				if n.Data == t {
					return i
				}
			}
			switch s {
			case listItemScope:
				if n.Data == "ol" || n.Data == "ul" {
					return -1
				}
			case buttonScope:
				if n.Data == "button" {
					return -1
				}
			case tableScope:
				if n.Data == "html" || n.Data == "table" || n.Data == "template" {
					return -1
				}
			}
		}
		if s != tableScope && isDefaultScopeStop(n) {
			return -1
		}
	}
	return -1
}

func (p *parser) inScope(s scope, tags ...string) bool { return p.indexInScope(s, tags...) >= 0 }

// popUntil pops up to and including the innermost element named one of
// tags, if it is in scope s, and reports whether it did.
func (p *parser) popUntil(s scope, tags ...string) bool {
	if i := p.indexInScope(s, tags...); i >= 0 {
		p.oe = p.oe[:i]
		return true
	}
	return false
}

// clearStackToContext pops until a table, table body or row context.
func (p *parser) clearStackToContext(s scope) {
	for i := len(p.oe) - 1; i >= 0; i-- {
		var stop bool
		switch d := p.oe[i].Data; s {
		case tableScope:
			stop = d == "html" || d == "table" || d == "template"
		case tableRowScope:
			stop = d == "html" || d == "tr" || d == "template"
		case tableBodyScope:
			stop = d == "html" || d == "tbody" || d == "tfoot" || d == "thead" || d == "template"
		}
		if stop {
			p.oe = p.oe[:i+1]
			return
		}
	}
}

// generateImpliedEndTags pops elements with optional end tags, stopping at
// one named in except.
func (p *parser) generateImpliedEndTags(except ...string) {
	i := len(p.oe) - 1
loop:
	for ; i >= 0; i-- {
		n := p.oe[i]
		if n.Type != ElementNode {
			break
		}
		switch n.Data {
		case "dd", "dt", "li", "optgroup", "option", "p", "rb", "rp", "rt", "rtc":
			for _, e := range except {
				if n.Data == e {
					break loop
				}
			}
			continue
		}
		break
	}
	p.oe = p.oe[:i+1]
}

func splitLeadingWS(s string) (string, string) {
	rest := strings.TrimLeft(s, whitespace)
	return s[:len(s)-len(rest)], rest
}

func dropLeadingNewline(d string) string {
	if d != "" && d[0] == '\r' {
		d = d[1:]
	}
	if d != "" && d[0] == '\n' {
		d = d[1:]
	}
	return d
}

// onlyWhitespace keeps just the whitespace characters of s.
func onlyWhitespace(s string) string {
	return strings.Map(func(c rune) rune {
		switch c {
		case ' ', '\t', '\n', '\f', '\r':
			return c
		}
		return -1
	}, s)
}

// --- modes before <body> ---

func (p *parser) initial() bool {
	switch p.tok.Type {
	case TextToken:
		if p.tok.Data = strings.TrimLeft(p.tok.Data, whitespace); p.tok.Data == "" {
			return true
		}
	case CommentToken:
		p.doc.AppendChild(&Node{Type: CommentNode, Data: p.tok.Data})
		return true
	case DoctypeToken:
		n, quirks := parseDoctype(p.tok.Data)
		p.doc.AppendChild(n)
		p.quirks = quirks
		p.im = beforeHTMLIM
		return true
	}
	p.quirks = true
	p.im = beforeHTMLIM
	return false
}

func (p *parser) beforeHTML() bool {
	switch p.tok.Type {
	case DoctypeToken:
		return true
	case TextToken:
		if p.tok.Data = strings.TrimLeft(p.tok.Data, whitespace); p.tok.Data == "" {
			return true
		}
	case StartTagToken:
		if p.tok.Data == "html" {
			p.addElement()
			p.im = beforeHeadIM
			return true
		}
	case EndTagToken:
		switch p.tok.Data {
		case "head", "body", "html", "br":
			p.parseImplied(StartTagToken, "html")
			return false
		}
		return true
	case CommentToken:
		p.doc.AppendChild(&Node{Type: CommentNode, Data: p.tok.Data})
		return true
	}
	p.parseImplied(StartTagToken, "html")
	return false
}

func (p *parser) beforeHead() bool {
	switch p.tok.Type {
	case TextToken:
		if p.tok.Data = strings.TrimLeft(p.tok.Data, whitespace); p.tok.Data == "" {
			return true
		}
	case StartTagToken:
		switch p.tok.Data {
		case "head":
			p.head = p.addElement()
			p.im = inHeadIM
			return true
		case "html":
			return p.inBody()
		}
	case EndTagToken:
		switch p.tok.Data {
		case "head", "body", "html", "br":
			p.parseImplied(StartTagToken, "head")
			return false
		}
		return true
	case CommentToken:
		p.addComment()
		return true
	case DoctypeToken:
		return true
	}
	p.parseImplied(StartTagToken, "head")
	return false
}

func (p *parser) inHead() bool {
	switch p.tok.Type {
	case TextToken:
		ws, rest := splitLeadingWS(p.tok.Data)
		if ws != "" {
			p.addText(ws)
			if rest == "" {
				return true
			}
			p.tok.Data = rest
		}
	case StartTagToken:
		switch p.tok.Data {
		case "html":
			return p.inBody()
		case "base", "basefont", "bgsound", "link", "meta":
			p.addVoid()
			return true
		case "noscript", "noframes", "style", "script", "title":
			p.addRawText()
			return true
		case "head":
			return true
		case "template":
			for _, e := range p.oe {
				if e.Namespace != "" {
					p.im = ignoreRemainingIM // as the reference parser does
					return true
				}
			}
			p.addElement()
			p.afe = append(p.afe, scopeMarker)
			p.framesetOK = false
			p.im = inTemplateIM
			p.templateIMs = append(p.templateIMs, inTemplateIM)
			return true
		}
	case EndTagToken:
		switch p.tok.Data {
		case "head":
			p.pop()
			p.im = afterHeadIM
			return true
		case "body", "html", "br":
			p.parseImplied(EndTagToken, "head")
			return false
		case "template":
			if !p.openHTML("template") {
				return true
			}
			p.generateImpliedEndTags()
			for i := len(p.oe) - 1; i >= 0; i-- {
				if isHTML(p.oe[i], "template") {
					p.oe = p.oe[:i]
					break
				}
			}
			p.clearAFE()
			p.templateIMs = p.templateIMs[:len(p.templateIMs)-1]
			p.resetInsertionMode()
			return true
		}
		return true
	case CommentToken:
		p.addComment()
		return true
	case DoctypeToken:
		return true
	}
	p.parseImplied(EndTagToken, "head")
	return false
}

func (p *parser) afterHead() bool {
	switch p.tok.Type {
	case TextToken:
		ws, rest := splitLeadingWS(p.tok.Data)
		if ws != "" {
			p.addText(ws)
			if rest == "" {
				return true
			}
			p.tok.Data = rest
		}
	case StartTagToken:
		switch p.tok.Data {
		case "html":
			return p.inBody()
		case "body":
			p.addElement()
			p.framesetOK = false
			p.im = inBodyIM
			return true
		case "frameset":
			p.addElement()
			p.im = inFramesetIM
			return true
		case "base", "basefont", "bgsound", "link", "meta", "noframes", "script", "style", "template", "title":
			p.push(p.head)
			defer func() { p.oe = removeNode(p.oe, p.head) }()
			return p.inHead()
		case "head":
			return true
		}
	case EndTagToken:
		switch p.tok.Data {
		case "body", "html", "br":
		case "template":
			return p.inHead()
		default:
			return true
		}
	case CommentToken:
		p.addComment()
		return true
	case DoctypeToken:
		return true
	}
	p.parseImplied(StartTagToken, "body")
	p.framesetOK = true
	return p.tok.Type == ErrorToken
}

// text handles the content of raw-text and RCDATA elements.
func (p *parser) text() bool {
	switch p.tok.Type {
	case ErrorToken:
		p.pop()
	case TextToken:
		d := p.tok.Data
		if n := p.top(); isHTML(n, "textarea") && n.FirstChild == nil {
			d = dropLeadingNewline(d)
		}
		p.addText(d)
		return true
	case EndTagToken:
		p.pop()
	}
	p.im = p.originalIM
	return p.tok.Type == EndTagToken
}

// --- modes after </body> and framesets ---

func (p *parser) afterBody() bool {
	switch p.tok.Type {
	case ErrorToken:
		return true
	case TextToken:
		if strings.TrimLeft(p.tok.Data, whitespace) == "" {
			return p.inBody()
		}
	case StartTagToken:
		if p.tok.Data == "html" {
			return p.inBody()
		}
	case EndTagToken:
		if p.tok.Data == "html" {
			if !p.fragment {
				p.im = afterAfterBodyIM
			}
			return true
		}
	case CommentToken:
		p.oe[0].AppendChild(&Node{Type: CommentNode, Data: p.tok.Data})
		return true
	}
	p.im = inBodyIM
	return false
}

func (p *parser) afterAfterBody() bool {
	switch p.tok.Type {
	case ErrorToken:
		return true
	case TextToken:
		if strings.TrimLeft(p.tok.Data, whitespace) == "" {
			return p.inBody()
		}
	case StartTagToken:
		if p.tok.Data == "html" {
			return p.inBody()
		}
	case CommentToken:
		p.doc.AppendChild(&Node{Type: CommentNode, Data: p.tok.Data})
		return true
	case DoctypeToken:
		return p.inBody()
	}
	p.im = inBodyIM
	return false
}

func (p *parser) inFrameset() bool {
	switch p.tok.Type {
	case CommentToken:
		p.addComment()
	case TextToken:
		p.addText(onlyWhitespace(p.tok.Data))
	case StartTagToken:
		switch p.tok.Data {
		case "html":
			return p.inBody()
		case "frameset":
			p.addElement()
		case "frame":
			p.addVoid()
		case "noframes":
			return p.inHead()
		}
	case EndTagToken:
		if p.tok.Data == "frameset" && !isHTML(p.top(), "html") {
			p.pop()
			if !isHTML(p.top(), "frameset") {
				p.im = afterFramesetIM
			}
		}
	}
	return true
}

func (p *parser) afterFrameset() bool {
	switch p.tok.Type {
	case CommentToken:
		p.addComment()
	case TextToken:
		p.addText(onlyWhitespace(p.tok.Data))
	case StartTagToken:
		switch p.tok.Data {
		case "html":
			return p.inBody()
		case "noframes":
			return p.inHead()
		}
	case EndTagToken:
		if p.tok.Data == "html" {
			p.im = afterAfterFramesetIM
		}
	}
	return true
}

func (p *parser) afterAfterFrameset() bool {
	switch p.tok.Type {
	case CommentToken:
		p.doc.AppendChild(&Node{Type: CommentNode, Data: p.tok.Data})
	case TextToken:
		if s := onlyWhitespace(p.tok.Data); s != "" {
			p.tok.Data = s
			return p.inBody()
		}
	case StartTagToken:
		switch p.tok.Data {
		case "html":
			return p.inBody()
		case "noframes":
			return p.inHead()
		}
	case DoctypeToken:
		return p.inBody()
	}
	return true
}

// parseDoctype parses the content of a doctype token and reports whether it
// puts the document in quirks mode.
func parseDoctype(s string) (*Node, bool) {
	n := &Node{Type: DoctypeNode}
	space := strings.IndexAny(s, whitespace)
	if space < 0 {
		space = len(s)
	}
	n.Data = s[:space]
	quirks := n.Data != "html" // case-sensitive
	n.Data = strings.ToLower(n.Data)
	s = strings.TrimLeft(s[space:], whitespace)
	if len(s) < 6 {
		return n, quirks || s != ""
	}
	key := strings.ToLower(s[:6])
	s = s[6:]
	for key == "public" || key == "system" {
		s = strings.TrimLeft(s, whitespace)
		if s == "" || (s[0] != '"' && s[0] != '\'') {
			break
		}
		q := s[0]
		s = s[1:]
		id := s
		if i := strings.IndexByte(s, q); i >= 0 {
			id, s = s[:i], s[i+1:]
		} else {
			s = ""
		}
		n.Attr = append(n.Attr, Attribute{Key: key, Val: id})
		if key == "public" {
			key = "system"
		} else {
			key = ""
		}
	}
	if key != "" || s != "" {
		return n, true
	}
	if len(n.Attr) > 0 && n.Attr[0].Key == "public" {
		public := strings.ToLower(n.Attr[0].Val)
		switch public {
		case "-//w3o//dtd w3 html strict 3.0//en//", "-/w3d/dtd html 4.0 transitional/en", "html":
			quirks = true
		default:
			for _, q := range quirkyIDs {
				if strings.HasPrefix(public, q) {
					quirks = true
					break
				}
			}
		}
		// The two prefixes below are quirky only without a system id.
		if len(n.Attr) == 1 && (strings.HasPrefix(public, "-//w3c//dtd html 4.01 frameset//") ||
			strings.HasPrefix(public, "-//w3c//dtd html 4.01 transitional//")) {
			quirks = true
		}
	}
	if last := n.Attr; len(last) > 0 && last[len(last)-1].Key == "system" &&
		strings.ToLower(last[len(last)-1].Val) == "http://www.ibm.com/data/dtd/v11/ibmxhtml1-transitional.dtd" {
		quirks = true
	}
	return n, quirks
}
