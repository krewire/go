package html

import "strings"

// breakout are HTML start tags that end foreign content.
var breakout = map[string]bool{
	"b": true, "big": true, "blockquote": true, "body": true, "br": true, "center": true,
	"code": true, "dd": true, "div": true, "dl": true, "dt": true, "em": true, "embed": true,
	"h1": true, "h2": true, "h3": true, "h4": true, "h5": true, "h6": true, "head": true,
	"hr": true, "i": true, "img": true, "li": true, "listing": true, "menu": true, "meta": true,
	"nobr": true, "ol": true, "p": true, "pre": true, "ruby": true, "s": true, "small": true,
	"span": true, "strong": true, "strike": true, "sub": true, "sup": true, "table": true,
	"tt": true, "u": true, "ul": true, "var": true,
}

func htmlIntegrationPoint(n *Node) bool {
	if n.Type != ElementNode {
		return false
	}
	switch n.Namespace {
	case "math":
		if n.Data == "annotation-xml" {
			for _, a := range n.Attr {
				if a.Key == "encoding" && (strings.EqualFold(a.Val, "text/html") || strings.EqualFold(a.Val, "application/xhtml+xml")) {
					return true
				}
			}
		}
	case "svg":
		switch n.Data {
		case "desc", "foreignObject", "title":
			return true
		}
	}
	return false
}

func mathMLTextIntegrationPoint(n *Node) bool {
	if n.Namespace != "math" {
		return false
	}
	switch n.Data {
	case "mi", "mo", "mn", "ms", "mtext":
		return true
	}
	return false
}

// adjustedCurrentNode is the context element while a fragment parse has
// only its root open, and the current node otherwise.
func (p *parser) adjustedCurrentNode() *Node {
	if len(p.oe) == 1 && p.fragment && p.context != nil {
		return p.context
	}
	return p.top()
}

// inForeignContent reports whether the current token follows the rules for
// foreign (SVG or MathML) content.
func (p *parser) inForeignContent() bool {
	if len(p.oe) == 0 {
		return false
	}
	n := p.adjustedCurrentNode()
	if n.Namespace == "" {
		return false
	}
	tt := p.tok.Type
	if mathMLTextIntegrationPoint(n) {
		if tt == StartTagToken && p.tok.Data != "mglyph" && p.tok.Data != "malignmark" {
			return false
		}
		if tt == TextToken {
			return false
		}
	}
	if n.Namespace == "math" && n.Data == "annotation-xml" && tt == StartTagToken && p.tok.Data == "svg" {
		return false
	}
	if htmlIntegrationPoint(n) && (tt == StartTagToken || tt == TextToken) {
		return false
	}
	return tt != ErrorToken
}

func adjustAttributeNames(aa []Attribute, names map[string]string) {
	for i := range aa {
		if v, ok := names[aa[i].Key]; ok {
			aa[i].Key = v
		}
	}
}

func adjustForeignAttributes(aa []Attribute) {
	for i, a := range aa {
		switch a.Key {
		case "xlink:actuate", "xlink:arcrole", "xlink:href", "xlink:role", "xlink:show",
			"xlink:title", "xlink:type", "xml:lang", "xml:space", "xmlns:xlink":
			j := strings.IndexByte(a.Key, ':')
			aa[i].Namespace, aa[i].Key = a.Key[:j], a.Key[j+1:]
		}
	}
}

// addForeign inserts the current start tag as an element in namespace ns.
func (p *parser) addForeign(ns string) {
	if ns == "svg" {
		adjustAttributeNames(p.tok.Attr, svgAttributeAdjustments)
	} else {
		adjustAttributeNames(p.tok.Attr, mathMLAttributeAdjustments)
	}
	adjustForeignAttributes(p.tok.Attr)
	n := p.addElement()
	n.Namespace = ns
	// Foreign elements such as <svg:style> and <svg:title> hold markup,
	// not raw text.
	p.z.NextIsNotRawText()
	if p.selfClosing {
		p.pop()
	}
}

// foreign handles a token in foreign content. It reports false when the
// token must be reprocessed by the HTML insertion mode.
func (p *parser) foreign() bool {
	switch p.tok.Type {
	case TextToken:
		if p.framesetOK {
			p.framesetOK = strings.TrimLeft(p.tok.Data, whitespace+"\x00") == ""
		}
		p.addText(replaceNUL(p.tok.Data))
	case CommentToken:
		p.addComment()
	case StartTagToken:
		b := breakout[p.tok.Data]
		if p.tok.Data == "font" {
			for _, a := range p.tok.Attr {
				switch a.Key {
				case "color", "face", "size":
					b = true
				}
			}
		}
		if b {
			for i := len(p.oe) - 1; i >= 0; i-- {
				n := p.oe[i]
				if n.Namespace == "" || htmlIntegrationPoint(n) || mathMLTextIntegrationPoint(n) {
					p.oe = p.oe[:i+1]
					break
				}
			}
			return p.step()
		}
		ns := p.adjustedCurrentNode().Namespace
		if ns == "svg" {
			if v, ok := svgTagNameAdjustments[p.tok.Data]; ok {
				p.tok.Data = v
			}
		}
		p.addForeign(ns)
	case EndTagToken:
		if strings.EqualFold(p.top().Data, p.tok.Data) {
			p.pop()
			return true
		}
		for i := len(p.oe) - 1; i >= 0; i-- {
			if strings.EqualFold(p.oe[i].Data, p.tok.Data) {
				p.oe = p.oe[:i]
				return true
			}
			if i > 0 && p.oe[i-1].Namespace == "" {
				break
			}
		}
		return p.step()
	}
	return true
}
