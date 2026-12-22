package html

import "strings"

// inTable handles the "in table" insertion mode.
func (p *parser) inTable() bool {
	switch p.tok.Type {
	case TextToken:
		p.tok.Data = strings.ReplaceAll(p.tok.Data, "\x00", "")
		if isTableStructure(p.top()) && strings.Trim(p.tok.Data, whitespace) == "" {
			p.addText(p.tok.Data)
			return true
		}
	case StartTagToken:
		switch p.tok.Data {
		case "caption":
			p.clearStackToContext(tableScope)
			p.afe = append(p.afe, scopeMarker)
			p.addElement()
			p.im = inCaptionIM
			return true
		case "colgroup":
			p.clearStackToContext(tableScope)
			p.addElement()
			p.im = inColumnGroupIM
			return true
		case "col":
			p.parseImplied(StartTagToken, "colgroup")
			return false
		case "tbody", "tfoot", "thead":
			p.clearStackToContext(tableScope)
			p.addElement()
			p.im = inTableBodyIM
			return true
		case "td", "th", "tr":
			p.parseImplied(StartTagToken, "tbody")
			return false
		case "table":
			if p.popUntil(tableScope, "table") {
				p.resetInsertionMode()
				return false
			}
			return true
		case "style", "script", "template":
			return p.inHead()
		case "input":
			for _, a := range p.tok.Attr {
				if a.Key == "type" && strings.EqualFold(a.Val, "hidden") {
					p.addVoid()
					return true
				}
			}
		case "form":
			if p.openHTML("template") || p.form != nil {
				return true
			}
			p.addElement()
			p.form = p.pop()
			return true
		}
	case EndTagToken:
		switch p.tok.Data {
		case "table":
			if p.popUntil(tableScope, "table") {
				p.resetInsertionMode()
			}
			return true
		case "body", "caption", "col", "colgroup", "html", "tbody", "td", "tfoot", "th", "thead", "tr":
			return true
		case "template":
			return p.inHead()
		}
	case CommentToken:
		p.addComment()
		return true
	case DoctypeToken:
		return true
	case ErrorToken:
		return p.inBody()
	}
	p.foster = true
	defer func() { p.foster = false }()
	return p.inBody()
}

func (p *parser) inCaption() bool {
	switch p.tok.Type {
	case StartTagToken:
		switch p.tok.Data {
		case "caption", "col", "colgroup", "tbody", "td", "tfoot", "thead", "tr":
			if !p.popUntil(tableScope, "caption") {
				return true
			}
			p.clearAFE()
			p.im = inTableIM
			return false
		}
	case EndTagToken:
		switch p.tok.Data {
		case "caption":
			if p.popUntil(tableScope, "caption") {
				p.clearAFE()
				p.im = inTableIM
			}
			return true
		case "table":
			if !p.popUntil(tableScope, "caption") {
				return true
			}
			p.clearAFE()
			p.im = inTableIM
			return false
		case "body", "col", "colgroup", "html", "tbody", "td", "tfoot", "th", "thead", "tr":
			return true
		}
	}
	return p.inBody()
}

func (p *parser) inColumnGroup() bool {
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
	case CommentToken:
		p.addComment()
		return true
	case DoctypeToken:
		return true
	case StartTagToken:
		switch p.tok.Data {
		case "html":
			return p.inBody()
		case "col":
			p.addVoid()
			return true
		case "template":
			return p.inHead()
		}
	case EndTagToken:
		switch p.tok.Data {
		case "colgroup":
			if isHTML(p.top(), "colgroup") {
				p.pop()
				p.im = inTableIM
			}
			return true
		case "col":
			return true
		case "template":
			return p.inHead()
		}
	case ErrorToken:
		return p.inBody()
	}
	if !isHTML(p.top(), "colgroup") {
		return true
	}
	p.pop()
	p.im = inTableIM
	return false
}

func (p *parser) inTableBody() bool {
	switch p.tok.Type {
	case StartTagToken:
		switch p.tok.Data {
		case "tr":
			p.clearStackToContext(tableBodyScope)
			p.addElement()
			p.im = inRowIM
			return true
		case "td", "th":
			p.parseImplied(StartTagToken, "tr")
			return false
		case "caption", "col", "colgroup", "tbody", "tfoot", "thead":
			if p.popUntil(tableScope, "tbody", "thead", "tfoot") {
				p.im = inTableIM
				return false
			}
			return true
		}
	case EndTagToken:
		switch p.tok.Data {
		case "tbody", "tfoot", "thead":
			if p.inScope(tableScope, p.tok.Data) {
				p.clearStackToContext(tableBodyScope)
				p.pop()
				p.im = inTableIM
			}
			return true
		case "table":
			if p.popUntil(tableScope, "tbody", "thead", "tfoot") {
				p.im = inTableIM
				return false
			}
			return true
		case "body", "caption", "col", "colgroup", "html", "td", "th", "tr":
			return true
		}
	case CommentToken:
		p.addComment()
		return true
	}
	return p.inTable()
}

func (p *parser) inRow() bool {
	switch p.tok.Type {
	case StartTagToken:
		switch p.tok.Data {
		case "td", "th":
			p.clearStackToContext(tableRowScope)
			p.addElement()
			p.afe = append(p.afe, scopeMarker)
			p.im = inCellIM
			return true
		case "caption", "col", "colgroup", "tbody", "tfoot", "thead", "tr":
			if p.inScope(tableScope, "tr") {
				p.clearStackToContext(tableRowScope)
				p.pop()
				p.im = inTableBodyIM
				return false
			}
			return true
		}
	case EndTagToken:
		switch p.tok.Data {
		case "tr", "table":
			if p.inScope(tableScope, "tr") {
				p.clearStackToContext(tableRowScope)
				p.pop()
				p.im = inTableBodyIM
				return p.tok.Data == "tr"
			}
			return true
		case "tbody", "tfoot", "thead":
			if p.inScope(tableScope, p.tok.Data) && p.inScope(tableScope, "tr") {
				p.clearStackToContext(tableRowScope)
				p.pop()
				p.im = inTableBodyIM
				return false
			}
			return true
		case "body", "caption", "col", "colgroup", "html", "td", "th":
			return true
		}
	}
	return p.inTable()
}

func (p *parser) inCell() bool {
	switch p.tok.Type {
	case StartTagToken:
		switch p.tok.Data {
		case "caption", "col", "colgroup", "tbody", "td", "tfoot", "th", "thead", "tr":
			if p.popUntil(tableScope, "td", "th") {
				p.clearAFE()
				p.im = inRowIM
				return false
			}
			return true
		}
	case EndTagToken:
		switch p.tok.Data {
		case "td", "th":
			if !p.popUntil(tableScope, p.tok.Data) {
				return true
			}
			p.clearAFE()
			p.im = inRowIM
			return true
		case "body", "caption", "col", "colgroup", "html":
			return true
		case "table", "tbody", "tfoot", "thead", "tr":
			if !p.inScope(tableScope, p.tok.Data) {
				return true
			}
			if p.popUntil(tableScope, "td", "th") {
				p.clearAFE()
			}
			p.im = inRowIM
			return false
		}
	}
	return p.inBody()
}

func (p *parser) inTemplate() bool {
	switch p.tok.Type {
	case TextToken, CommentToken, DoctypeToken:
		return p.inBody()
	case StartTagToken:
		var next insertionMode
		switch p.tok.Data {
		case "base", "basefont", "bgsound", "link", "meta", "noframes", "script", "style", "template", "title":
			return p.inHead()
		case "caption", "colgroup", "tbody", "tfoot", "thead":
			next = inTableIM
		case "col":
			next = inColumnGroupIM
		case "tr":
			next = inTableBodyIM
		case "td", "th":
			next = inRowIM
		default:
			next = inBodyIM
		}
		p.templateIMs[len(p.templateIMs)-1] = next
		p.im = next
		return false
	case EndTagToken:
		if p.tok.Data == "template" {
			return p.inHead()
		}
		return true
	case ErrorToken:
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
		return false
	}
	return false
}
