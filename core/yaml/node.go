package yaml

// Kind identifies the kind of a Node. The values match gopkg.in/yaml.v3.
type Kind uint32

// Node kinds. AliasNode is reserved: anchors and aliases are not supported,
// so the parser never produces it.
const (
	DocumentNode Kind = 1 << iota
	SequenceNode
	MappingNode
	ScalarNode
	AliasNode
)

// Style records how a node was written. The values match gopkg.in/yaml.v3.
type Style uint32

// Node styles.
const (
	TaggedStyle Style = 1 << iota
	DoubleQuotedStyle
	SingleQuotedStyle
	LiteralStyle
	FoldedStyle
	FlowStyle
)

// Short tags of the YAML 1.2 core schema.
const (
	nullTag  = "!!null"
	boolTag  = "!!bool"
	strTag   = "!!str"
	intTag   = "!!int"
	floatTag = "!!float"
	tsTag    = "!!timestamp"
	seqTag   = "!!seq"
	mapTag   = "!!map"
	mergeTag = "!!merge"
)

// A Node is one node of a parsed YAML document.
//
// A DocumentNode has exactly one child, the root. A MappingNode's Content
// alternates keys and values. Tag is the resolved short tag ("!!str",
// "!!int", "!!map", ...); Value holds the text of a scalar after quoting,
// escapes and folding are applied. Line and Column are 1-based.
type Node struct {
	Kind    Kind
	Style   Style
	Tag     string
	Value   string
	Content []*Node
	Line    int
	Column  int
}

// ShortTag returns the node's resolved short tag.
func (n *Node) ShortTag() string {
	if n.indicatedString() {
		return strTag
	}
	if n.Tag != "" && n.Tag != "!" {
		return n.Tag
	}
	switch n.Kind {
	case MappingNode:
		return mapTag
	case SequenceNode:
		return seqTag
	case ScalarNode:
		tag, _ := resolve("", n.Value)
		return tag
	}
	return ""
}

// indicatedString reports whether the scalar was quoted or written as a
// block scalar, which makes it a string whatever its text.
func (n *Node) indicatedString() bool {
	return n.Kind == ScalarNode && (n.Tag == strTag ||
		(n.Tag == "" || n.Tag == "!") && n.Style&(SingleQuotedStyle|DoubleQuotedStyle|LiteralStyle|FoldedStyle) != 0)
}

// isNull reports whether a scalar resolves to null.
func (n *Node) isNull() bool {
	return n.Kind == ScalarNode && n.ShortTag() == nullTag
}
