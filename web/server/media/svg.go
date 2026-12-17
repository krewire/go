package media

import (
	"bytes"
	"encoding/xml"
	"errors"
	"io"
	"strconv"
	"strings"
)

func isSVG(data []byte) bool {
	head := data[:min(len(data), 1024)]
	return bytes.Contains(bytes.ToLower(head), []byte("<svg"))
}

// forbidden SVG elements that can run script or embed documents.
var svgForbidden = map[string]bool{"script": true, "foreignobject": true, "iframe": true, "embed": true,
	"object": true, "handler": true, "listener": true}

// checkSVG accepts only self-contained, script-free SVG: no DOCTYPE or
// entities, no processing instructions besides <?xml, no event handler
// attributes, no forbidden elements and no references outside the document
// other than data:image URIs. It rejects rather than rewrites, so what is
// stored is exactly what was checked.
func checkSVG(data []byte) (int, int, error) {
	dec := xml.NewDecoder(bytes.NewReader(data))
	dec.Strict = true
	depth, w, h := 0, 0, 0
	for {
		tok, err := dec.Token()
		if errors.Is(err, io.EOF) {
			break
		}
		if err != nil {
			return 0, 0, ErrUnsafeSVG
		}
		switch t := tok.(type) {
		case xml.Directive:
			return 0, 0, ErrUnsafeSVG
		case xml.ProcInst:
			if t.Target != "xml" {
				return 0, 0, ErrUnsafeSVG
			}
		case xml.StartElement:
			name := strings.ToLower(t.Name.Local)
			if depth == 0 && name != "svg" || svgForbidden[name] {
				return 0, 0, ErrUnsafeSVG
			}
			for _, a := range t.Attr {
				an, v := strings.ToLower(a.Name.Local), strings.ToLower(strings.TrimSpace(a.Value))
				if strings.HasPrefix(an, "on") || strings.Contains(v, "javascript:") || strings.Contains(v, "url(") && !strings.Contains(v, "url(#") {
					return 0, 0, ErrUnsafeSVG
				}
				if (an == "href" || an == "src") && !strings.HasPrefix(v, "#") && !strings.HasPrefix(v, "data:image/png") &&
					!strings.HasPrefix(v, "data:image/jpeg") && !strings.HasPrefix(v, "data:image/gif") {
					return 0, 0, ErrUnsafeSVG
				}
				if depth == 0 && an == "width" {
					w, _ = strconv.Atoi(strings.TrimSuffix(v, "px"))
				}
				if depth == 0 && an == "height" {
					h, _ = strconv.Atoi(strings.TrimSuffix(v, "px"))
				}
			}
			depth++
		case xml.EndElement:
			depth--
		case xml.CharData:
			v := strings.ToLower(string(t))
			if strings.Contains(v, "@import") || strings.Contains(v, "javascript:") || strings.Contains(v, "url(") && !strings.Contains(v, "url(#") {
				return 0, 0, ErrUnsafeSVG
			}
		}
	}
	if w <= 0 || h <= 0 {
		w, h = 1, 1 // scalable without explicit size; dimensions are nominal
	}
	return w, h, nil
}
