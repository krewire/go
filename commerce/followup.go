package commerce

import (
	"context"
	_ "embed"
	"encoding/json"
	"fmt"
	"net/url"
	"slices"
	"strings"
)

// MessageTemplate is a merchant-editable follow-up message (unpaid order,
// shipping update, thank-you note). Contexts fix the variables it may use.
type MessageTemplate struct {
	Key      string            `json:"key"`
	Name     string            `json:"name,omitempty"`
	Locale   string            `json:"locale,omitempty"`
	Contexts []TemplateContext `json:"contexts"`
	Body     string            `json:"body"`
}

// Compile parses the body for the template's contexts.
func (m MessageTemplate) Compile() *Template { return CompileTemplate(m.Body, m.Contexts...) }

// Validate is the save-time check: a snake_case key, known contexts, a
// body, and no unknown variable or unsupported syntax. Each problem is a
// FieldError on "body" whose message names the closest valid variable.
func (m MessageTemplate) Validate() error {
	var f fieldErrs
	if !codePattern.MatchString(m.Key) {
		f.add("key", "invalid", "must be snake_case")
	}
	if len(m.Contexts) == 0 {
		f.add("contexts", "required", fmt.Sprintf("choose from %v", TemplateContexts()))
	}
	for _, c := range m.Contexts {
		if !slices.Contains(TemplateContexts(), c) {
			f.add("contexts", "invalid", fmt.Sprintf("unknown context %q; choose from %v", c, TemplateContexts()))
		}
	}
	if strings.TrimSpace(m.Body) == "" {
		f.add("body", "required", "must not be empty")
	}
	for _, is := range m.Compile().Report().Issues {
		f.add("body", is.Code, fmt.Sprintf("line %d column %d: %s", is.Line, is.Column, is.Message))
	}
	return f.err()
}

//go:embed defaults/followups.json
var defaultFollowUps []byte

// DefaultFollowUpTemplates returns the English default follow-up templates
// (unpaid_order, shipping_update, thank_you) as editable data; each call
// returns a fresh copy.
func DefaultFollowUpTemplates() []MessageTemplate {
	var out []MessageTemplate
	if err := json.Unmarshal(defaultFollowUps, &out); err != nil {
		panic("commerce: embedded follow-up templates: " + err.Error())
	}
	return out
}

// WaMeLink returns a https://wa.me link that opens WhatsApp with text
// addressed to phone. The phone is normalised with NormalizePhone (08… and
// +62… become 62…, without the "+") and the text is percent-encoded
// (spaces as %20, newlines as %0A, emoji as UTF-8), so a value inside the
// text can never add query parameters or change the URL. Empty text gives
// a link without ?text.
func WaMeLink(phone, text string) (string, error) {
	p, err := NormalizePhone(phone)
	if err != nil {
		return "", err
	}
	link := "https://wa.me/" + strings.TrimPrefix(p, "+")
	if text != "" {
		link += "?text=" + strings.ReplaceAll(url.QueryEscape(text), "+", "%20")
	}
	return link, nil
}

// SampleTemplateValues returns sample data for every variable, for previews.
func SampleTemplateValues() map[string]string {
	return map[string]string{
		"order_id": "ORD-1042", "order_status": "pending_payment", "order_date": "2026-12-11", "item_count": "2",
		"total": "IDR 150000", "courier": "JNE", "tracking_number": "JNE0123456789",
		"buyer_name": "Siti Aminah", "buyer_first_name": "Siti", "buyer_phone": "+6281234567890",
		"buyer_email": "siti@example.com", "store_name": "Toko Contoh", "store_phone": "+6281100001111",
		"store_url": "https://store.example.com", "product_name": "Batik Shirt", "variant_name": "L / Blue",
		"product_url": "https://store.example.com/p/batik-shirt", "payment_url": "https://pay.example.com/i/ORD-1042",
		"payment_expires_at": "2026-12-12 10:00",
	}
}

// TemplatePreview is a rendered preview with its validation report.
type TemplatePreview struct {
	Report TemplateReport    `json:"report"`
	Text   string            `json:"text"`
	HTML   string            `json:"html"`
	WaMe   string            `json:"wa_me,omitempty"`
	Values map[string]string `json:"values"`
}

// PreviewTemplate renders m with values (nil: SampleTemplateValues) as text
// and HTML, keeping unknown variables literally, and builds a wa.me link
// when phone is set. It sends nothing; agents use it to show a merchant
// exactly what a follow-up will look like.
func PreviewTemplate(m MessageTemplate, values map[string]string, phone string) (TemplatePreview, error) {
	if values == nil {
		values = SampleTemplateValues()
	}
	t := m.Compile()
	p := TemplatePreview{Report: t.Report(), Values: values}
	p.Text, _ = t.Render(values, RenderOptions{})
	p.HTML, _ = t.Render(values, RenderOptions{Format: FormatHTML})
	if phone != "" {
		var err error
		if p.WaMe, err = WaMeLink(phone, p.Text); err != nil {
			return p, err
		}
	}
	return p, nil
}

// Channel is a follow-up channel.
type Channel string

const (
	ChannelWhatsApp Channel = "whatsapp"
	ChannelEmail    Channel = "email"
)

// OutboundMessage is a finished follow-up ready for a MessageSender.
type OutboundMessage struct {
	Channel     Channel `json:"channel"`
	To          string  `json:"to"`
	TemplateKey string  `json:"template_key,omitempty"`
	Text        string  `json:"text"`
	HTML        string  `json:"html,omitempty"`
}

// BuildFollowUp renders m strictly (FailOnUnknown: an automated message
// never goes out with a placeholder in it) for a recipient: an E.164 phone
// for WhatsApp, an email address (with an HTML part) for email.
func BuildFollowUp(m MessageTemplate, values map[string]string, ch Channel, to string) (OutboundMessage, error) {
	if err := m.Validate(); err != nil {
		return OutboundMessage{}, err
	}
	msg := OutboundMessage{Channel: ch, TemplateKey: m.Key}
	var err error
	switch ch {
	case ChannelWhatsApp:
		msg.To, err = NormalizePhone(to)
	case ChannelEmail:
		if msg.To, err = NormalizeEmail(to); err == nil {
			msg.HTML, err = m.Compile().Render(values, RenderOptions{Format: FormatHTML, Unknown: FailOnUnknown})
		}
	default:
		var f fieldErrs
		f.add("channel", "invalid", "must be whatsapp or email")
		err = f.err()
	}
	if err != nil {
		return OutboundMessage{}, err
	}
	if msg.Text, err = m.Compile().Render(values, RenderOptions{Unknown: FailOnUnknown}); err != nil {
		return OutboundMessage{}, err
	}
	return msg, nil
}

// MessageSender delivers an OutboundMessage through an official channel,
// such as the WhatsApp Business Platform or an email provider. Core never
// sends anything and ships no sender: implementations live outside core,
// and unofficial WhatsApp clients must not be used.
type MessageSender interface {
	Send(ctx context.Context, msg OutboundMessage) error
}

// UnknownTemplateVariables lists variables in tpl outside HeadlineVariables,
// in order of first appearance.
func UnknownTemplateVariables(tpl string) []string {
	return CompileTemplate(tpl, ContextSuccess).Report().Unknown
}

// RenderTemplate renders a success headline or WhatsApp text (ContextSuccess)
// as plain text, keeping unknown variables and variables missing from vars
// literally, never blank. Values are not escaped; escape for the output.
func RenderTemplate(tpl string, vars map[string]string) string {
	s, _ := CompileTemplate(tpl, ContextSuccess).Render(vars, RenderOptions{})
	return s
}
