package marketing

import (
	htmltemplate "html/template"
	"strings"
	texttemplate "text/template"
)

// Merge variable names every campaign template can use. Subscriber Attrs are
// added too, but never override these.
const (
	VarEmail          = "email"
	VarName           = "name"
	VarUnsubscribeURL = "unsubscribe_url"
)

// Renderer turns campaign templates and merge variables into a message. It
// is the seam shared with the templating work (#847): swap in another
// implementation without touching the dispatcher.
type Renderer interface {
	Render(c Campaign, vars map[string]string) (subject, html, text string, err error)
}

// MergeVars returns the merge variables for one subscriber.
func MergeVars(s Subscriber, unsubscribeURL string) map[string]string {
	v := make(map[string]string, len(s.Attrs)+3)
	for k, val := range s.Attrs {
		v[k] = val
	}
	v[VarEmail], v[VarName], v[VarUnsubscribeURL] = s.Email, s.Name, unsubscribeURL
	return v
}

// TemplateRenderer renders Go templates such as {{.name}}: the subject and
// text body with text/template, the HTML body with html/template so merge
// values are escaped. Missing keys render empty.
type TemplateRenderer struct{}

func (TemplateRenderer) Render(c Campaign, vars map[string]string) (string, string, string, error) {
	text := func(src string) (string, error) {
		if src == "" {
			return "", nil
		}
		t, err := texttemplate.New("t").Option("missingkey=zero").Parse(src)
		if err != nil {
			return "", err
		}
		var b strings.Builder
		err = t.Execute(&b, vars)
		return b.String(), err
	}
	subject, err := text(c.Subject)
	if err != nil {
		return "", "", "", err
	}
	body, err := text(c.TextBody)
	if err != nil {
		return "", "", "", err
	}
	var html string
	if c.HTMLBody != "" {
		t, err := htmltemplate.New("h").Option("missingkey=zero").Parse(c.HTMLBody)
		if err != nil {
			return "", "", "", err
		}
		var b strings.Builder
		if err := t.Execute(&b, vars); err != nil {
			return "", "", "", err
		}
		html = b.String()
	}
	return strings.Join(strings.Fields(subject), " "), html, body, nil
}
