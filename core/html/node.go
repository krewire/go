package html

// NodeType is the type of a Node.
type NodeType uint32

// Node types.
const (
	ErrorNode NodeType = iota
	TextNode
	DocumentNode
	ElementNode
	CommentNode
	DoctypeNode
	// RawNode nodes are not produced by the parser; Render writes their
	// Data verbatim.
	RawNode
)

// An Attribute is an attribute namespace-key-value triple. Namespace is
// non-empty only for adjusted foreign attributes such as xlink:href.
type Attribute struct {
	Namespace, Key, Val string
}

// A Node is a node of the parse tree. Data holds the text of text and
// comment nodes, the tag name of element nodes and the name of doctype
// nodes. Namespace is "svg" or "math" for foreign elements.
type Node struct {
	Parent, FirstChild, LastChild, PrevSibling, NextSibling *Node

	Type      NodeType
	Data      string
	Namespace string
	Attr      []Attribute
}

// InsertBefore inserts newChild as a child of n, immediately before oldChild
// (or at the end when oldChild is nil). It panics if newChild already has a
// parent or siblings.
func (n *Node) InsertBefore(newChild, oldChild *Node) {
	if newChild.Parent != nil || newChild.PrevSibling != nil || newChild.NextSibling != nil {
		panic("html: InsertBefore called for an attached child Node")
	}
	var prev, next *Node
	if oldChild != nil {
		prev, next = oldChild.PrevSibling, oldChild
	} else {
		prev = n.LastChild
	}
	if prev != nil {
		prev.NextSibling = newChild
	} else {
		n.FirstChild = newChild
	}
	if next != nil {
		next.PrevSibling = newChild
	} else {
		n.LastChild = newChild
	}
	newChild.Parent, newChild.PrevSibling, newChild.NextSibling = n, prev, next
}

// AppendChild adds c as the last child of n. It panics if c already has a
// parent or siblings.
func (n *Node) AppendChild(c *Node) {
	if c.Parent != nil || c.PrevSibling != nil || c.NextSibling != nil {
		panic("html: AppendChild called for an attached child Node")
	}
	n.InsertBefore(c, nil)
}

// RemoveChild removes c, a child of n, leaving it detached. It panics if c
// is not a child of n.
func (n *Node) RemoveChild(c *Node) {
	if c.Parent != n {
		panic("html: RemoveChild called for a non-child Node")
	}
	if n.FirstChild == c {
		n.FirstChild = c.NextSibling
	}
	if c.NextSibling != nil {
		c.NextSibling.PrevSibling = c.PrevSibling
	}
	if n.LastChild == c {
		n.LastChild = c.PrevSibling
	}
	if c.PrevSibling != nil {
		c.PrevSibling.NextSibling = c.NextSibling
	}
	c.Parent, c.PrevSibling, c.NextSibling = nil, nil, nil
}
