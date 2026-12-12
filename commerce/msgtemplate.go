package commerce

import (
	"fmt"
	"html"
	"slices"
	"strings"
)

// Message templates are plain text with {{name}} variables; { name } is an
// accepted alias and whitespace inside the braces is ignored. There is no
// logic, no loops, no field access and no function calls: anything else
// inside {{ }} is reported as unsupported syntax and kept literally. Values
// are inserted in one pass and never parsed again, so a value cannot inject
// variables.

// TemplateContext names a fixed set of variables a template may use.
type TemplateContext string

const (
	ContextOrder       TemplateContext = "order"
	ContextCustomer    TemplateContext = "customer"
	ContextStore       TemplateContext = "store"
	ContextProduct     TemplateContext = "product"
	ContextPaymentLink TemplateContext = "payment_link"
	// ContextSuccess is the post-payment headline and WhatsApp text of a
	// product (HeadlineVariables).
	ContextSuccess TemplateContext = "success"
)

var contextVariables = map[TemplateContext][]string{
	ContextOrder:       {"order_id", "order_status", "order_date", "item_count", "total", "courier", "tracking_number"},
	ContextCustomer:    {"buyer_name", "buyer_first_name", "buyer_phone", "buyer_email"},
	ContextStore:       {"store_name", "store_phone", "store_url"},
	ContextProduct:     {"product_name", "variant_name", "product_url"},
	ContextPaymentLink: {"payment_url", "payment_expires_at"},
	ContextSuccess:     HeadlineVariables,
}

// TemplateContexts lists every context.
func TemplateContexts() []TemplateContext {
	return []TemplateContext{ContextOrder, ContextCustomer, ContextStore, ContextProduct, ContextPaymentLink, ContextSuccess}
}

// TemplateVariables returns the variables allowed in the union of contexts,
// in context order. Unknown contexts contribute nothing.
func TemplateVariables(contexts ...TemplateContext) []string {
	var out []string
	for _, c := range contexts {
		for _, v := range contextVariables[c] {
			if !slices.Contains(out, v) {
				out = append(out, v)
			}
		}
	}
	return out
}

// TemplateIssue is one finding of template validation. Offset is a byte
// offset; Line and Column count from 1 (Column in bytes).
type TemplateIssue struct {
	Code       string `json:"code"` // unknown_variable, missing_value, unsupported_syntax
	Raw        string `json:"raw"`
	Variable   string `json:"variable,omitempty"`
	Suggestion string `json:"suggestion,omitempty"`
	Offset     int    `json:"offset"`
	Line       int    `json:"line"`
	Column     int    `json:"column"`
	Message    string `json:"message"`
}

// TemplateReport is the validation report of a template.
type TemplateReport struct {
	Valid     bool            `json:"valid"`
	Allowed   []string        `json:"allowed"`
	Variables []string        `json:"variables,omitempty"`
	Unknown   []string        `json:"unknown,omitempty"`
	Issues    []TemplateIssue `json:"issues,omitempty"`
}

type templatePart struct {
	text   string // literal text, or the raw placeholder
	name   string // variable name; "" for literal text
	offset int
}

// Template is a parsed template bound to its allowed variables.
type Template struct {
	parts   []templatePart
	allowed []string
	report  TemplateReport
}

// CompileTemplate parses body for the given contexts and validates it.
// Compiling never fails: the report lists unknown variables (with the
// closest valid name) and unsupported syntax; Render keeps those literally.
func CompileTemplate(body string, contexts ...TemplateContext) *Template {
	t := &Template{allowed: TemplateVariables(contexts...)}
	t.report.Allowed = t.allowed
	lit := 0
	flush := func(end int) {
		if end > lit {
			t.parts = append(t.parts, templatePart{text: body[lit:end], offset: lit})
		}
	}
	for i := 0; i < len(body); {
		if body[i] != '{' {
			i++
			continue
		}
		double := strings.HasPrefix(body[i:], "{{")
		open, closer := "{", "}"
		if double {
			open, closer = "{{", "}}"
		}
		j := strings.Index(body[i+len(open):], closer)
		if j < 0 {
			i += len(open)
			continue
		}
		end := i + len(open) + j + len(closer)
		inner := strings.TrimSpace(body[i+len(open) : end-len(closer)])
		raw := body[i:end]
		if !isTemplateIdent(inner) {
			if double {
				t.issue("unsupported_syntax", raw, "", i, body,
					"only {{variable}} is supported: no logic, loops, fields or function calls")
				flush(i)
				t.parts = append(t.parts, templatePart{text: raw, offset: i})
				lit, i = end, end
				continue
			}
			i++ // a lone brace is plain text
			continue
		}
		flush(i)
		t.parts = append(t.parts, templatePart{text: raw, name: inner, offset: i})
		if slices.Contains(t.allowed, inner) {
			if !slices.Contains(t.report.Variables, inner) {
				t.report.Variables = append(t.report.Variables, inner)
			}
		} else {
			if !slices.Contains(t.report.Unknown, inner) {
				t.report.Unknown = append(t.report.Unknown, inner)
			}
			msg := fmt.Sprintf("unknown variable %q", inner)
			s := closestName(inner, t.allowed)
			if s != "" {
				msg += fmt.Sprintf("; did you mean %q?", s)
			}
			t.issue("unknown_variable", raw, inner, i, body, msg)
			t.report.Issues[len(t.report.Issues)-1].Suggestion = s
		}
		lit, i = end, end
	}
	flush(len(body))
	t.report.Valid = len(t.report.Issues) == 0
	return t
}

func (t *Template) issue(code, raw, name string, off int, body, msg string) {
	line := strings.Count(body[:off], "\n") + 1
	col := off - strings.LastIndex(body[:off], "\n")
	t.report.Issues = append(t.report.Issues, TemplateIssue{Code: code, Raw: raw, Variable: name,
		Offset: off, Line: line, Column: col, Message: msg})
}

// Report returns the validation report.
func (t *Template) Report() TemplateReport { return t.report }

func isTemplateIdent(s string) bool {
	if s == "" {
		return false
	}
	for i, r := range s {
		ok := r == '_' || (r >= 'a' && r <= 'z') || (r >= 'A' && r <= 'Z') || (i > 0 && r >= '0' && r <= '9')
		if !ok {
			return false
		}
	}
	return true
}

// closestName returns the allowed name nearest to name (case-insensitive
// edit distance), or "" when none is close.
func closestName(name string, allowed []string) string {
	best, bestD := "", len(name)/2+2
	for _, a := range allowed {
		if d := editDistance(strings.ToLower(name), a); d < bestD {
			best, bestD = a, d
		}
	}
	return best
}

func editDistance(a, b string) int {
	prev := make([]int, len(b)+1)
	cur := make([]int, len(b)+1)
	for j := range prev {
		prev[j] = j
	}
	for i := 1; i <= len(a); i++ {
		cur[0] = i
		for j := 1; j <= len(b); j++ {
			cost := 1
			if a[i-1] == b[j-1] {
				cost = 0
			}
			cur[j] = min(prev[j]+1, cur[j-1]+1, prev[j-1]+cost)
		}
		prev, cur = cur, prev
	}
	return prev[len(b)]
}

// RenderFormat is the output a template renders to.
type RenderFormat string

const (
	// FormatText is plain text (WhatsApp, SMS, email text part): nothing is
	// escaped.
	FormatText RenderFormat = "text"
	// FormatHTML HTML-escapes the template text and every value and turns
	// newlines into <br>.
	FormatHTML RenderFormat = "html"
)

// UnknownPolicy says what Render does with unknown variables and with
// allowed variables missing from the values. Neither ever renders blank.
type UnknownPolicy string

const (
	// KeepLiteral (the default) keeps the placeholder as written.
	KeepLiteral UnknownPolicy = "keep"
	// FailOnUnknown returns a *ValidationError instead of a message; use it
	// for anything sent automatically.
	FailOnUnknown UnknownPolicy = "fail"
)

// RenderOptions configures Render. The zero value renders plain text and
// keeps unknown variables literally.
type RenderOptions struct {
	Format  RenderFormat
	Unknown UnknownPolicy
}

// Render substitutes vars. Only allowed variables are read from vars; any
// other key is ignored.
func (t *Template) Render(vars map[string]string, opt RenderOptions) (string, error) {
	var b strings.Builder
	var f fieldErrs
	esc := func(s string) string { return s }
	if opt.Format == FormatHTML {
		esc = func(s string) string { return strings.ReplaceAll(html.EscapeString(s), "\n", "<br>\n") }
	}
	for _, p := range t.parts {
		if p.name == "" {
			b.WriteString(esc(p.text))
			continue
		}
		v, ok := vars[p.name]
		if ok && slices.Contains(t.allowed, p.name) {
			b.WriteString(esc(v))
			continue
		}
		if opt.Unknown == FailOnUnknown {
			code := "missing_value"
			if !slices.Contains(t.allowed, p.name) {
				code = "unknown_variable"
			}
			f.add("variables."+p.name, code, fmt.Sprintf("%s at byte %d has no value", p.text, p.offset))
		}
		b.WriteString(esc(p.text))
	}
	if err := f.err(); err != nil {
		return "", err
	}
	return b.String(), nil
}
