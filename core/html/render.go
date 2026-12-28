package html

import (
	"bufio"
	"errors"
	"fmt"
	"io"
	"strings"
)

var voidElements = map[string]bool{
	"area": true, "base": true, "br": true, "col": true, "embed": true, "hr": true, "img": true,
	"input": true, "keygen": true, "link": true, "meta": true, "param": true, "source": true,
	"track": true, "wbr": true,
}

var errPlaintextAbort = errors.New("html: plaintext abort")

// Render writes the HTML encoding of the tree rooted at n to w. Text and
// attribute values are escaped, void elements are written as "<br/>", and
// the text of script, style and the other raw-text elements is written
// verbatim.
func Render(w io.Writer, n *Node) error {
	bw, ok := w.(*bufio.Writer)
	if !ok {
		bw = bufio.NewWriter(w)
	}
	if err := render1(bw, n); err != nil && err != errPlaintextAbort {
		return err
	}
	return bw.Flush()
}

func childTextIsLiteral(n *Node) bool {
	if n.Namespace != "" {
		return false
	}
	switch n.Data {
	case "iframe", "noembed", "noframes", "noscript", "plaintext", "script", "style", "xmp":
		// Literal text is safe only if a re-parse keeps n in the HTML
		// namespace: every step out of a foreign namespace on the way up
		// must be at an HTML integration point. Otherwise escape, so the
		// text cannot turn into markup (mutation XSS).
		for c, a := n, n.Parent; a != nil; c, a = a, a.Parent {
			if a.Namespace != "" && a.Namespace != c.Namespace && !htmlIntegrationPoint(a) {
				return false
			}
		}
		return true
	}
	return false
}

func writeDoctypeQuoted(w *bufio.Writer, s string) {
	q := byte('"')
	if strings.Contains(s, `"`) {
		q = '\''
	}
	w.WriteByte(q)
	w.WriteString(s)
	w.WriteByte(q)
}

func render1(w *bufio.Writer, n *Node) error {
	switch n.Type {
	case ErrorNode:
		return errors.New("html: cannot render an ErrorNode node")
	case TextNode:
		_, err := w.WriteString(EscapeString(n.Data))
		return err
	case DocumentNode:
		for c := n.FirstChild; c != nil; c = c.NextSibling {
			if err := render1(w, c); err != nil {
				return err
			}
		}
		return nil
	case CommentNode:
		w.WriteString("<!--")
		w.WriteString(escapeComment(n.Data))
		_, err := w.WriteString("-->")
		return err
	case DoctypeNode:
		w.WriteString("<!DOCTYPE ")
		w.WriteString(EscapeString(n.Data))
		var pub, sys string
		for _, a := range n.Attr {
			switch a.Key {
			case "public":
				pub = a.Val
			case "system":
				sys = a.Val
			}
		}
		if pub != "" {
			w.WriteString(" PUBLIC ")
			writeDoctypeQuoted(w, pub)
			if sys != "" {
				w.WriteByte(' ')
				writeDoctypeQuoted(w, sys)
			}
		} else if sys != "" {
			w.WriteString(" SYSTEM ")
			writeDoctypeQuoted(w, sys)
		}
		return w.WriteByte('>')
	case RawNode:
		_, err := w.WriteString(n.Data)
		return err
	case ElementNode:
	default:
		return errors.New("html: unknown node type")
	}

	w.WriteByte('<')
	w.WriteString(n.Data)
	for _, a := range n.Attr {
		w.WriteByte(' ')
		if a.Namespace != "" {
			w.WriteString(a.Namespace)
			w.WriteByte(':')
		}
		w.WriteString(a.Key)
		w.WriteString(`="`)
		w.WriteString(EscapeString(a.Val))
		w.WriteByte('"')
	}
	if voidElements[n.Data] {
		if n.FirstChild != nil {
			return fmt.Errorf("html: void element <%s> has child nodes", n.Data)
		}
		_, err := w.WriteString("/>")
		return err
	}
	w.WriteByte('>')
	// A newline right after <pre>, <listing> or <textarea> is dropped by
	// parsers, so a leading newline in the content needs an extra one.
	if c := n.FirstChild; c != nil && c.Type == TextNode && strings.HasPrefix(c.Data, "\n") {
		switch n.Data {
		case "pre", "listing", "textarea":
			w.WriteByte('\n')
		}
	}
	literal := childTextIsLiteral(n)
	for c := n.FirstChild; c != nil; c = c.NextSibling {
		if literal && c.Type == TextNode {
			w.WriteString(c.Data)
			continue
		}
		if err := render1(w, c); err != nil {
			return err
		}
	}
	if literal && n.Data == "plaintext" {
		return errPlaintextAbort // <plaintext> has no end tag
	}
	w.WriteString("</")
	w.WriteString(n.Data)
	return w.WriteByte('>')
}
