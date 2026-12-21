package widget

import (
	"html/template"
	"strings"
)

// Modal represents a popup dialog.
type Modal struct {
	ID      string
	Title   string
	Content Widget
	Footer  Widget
}

// NewModal creates a new modal dialog.
func NewModal(id, title string) *Modal {
	return &Modal{ID: id, Title: title}
}

// WithContent sets the modal content.
func (m *Modal) WithContent(content Widget) *Modal {
	m.Content = content
	return m
}

// WithFooter sets the modal action footer.
func (m *Modal) WithFooter(footer Widget) *Modal {
	m.Footer = footer
	return m
}

// Render produces the modal markup.
func (m *Modal) Render() template.HTML {
	var buf strings.Builder
	buf.WriteString(`<dialog class="` + modalClassPrefix + `" id="` + template.HTMLEscapeString(m.ID) + `"` + styleModal + `>`)
	buf.WriteString(`<div` + styleModalHead + `>`)
	buf.WriteString(`<h3` + styleModalTitle + `>` + template.HTMLEscapeString(m.Title) + `</h3>`)
	buf.WriteString(`<button onclick="this.closest('dialog').close()"` + styleModalClose + `>×</button>`)
	buf.WriteString(`</div>`)
	if m.Content != nil {
		buf.WriteString(`<div` + styleModalBody + `>` + string(m.Content.Render()) + `</div>`)
	}
	if m.Footer != nil {
		buf.WriteString(`<div` + styleModalFoot + `>` + string(m.Footer.Render()) + `</div>`)
	}
	buf.WriteString(`</dialog>`)
	return template.HTML(buf.String())
}
