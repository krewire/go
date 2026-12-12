package commerce

import (
	"fmt"
	"net/url"
	"regexp"
	"slices"
	"strings"
)

// CheckoutLayout is the layout template of a product's checkout page.
type CheckoutLayout string

const (
	LayoutSummaryRight CheckoutLayout = "summary_right"
	LayoutSummaryLeft  CheckoutLayout = "summary_left"
	LayoutNoSidebar    CheckoutLayout = "no_sidebar"
)

// CheckoutSection names a section whose title the merchant can override.
type CheckoutSection string

const (
	SectionBuyer    CheckoutSection = "buyer"
	SectionItems    CheckoutSection = "items"
	SectionBumps    CheckoutSection = "bumps"
	SectionPayment  CheckoutSection = "payment"
	SectionSummary  CheckoutSection = "summary"
	SectionBenefits CheckoutSection = "benefits"
)

var checkoutSections = []CheckoutSection{SectionBuyer, SectionItems, SectionBumps, SectionPayment,
	SectionSummary, SectionBenefits}

// CheckoutDesign is the per-product look of the checkout page. Rendering is
// left to the UI; this is data plus validation.
type CheckoutDesign struct {
	Layout          CheckoutLayout             `json:"layout"`
	PrimaryColor    string                     `json:"primary_color,omitempty"`
	AccentColor     string                     `json:"accent_color,omitempty"`
	BackgroundColor string                     `json:"background_color,omitempty"`
	SectionTitles   map[CheckoutSection]string `json:"section_titles,omitempty"`
	// Benefits is the "What you get" list.
	Benefits []string `json:"benefits,omitempty"`
}

var hexColor = regexp.MustCompile(`^#[0-9A-Fa-f]{6}$`)

const (
	maxTitleLen   = 80
	maxBenefits   = 20
	maxBenefitLen = 200
)

// Validate checks layout, colours (#RRGGBB), section names and list sizes.
func (d CheckoutDesign) Validate() error {
	var f fieldErrs
	switch d.Layout {
	case LayoutSummaryRight, LayoutSummaryLeft, LayoutNoSidebar:
	default:
		f.add("layout", "invalid", "must be summary_right, summary_left or no_sidebar")
	}
	for name, c := range map[string]string{"primary_color": d.PrimaryColor, "accent_color": d.AccentColor,
		"background_color": d.BackgroundColor} {
		if c != "" && !hexColor.MatchString(c) {
			f.add(name, "invalid", "must be a #RRGGBB colour")
		}
	}
	for _, s := range sortedKeys(d.SectionTitles) {
		switch t := d.SectionTitles[s]; {
		case !slices.Contains(checkoutSections, s):
			f.add("section_titles."+string(s), "unknown", fmt.Sprintf("unknown section %q", s))
		case len(t) > maxTitleLen:
			f.add("section_titles."+string(s), "too_long", fmt.Sprintf("at most %d bytes", maxTitleLen))
		}
	}
	if len(d.Benefits) > maxBenefits {
		f.add("benefits", "too_many", fmt.Sprintf("at most %d items", maxBenefits))
	}
	for i, b := range d.Benefits {
		if strings.TrimSpace(b) == "" || len(b) > maxBenefitLen {
			f.add(fmt.Sprintf("benefits[%d]", i), "invalid", fmt.Sprintf("must be 1-%d bytes", maxBenefitLen))
		}
	}
	slices.SortStableFunc(f, func(a, b FieldError) int { return strings.Compare(a.Field, b.Field) })
	return f.err()
}

func sortedKeys[K ~string, V any](m map[K]V) []K {
	keys := make([]K, 0, len(m))
	for k := range m {
		keys = append(keys, k)
	}
	slices.Sort(keys)
	return keys
}

// SuccessMode is what happens after payment.
type SuccessMode string

const (
	SuccessPage     SuccessMode = "page"
	SuccessRedirect SuccessMode = "redirect"
	SuccessWhatsApp SuccessMode = "whatsapp"
)

// SuccessBehavior configures the post-payment step of a product. Headline and
// WhatsAppText may use the variables in HeadlineVariables.
type SuccessBehavior struct {
	Mode     SuccessMode `json:"mode"`
	Headline string      `json:"headline,omitempty"`
	VideoURL string      `json:"video_url,omitempty"`
	Note     string      `json:"note,omitempty"`
	// RedirectURL is used by SuccessRedirect.
	RedirectURL string `json:"redirect_url,omitempty"`
	// WhatsAppPhone and WhatsAppText are used by SuccessWhatsApp.
	WhatsAppPhone string `json:"whatsapp_phone,omitempty"`
	WhatsAppText  string `json:"whatsapp_text,omitempty"`
}

// Validate checks the mode's required fields, template variables and URLs.
// allowedSchemes is the redirect scheme allow-list; nil means https only.
func (s SuccessBehavior) Validate(allowedSchemes []string) error {
	var f fieldErrs
	switch s.Mode {
	case SuccessPage:
	case SuccessRedirect:
		if err := ValidateRedirectURL(s.RedirectURL, allowedSchemes); err != nil {
			f.add("redirect_url", "invalid", err.Error())
		}
	case SuccessWhatsApp:
		if !waDigits.MatchString(strings.TrimPrefix(s.WhatsAppPhone, "+")) {
			f.add("whatsapp_phone", "invalid", "must be an international number such as +6281234567890")
		}
	default:
		f.add("mode", "invalid", "must be page, redirect or whatsapp")
	}
	if s.VideoURL != "" {
		if err := ValidateRedirectURL(s.VideoURL, nil); err != nil {
			f.add("video_url", "invalid", err.Error())
		}
	}
	for name, tpl := range map[string]string{"headline": s.Headline, "whatsapp_text": s.WhatsAppText} {
		if unknown := UnknownTemplateVariables(tpl); len(unknown) > 0 {
			f.add(name, "unknown_variable", fmt.Sprintf("unknown variables %v; allowed: %v", unknown, HeadlineVariables))
		}
		for _, is := range CompileTemplate(tpl, ContextSuccess).Report().Issues {
			if is.Code == "unsupported_syntax" {
				f.add(name, is.Code, is.Raw+": "+is.Message)
			}
		}
	}
	slices.SortStableFunc(f, func(a, b FieldError) int { return strings.Compare(a.Field, b.Field) })
	return f.err()
}

var waDigits = regexp.MustCompile(`^[1-9][0-9]{7,14}$`)

// ValidateRedirectURL accepts only absolute URLs with a host whose scheme is
// in allowedSchemes (nil or empty means "https"). javascript:, data: and
// scheme-relative URLs are always rejected, so a success redirect cannot
// become an open redirect to script.
func ValidateRedirectURL(raw string, allowedSchemes []string) error {
	if len(allowedSchemes) == 0 {
		allowedSchemes = []string{"https"}
	}
	if raw == "" || strings.TrimSpace(raw) != raw || strings.ContainsAny(raw, "\\\x00\r\n\t") {
		return fmt.Errorf("redirect URL is empty or contains whitespace or control characters")
	}
	u, err := url.Parse(raw)
	if err != nil {
		return fmt.Errorf("redirect URL does not parse")
	}
	scheme := strings.ToLower(u.Scheme)
	if scheme == "javascript" || scheme == "data" || scheme == "vbscript" {
		return fmt.Errorf("redirect URL scheme %q is never allowed", scheme)
	}
	if !slices.Contains(allowedSchemes, scheme) {
		return fmt.Errorf("redirect URL scheme %q is not in the allow-list %v", scheme, allowedSchemes)
	}
	if u.Host == "" || u.Opaque != "" || u.User != nil {
		return fmt.Errorf("redirect URL must be absolute with a host and no credentials")
	}
	return nil
}

// HeadlineVariables is the fixed set of variables success headlines and
// WhatsApp texts may use, written {{name}} or { name } (ContextSuccess).
var HeadlineVariables = []string{"buyer_name", "buyer_first_name", "order_id", "product_name", "store_name", "total"}
