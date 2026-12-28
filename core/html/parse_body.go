package html

import "strings"

// specialElements is the HTML standard's "special" category as
// golang.org/x/net/html implements it: "search" is left out, so <search>
// does not stop the adoption agency algorithm, matching that parser.
var specialElements = map[string]bool{
	"address": true, "applet": true, "area": true, "article": true, "aside": true, "base": true,
	"basefont": true, "bgsound": true, "blockquote": true, "body": true, "br": true, "button": true,
	"caption": true, "center": true, "col": true, "colgroup": true, "dd": true, "details": true,
	"dir": true, "div": true, "dl": true, "dt": true, "embed": true, "fieldset": true,
	"figcaption": true, "figure": true, "footer": true, "form": true, "frame": true, "frameset": true,
	"h1": true, "h2": true, "h3": true, "h4": true, "h5": true, "h6": true, "head": true,
	"header": true, "hgroup": true, "hr": true, "html": true, "iframe": true, "img": true,
	"input": true, "keygen": true, "li": true, "link": true, "listing": true, "main": true,
	"marquee": true, "menu": true, "meta": true, "nav": true, "noembed": true, "noframes": true,
	"noscript": true, "object": true, "ol": true, "p": true, "param": true, "plaintext": true,
	"pre": true, "script": true, "section": true, "select": true, "source": true,
	"style": true, "summary": true, "table": true, "tbody": true, "td": true, "template": true,
	"textarea": true, "tfoot": true, "th": true, "thead": true, "title": true, "tr": true,
	"track": true, "ul": true, "wbr": true, "xmp": true,
}

func isSpecial(n *Node) bool {
	switch n.Namespace {
	case "":
		return specialElements[n.Data]
	case "math":
		switch n.Data {
		case "mi", "mo", "mn", "ms", "mtext", "annotation-xml":
			return true
		}
	case "svg":
		switch n.Data {
		case "foreignObject", "desc", "title":
			return true
		}
	}
	return false
}

func isHeading(s string) bool {
	return len(s) == 2 && s[0] == 'h' && s[1] >= '1' && s[1] <= '6'
}

// inBody handles the "in body" insertion mode.
func (p *parser) inBody() bool {
	switch p.tok.Type {
	case TextToken:
		d := p.tok.Data
		if n := p.top(); isHTML(n, "pre", "listing") && n.FirstChild == nil {
			d = dropLeadingNewline(d)
		}
		if d = strings.ReplaceAll(d, "\x00", ""); d == "" {
			return true
		}
		p.reconstructAFE()
		p.addText(d)
		if p.framesetOK && strings.TrimLeft(d, whitespace) != "" {
			p.framesetOK = false
		}
	case StartTagToken:
		return p.inBodyStart()
	case EndTagToken:
		return p.inBodyEnd()
	case CommentToken:
		p.addComment()
	case ErrorToken:
		if len(p.templateIMs) > 0 {
			p.im = inTemplateIM
			return false
		}
	}
	return true
}

// closeListItem pops an open li (or dd/dt) before a new one, as the standard's
// list item algorithm does.
func (p *parser) closeListItem(names ...string) {
	p.framesetOK = false
	for i := len(p.oe) - 1; i >= 0; i-- {
		n := p.oe[i]
		if isHTML(n, names...) {
			p.oe = p.oe[:i]
			break
		}
		if isHTML(n, "address", "div", "p") || !isSpecial(n) {
			continue
		}
		break
	}
	p.popUntil(buttonScope, "p")
	p.addElement()
}

func (p *parser) inBodyStart() bool {
	t := p.tok.Data
	switch t {
	case "html":
		if p.openHTML("template") {
			return true
		}
		copyAttributes(p.oe[0], p.tok)
	case "base", "basefont", "bgsound", "link", "meta", "noframes", "script", "style", "template", "title":
		return p.inHead()
	case "body":
		if p.openHTML("template") {
			return true
		}
		if len(p.oe) >= 2 && isHTML(p.oe[1], "body") {
			p.framesetOK = false
			copyAttributes(p.oe[1], p.tok)
		}
	case "frameset":
		if !p.framesetOK || len(p.oe) < 2 || p.oe[1].Data != "body" {
			return true
		}
		body := p.oe[1]
		if body.Parent != nil {
			body.Parent.RemoveChild(body)
		}
		p.oe = p.oe[:1]
		p.addElement()
		p.im = inFramesetIM
	case "address", "article", "aside", "blockquote", "center", "details", "dialog", "dir", "div",
		"dl", "fieldset", "figcaption", "figure", "footer", "header", "hgroup", "main", "menu", "nav",
		"ol", "p", "search", "section", "summary", "ul":
		p.popUntil(buttonScope, "p")
		p.addElement()
	case "h1", "h2", "h3", "h4", "h5", "h6":
		p.popUntil(buttonScope, "p")
		if n := p.top(); n.Type == ElementNode && isHeading(n.Data) {
			p.pop()
		}
		p.addElement()
	case "pre", "listing":
		p.popUntil(buttonScope, "p")
		p.addElement()
		p.framesetOK = false
	case "form":
		tmpl := p.openHTML("template")
		if p.form != nil && !tmpl {
			return true
		}
		p.popUntil(buttonScope, "p")
		p.addElement()
		if !tmpl {
			p.form = p.top()
		}
	case "li":
		p.closeListItem("li")
	case "dd", "dt":
		p.closeListItem("dd", "dt")
	case "plaintext":
		p.popUntil(buttonScope, "p")
		p.addElement()
	case "button":
		if p.inScope(defaultScope, "button") {
			p.generateImpliedEndTags()
			p.popUntil(defaultScope, "button")
		}
		p.reconstructAFE()
		p.addElement()
		p.framesetOK = false
	case "a":
		for i := len(p.afe) - 1; i >= 0 && p.afe[i] != scopeMarker; i-- {
			if n := p.afe[i]; n.Type == ElementNode && n.Data == "a" {
				p.adoptionAgency("a")
				p.oe = removeNode(p.oe, n)
				p.afe = removeNode(p.afe, n)
				break
			}
		}
		p.reconstructAFE()
		p.addFormattingElement()
	case "b", "big", "code", "em", "font", "i", "s", "small", "strike", "strong", "tt", "u":
		p.reconstructAFE()
		p.addFormattingElement()
	case "nobr":
		p.reconstructAFE()
		if p.inScope(defaultScope, "nobr") {
			p.adoptionAgency("nobr")
			p.reconstructAFE()
		}
		p.addFormattingElement()
	case "applet", "marquee", "object":
		p.reconstructAFE()
		p.addElement()
		p.afe = append(p.afe, scopeMarker)
		p.framesetOK = false
	case "table":
		if !p.quirks {
			p.popUntil(buttonScope, "p")
		}
		p.addElement()
		p.framesetOK = false
		p.im = inTableIM
	case "area", "br", "embed", "img", "keygen", "wbr":
		p.reconstructAFE()
		p.addVoid()
		p.framesetOK = false
	case "input":
		if p.fragment && isHTML(p.context, "select") {
			return true
		}
		p.popUntil(defaultScope, "select")
		p.reconstructAFE()
		p.addVoid()
		for _, a := range p.tok.Attr {
			if a.Key == "type" && strings.EqualFold(a.Val, "hidden") {
				return true
			}
		}
		p.framesetOK = false
	case "param", "source", "track":
		p.addVoid()
	case "hr":
		if p.inScope(buttonScope, "p") {
			p.generateImpliedEndTags("p")
			p.popUntil(defaultScope, "p")
		}
		if p.inScope(defaultScope, "select") {
			p.generateImpliedEndTags()
		}
		p.addVoid()
		p.framesetOK = false
	case "image":
		p.tok.Data = "img"
		return false
	case "textarea":
		p.addRawText()
		p.framesetOK = false
	case "xmp":
		p.popUntil(buttonScope, "p")
		p.reconstructAFE()
		p.framesetOK = false
		p.addRawText()
	case "iframe":
		p.framesetOK = false
		p.addRawText()
	case "noembed", "noscript": // scripting is enabled, so noscript is raw text
		p.addRawText()
	case "select":
		if p.fragment && isHTML(p.context, "select") {
			return true
		}
		if p.popUntil(defaultScope, "select") {
			return true
		}
		p.reconstructAFE()
		p.addElement()
		p.framesetOK = false
	case "option", "optgroup":
		if p.inScope(defaultScope, "select") {
			if t == "option" {
				p.generateImpliedEndTags("optgroup")
			} else {
				p.generateImpliedEndTags()
			}
		} else if isHTML(p.top(), "option") {
			p.pop()
		}
		p.reconstructAFE()
		p.addElement()
	case "rb", "rtc":
		if p.inScope(defaultScope, "ruby") {
			p.generateImpliedEndTags()
		}
		p.addElement()
	case "rp", "rt":
		if p.inScope(defaultScope, "ruby") {
			p.generateImpliedEndTags("rtc")
		}
		p.addElement()
	case "math", "svg":
		p.reconstructAFE()
		p.addForeign(t)
	case "caption", "col", "colgroup", "frame", "head", "tbody", "td", "tfoot", "th", "thead", "tr":
		// Ignored outside their contexts.
	default:
		p.reconstructAFE()
		p.addElement()
	}
	return true
}

func (p *parser) inBodyEnd() bool {
	t := p.tok.Data
	switch t {
	case "body":
		if p.inScope(defaultScope, "body") {
			p.im = afterBodyIM
		}
	case "html":
		if p.inScope(defaultScope, "body") {
			p.parseImplied(EndTagToken, "body")
			return false
		}
	case "address", "article", "aside", "blockquote", "button", "center", "details", "dialog",
		"dir", "div", "dl", "fieldset", "figcaption", "figure", "footer", "header", "hgroup",
		"listing", "main", "menu", "nav", "ol", "pre", "search", "section", "select", "summary", "ul":
		if p.inScope(defaultScope, t) {
			p.generateImpliedEndTags()
			p.popUntil(defaultScope, t)
		}
	case "form":
		if p.openHTML("template") {
			i := p.indexInScope(defaultScope, "form")
			if i < 0 {
				return true
			}
			p.generateImpliedEndTags()
			if !isHTML(p.oe[i], "form") {
				return true
			}
			p.popUntil(defaultScope, "form")
		} else {
			node := p.form
			p.form = nil
			i := p.indexInScope(defaultScope, "form")
			if node == nil || i < 0 || p.oe[i] != node {
				return true
			}
			p.generateImpliedEndTags()
			p.oe = removeNode(p.oe, node)
		}
	case "p":
		if !p.inScope(buttonScope, "p") {
			p.parseImplied(StartTagToken, "p")
		}
		p.popUntil(buttonScope, "p")
	case "li":
		p.popUntil(listItemScope, "li")
	case "dd", "dt":
		p.popUntil(defaultScope, t)
	case "h1", "h2", "h3", "h4", "h5", "h6":
		p.popUntil(defaultScope, "h1", "h2", "h3", "h4", "h5", "h6")
	case "a", "b", "big", "code", "em", "font", "i", "nobr", "s", "small", "strike", "strong", "tt", "u":
		p.adoptionAgency(t)
	case "applet", "marquee", "object":
		if p.popUntil(defaultScope, t) {
			p.clearAFE()
		}
	case "br":
		p.tok.Type = StartTagToken
		return false
	case "template":
		return p.inHead()
	default:
		p.anyOtherEndTag(t)
	}
	return true
}

// anyOtherEndTag closes the innermost open element named t unless a
// special element intervenes.
func (p *parser) anyOtherEndTag(t string) {
	for i := len(p.oe) - 1; i >= 0; i-- {
		n := p.oe[i]
		if n.Namespace == "" && n.Data == t {
			p.oe = p.oe[:i]
			return
		}
		if isSpecial(n) {
			return
		}
	}
}
