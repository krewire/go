package commerce_test

import (
	"context"
	"errors"
	"go/parser"
	"go/token"
	"html"
	"net/url"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"testing"

	"pkg.krewire.com/go/api/commerce"
)

var followUpContexts = []commerce.TemplateContext{commerce.ContextOrder, commerce.ContextCustomer,
	commerce.ContextStore, commerce.ContextPaymentLink}

func render(t *testing.T, body string, vars map[string]string, opt commerce.RenderOptions) string {
	t.Helper()
	s, err := commerce.CompileTemplate(body, followUpContexts...).Render(vars, opt)
	if err != nil {
		t.Fatalf("render %q: %v", body, err)
	}
	return s
}

func TestTemplateAliasAndWhitespace(t *testing.T) {
	vars := map[string]string{"buyer_name": "Siti"}
	for _, body := range []string{"Hello {{buyer_name}}", "Hello { buyer_name }", "Hello {{ buyer_name }}",
		"Hello {buyer_name}", "Hello {{\tbuyer_name  }}", "Hello {  buyer_name}", "Hello {{buyer_name }}"} {
		if got := render(t, body, vars, commerce.RenderOptions{}); got != "Hello Siti" {
			t.Errorf("%q rendered %q", body, got)
		}
	}
	if got := render(t, "{ not a var } {} {{", vars, commerce.RenderOptions{}); got != "{ not a var } {} {{" {
		t.Errorf("plain braces must stay text, got %q", got)
	}
}

func TestTemplateValidationReportsUnknownVariables(t *testing.T) {
	body := "Hi {{buyer_nmae}},\npay at {{ payment_url }} {{ if paid }}now{{ .Secret }} {{ upper buyer_name }} {product_name}"
	tp := commerce.CompileTemplate(body, followUpContexts...)
	r := tp.Report()
	if r.Valid || !slices.Equal(r.Unknown, []string{"buyer_nmae", "product_name"}) || !slices.Equal(r.Variables, []string{"payment_url"}) {
		t.Fatalf("report = %+v", r)
	}
	var codes []string
	for _, is := range r.Issues {
		codes = append(codes, is.Code)
	}
	want := []string{"unknown_variable", "unsupported_syntax", "unsupported_syntax", "unsupported_syntax", "unknown_variable"}
	if !slices.Equal(codes, want) {
		t.Errorf("codes = %v, want %v", codes, want)
	}
	if is := r.Issues[0]; is.Suggestion != "buyer_name" || is.Line != 1 || is.Column != 4 || !strings.Contains(is.Message, `did you mean "buyer_name"`) {
		t.Errorf("misspelling issue = %+v", is)
	}
	if is := r.Issues[1]; is.Line != 2 || is.Raw != "{{ if paid }}" {
		t.Errorf("syntax issue = %+v", is)
	}

	vars := map[string]string{"buyer_name": "Siti", "product_name": "Batik"}
	got := render(t, body, vars, commerce.RenderOptions{})
	if want := "Hi {{buyer_nmae}},\npay at {{ payment_url }} {{ if paid }}now{{ .Secret }} {{ upper buyer_name }} {product_name}"; got != want {
		t.Errorf("unknown and missing variables are kept literally:\n got %q\nwant %q", got, want)
	}
	_, err := tp.Render(vars, commerce.RenderOptions{Unknown: commerce.FailOnUnknown})
	if got := fieldCodes(t, err); !slices.Equal(got, []string{"variables.buyer_nmae=unknown_variable",
		"variables.payment_url=missing_value", "variables.product_name=unknown_variable"}) {
		t.Errorf("strict render: %v", got)
	}

	m := commerce.MessageTemplate{Key: "unpaid", Contexts: followUpContexts, Body: body}
	err = m.Validate()
	if !errors.Is(err, commerce.ErrValidation) || !strings.Contains(err.Error(), `did you mean "buyer_name"`) {
		t.Errorf("save-time validation: %v", err)
	}
	if err := (commerce.MessageTemplate{Key: "Bad Key", Contexts: []commerce.TemplateContext{"invoice"}}).Validate(); len(fieldCodes(t, err)) != 3 {
		t.Errorf("key, context and body errors: %v", err)
	}
	if err := (commerce.SuccessBehavior{Mode: commerce.SuccessPage, Headline: "{{ .Password }}"}).Validate(nil); !slices.Equal(fieldCodes(t, err), []string{"headline=unsupported_syntax"}) {
		t.Errorf("success headline syntax: %v", err)
	}
}

func TestTemplateRenderingIsSafe(t *testing.T) {
	vars := map[string]string{"buyer_name": `Tom & "Jerry" <script>{{payment_url}}`, "payment_url": "https://pay.example/x",
		"password": "hunter2"}
	body := "Hi {{buyer_name}} {{password}} <b>"
	text := render(t, body, vars, commerce.RenderOptions{})
	if text != `Hi Tom & "Jerry" <script>{{payment_url}} {{password}} <b>` {
		t.Errorf("text output: values are inserted once, unescaped and never re-parsed: %q", text)
	}
	got := render(t, body+"\nbye", vars, commerce.RenderOptions{Format: commerce.FormatHTML})
	want := "Hi " + html.EscapeString(vars["buyer_name"]) + " {{password}} &lt;b&gt;<br>\nbye"
	if got != want || strings.Contains(got, "&amp;amp;") {
		t.Errorf("html output:\n got %q\nwant %q", got, want)
	}
}

// FuzzTemplate checks that template input cannot read variables outside the
// set, inject markup into HTML output, or break out of a wa.me link.
func FuzzTemplate(f *testing.F) {
	for _, s := range []string{"Hi {{buyer_name}}", "{{ secret }}", "{{.Secret}}", "{{ printf \"%s\" secret }}",
		"{{{{buyer_name}}}}", "{ buyer_name }}}", "{{buyer_name}}&text=x#y", "<script>{{buyer_name}}</script>", "{\x00}"} {
		f.Add(s, "<b>&{{secret}}\n😀")
	}
	f.Fuzz(func(t *testing.T, body, value string) {
		const secret = "S3CR3T-VALUE"
		vars := map[string]string{"buyer_name": value, "secret": secret, "Secret": secret, ".Secret": secret}
		tp := commerce.CompileTemplate(body, followUpContexts...)
		text, err := tp.Render(vars, commerce.RenderOptions{})
		if err != nil {
			t.Fatal(err)
		}
		if strings.Contains(text, secret) && !strings.Contains(body, secret) && !strings.Contains(value, secret) {
			t.Fatalf("template %q read a variable outside the set: %q", body, text)
		}
		h, _ := tp.Render(vars, commerce.RenderOptions{Format: commerce.FormatHTML})
		if strings.ContainsAny(strings.ReplaceAll(h, "<br>", ""), "<>\"'") {
			t.Fatalf("unescaped markup in HTML output %q", h)
		}
		link, err := commerce.WaMeLink("0812-3456-7890", text)
		if err != nil {
			t.Fatal(err)
		}
		u, err := url.Parse(link)
		if err != nil || u.Host != "wa.me" || u.Path != "/6281234567890" || u.Fragment != "" {
			t.Fatalf("link %q: %v", link, err)
		}
		if q := u.Query(); text != "" && (len(q) != 1 || q.Get("text") != text) {
			t.Fatalf("link %q does not round-trip %q", link, text)
		}
	})
}

func TestWaMeLink(t *testing.T) {
	text := "Halo Siti 👋\nTotal: Rp 150.000 & ongkir?=gratis #1+1"
	for _, phone := range []string{"0812-3456-7890", "+62 812 3456 7890", "+6281234567890", "62812 3456 7890"} {
		link, err := commerce.WaMeLink(phone, text)
		if err != nil {
			t.Fatalf("%s: %v", phone, err)
		}
		const prefix = "https://wa.me/6281234567890?text="
		q := strings.TrimPrefix(link, prefix)
		if !strings.HasPrefix(link, prefix) || strings.ContainsAny(q, " +&#?\n") {
			t.Errorf("%s: %s", phone, link)
		}
		for _, enc := range []string{"Halo%20Siti%20%F0%9F%91%8B%0ATotal", "%26", "%3F%3D", "%23", "1%2B1"} {
			if !strings.Contains(q, enc) {
				t.Errorf("%s lacks %s", link, enc)
			}
		}
		if waText(t, link) != text {
			t.Errorf("%s does not round-trip", link)
		}
	}
	if link, _ := commerce.WaMeLink("08123456789", ""); link != "https://wa.me/628123456789" {
		t.Errorf("empty text: %s", link)
	}
	if _, err := commerce.WaMeLink("call me", "x"); !errors.Is(err, commerce.ErrValidation) {
		t.Errorf("invalid phone: %v", err)
	}
}

func TestDefaultFollowUpTemplates(t *testing.T) {
	defs := commerce.DefaultFollowUpTemplates()
	var keys []string
	for _, m := range defs {
		keys = append(keys, m.Key)
		if err := m.Validate(); err != nil {
			t.Errorf("%s: %v", m.Key, err)
		}
		p, err := commerce.PreviewTemplate(m, nil, "")
		if err != nil || !p.Report.Valid || strings.Contains(p.Text, "{") || p.Text == "" {
			t.Errorf("%s preview: %+v %v", m.Key, p, err)
		}
	}
	if !slices.Equal(keys, []string{"unpaid_order", "shipping_update", "thank_you"}) {
		t.Errorf("default keys %v", keys)
	}
	defs[0].Body = "changed"
	if commerce.DefaultFollowUpTemplates()[0].Body == "changed" {
		t.Error("defaults must be returned as a fresh, editable copy")
	}
}

type spySender struct{ sent []commerce.OutboundMessage }

func (s *spySender) Send(_ context.Context, m commerce.OutboundMessage) error {
	s.sent = append(s.sent, m)
	return nil
}

// TestPreviewAndBuildNeverSend is the AI-native criterion: an agent gets a
// rendered preview and a validation report; nothing is sent by core.
func TestPreviewAndBuildNeverSend(t *testing.T) {
	var sender commerce.MessageSender = &spySender{}
	m := commerce.DefaultFollowUpTemplates()[0]
	m.Body += " {{ paymnet_url }}"
	p, err := commerce.PreviewTemplate(m, nil, "0812-3456-7890")
	if err != nil || p.Report.Valid || p.Report.Issues[0].Suggestion != "payment_url" ||
		!strings.Contains(p.Text, "Hi Siti, this is Toko Contoh") || !strings.Contains(p.Text, "{{ paymnet_url }}") ||
		!strings.HasPrefix(p.WaMe, "https://wa.me/6281234567890?text=Hi%20Siti") || !strings.Contains(p.HTML, "<br>") {
		t.Fatalf("preview: %+v %v", p, err)
	}
	if _, err := commerce.BuildFollowUp(m, commerce.SampleTemplateValues(), commerce.ChannelWhatsApp, "0812-3456-7890"); !errors.Is(err, commerce.ErrValidation) {
		t.Errorf("an invalid template is never built: %v", err)
	}
	m = commerce.DefaultFollowUpTemplates()[1]
	vals := commerce.SampleTemplateValues()
	delete(vals, "tracking_number")
	if _, err := commerce.BuildFollowUp(m, vals, commerce.ChannelWhatsApp, "0812-3456-7890"); !slices.Equal(fieldCodes(t, err), []string{"variables.tracking_number=missing_value"}) {
		t.Errorf("automated messages never carry placeholders: %v", err)
	}
	msg, err := commerce.BuildFollowUp(m, commerce.SampleTemplateValues(), commerce.ChannelEmail, " Siti@Example.com ")
	if err != nil || msg.To != "siti@example.com" || msg.HTML == "" || msg.TemplateKey != "shipping_update" {
		t.Errorf("email follow-up: %+v %v", msg, err)
	}
	msg, err = commerce.BuildFollowUp(m, commerce.SampleTemplateValues(), commerce.ChannelWhatsApp, "0812-3456-7890")
	if err != nil || msg.To != "+6281234567890" || msg.HTML != "" {
		t.Errorf("whatsapp follow-up: %+v %v", msg, err)
	}
	if len(sender.(*spySender).sent) != 0 {
		t.Error("core must not send")
	}
	for _, file := range []string{"msgtemplate.go", "followup.go"} {
		f, err := parser.ParseFile(token.NewFileSet(), file, nil, parser.ImportsOnly)
		if err != nil {
			t.Fatal(err)
		}
		for _, imp := range f.Imports {
			if p := imp.Path.Value; strings.Contains(p, "net/http") || strings.Contains(p, "net/smtp") || strings.Contains(p, "os/exec") {
				t.Errorf("%s imports %s: templating never sends", file, p)
			}
		}
	}
	// commerce must stay standard-library only. Since the monorepo
	// consolidation it shares the api module's go.mod, so the guarantee is
	// checked on the package's own imports: only the standard library and
	// first-party pkg.krewire.com/go packages may be imported.
	sources, err := filepath.Glob("*.go")
	if err != nil || len(sources) == 0 {
		t.Fatalf("list commerce sources: %v", err)
	}
	for _, file := range sources {
		if strings.HasSuffix(file, "_test.go") {
			continue
		}
		f, err := parser.ParseFile(token.NewFileSet(), file, nil, parser.ImportsOnly)
		if err != nil {
			t.Fatal(err)
		}
		for _, imp := range f.Imports {
			p, err := strconv.Unquote(imp.Path.Value)
			if err != nil {
				t.Fatal(err)
			}
			first, _, _ := strings.Cut(p, "/")
			if strings.Contains(first, ".") && !strings.HasPrefix(p, "pkg.krewire.com/go/") {
				t.Errorf("commerce must stay standard-library only: %s imports %s", file, p)
			}
		}
	}
}
