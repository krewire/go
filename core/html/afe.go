package html

import (
	"cmp"
	"slices"
)

// scopeMarker separates the active formatting elements of nested
// contexts (table cells, captions, applet/marquee/object and template).
var scopeMarker = &Node{Type: ErrorNode}

func isFormattingTag(t string) bool {
	switch t {
	case "a", "b", "big", "code", "em", "font", "i", "nobr", "s", "small", "strike", "strong", "tt", "u":
		return true
	}
	return false
}

func indexOf(s []*Node, n *Node) int {
	for i := len(s) - 1; i >= 0; i-- {
		if s[i] == n {
			return i
		}
	}
	return -1
}

func removeNode(s []*Node, n *Node) []*Node {
	if i := indexOf(s, n); i >= 0 {
		return append(s[:i], s[i+1:]...)
	}
	return s
}

func insertNode(s []*Node, i int, n *Node) []*Node {
	return slices.Insert(s, i, n)
}

func attrCompare(a, b Attribute) int {
	return cmp.Or(cmp.Compare(a.Namespace, b.Namespace), cmp.Compare(a.Key, b.Key), cmp.Compare(a.Val, b.Val))
}

func (n *Node) clone() *Node {
	return &Node{Type: n.Type, Data: n.Data, Namespace: n.Namespace, Attr: slices.Clone(n.Attr)}
}

// addFormattingElement inserts the current token as an element and records
// it in the list of active formatting elements. Like the reference
// implementation it keeps at most three identical entries per family and
// stores the attributes sorted, which also fixes their rendered order.
func (p *parser) addFormattingElement() {
	p.addElement()
	top := p.top()
	slices.SortFunc(top.Attr, attrCompare)
	same := 0
	for i := len(p.afe) - 1; i >= 0; i-- {
		n := p.afe[i]
		if n == scopeMarker {
			break
		}
		if n.Type != ElementNode || n.Namespace != "" || n.Data != top.Data || !slices.Equal(n.Attr, top.Attr) {
			continue
		}
		same++
		if same >= 3 {
			p.afe = removeNode(p.afe, n)
		}
	}
	p.afe = append(p.afe, top)
}

// clearAFE removes entries up to and including the last scope marker.
func (p *parser) clearAFE() {
	for len(p.afe) > 0 {
		n := p.afe[len(p.afe)-1]
		p.afe = p.afe[:len(p.afe)-1]
		if n == scopeMarker {
			return
		}
	}
}

// reconstructAFE reopens formatting elements that were implicitly closed.
func (p *parser) reconstructAFE() {
	if len(p.afe) == 0 {
		return
	}
	n := p.afe[len(p.afe)-1]
	if n == scopeMarker || indexOf(p.oe, n) >= 0 {
		return
	}
	i := len(p.afe) - 1
	for n != scopeMarker && indexOf(p.oe, n) < 0 {
		if i == 0 {
			i = -1
			break
		}
		i--
		n = p.afe[i]
	}
	for i++; i < len(p.afe); i++ {
		c := p.afe[i].clone()
		p.addChild(c)
		p.afe[i] = c
	}
}

// adoptionAgency handles an end tag for a formatting element, repairing
// misnested markup such as <b>a<i>b</b>c</i>.
func (p *parser) adoptionAgency(tag string) {
	if cur := p.top(); cur.Data == tag && indexOf(p.afe, cur) < 0 {
		p.pop()
		return
	}
	for outer := 0; outer < 8; outer++ {
		var fe *Node
		for j := len(p.afe) - 1; j >= 0 && p.afe[j] != scopeMarker; j-- {
			if p.afe[j].Data == tag {
				fe = p.afe[j]
				break
			}
		}
		if fe == nil {
			p.anyOtherEndTag(tag)
			return
		}
		feIndex := indexOf(p.oe, fe)
		if feIndex < 0 {
			p.afe = removeNode(p.afe, fe)
			return
		}
		if !p.inScope(defaultScope, tag) {
			return
		}
		var furthest *Node
		for _, e := range p.oe[feIndex:] {
			if isSpecial(e) {
				furthest = e
				break
			}
		}
		if furthest == nil {
			p.oe = p.oe[:feIndex]
			p.afe = removeNode(p.afe, fe)
			return
		}
		common := p.oe[feIndex-1]
		bookmark := indexOf(p.afe, fe)
		last, node := furthest, furthest
		x := indexOf(p.oe, node)
		for inner := 1; ; inner++ {
			x--
			node = p.oe[x]
			if node == fe {
				break
			}
			if ni := indexOf(p.afe, node); inner > 3 && ni >= 0 {
				p.afe = removeNode(p.afe, node)
				if ni <= bookmark {
					bookmark--
				}
				continue
			}
			if indexOf(p.afe, node) < 0 {
				p.oe = removeNode(p.oe, node)
				continue
			}
			c := node.clone()
			p.afe[indexOf(p.afe, node)] = c
			p.oe[indexOf(p.oe, node)] = c
			node = c
			if last == furthest {
				bookmark = indexOf(p.afe, node) + 1
			}
			if last.Parent != nil {
				last.Parent.RemoveChild(last)
			}
			node.AppendChild(last)
			last = node
		}
		if last.Parent != nil {
			last.Parent.RemoveChild(last)
		}
		if isTableStructure(common) {
			p.fosterParent(last)
		} else {
			common.AppendChild(last)
		}
		c := fe.clone()
		for ch := furthest.FirstChild; ch != nil; {
			next := ch.NextSibling
			furthest.RemoveChild(ch)
			c.AppendChild(ch)
			ch = next
		}
		furthest.AppendChild(c)
		if old := indexOf(p.afe, fe); old >= 0 && old < bookmark {
			bookmark--
		}
		p.afe = removeNode(p.afe, fe)
		p.afe = insertNode(p.afe, bookmark, c)
		p.oe = removeNode(p.oe, fe)
		p.oe = insertNode(p.oe, indexOf(p.oe, furthest)+1, c)
	}
}
