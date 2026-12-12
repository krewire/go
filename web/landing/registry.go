package landing

import (
	"fmt"
	"sort"

	"github.com/krewire/krewire/web/pixel"
)

// Kind is the value kind of a prop.
type Kind int

const (
	// KindString is a single-line plain-text value.
	KindString Kind = iota
	// KindText is a multi-line plain-text value.
	KindText
	// KindRich is user-authored HTML; it is rendered only after the sanitizer
	// from krewire/ui#9 (widget.SanitizeHTML) has filtered it.
	KindRich
	// KindEnum is a string from a fixed list.
	KindEnum
	// KindBool is a boolean.
	KindBool
	// KindURL is a resource URL such as an image source: relative, http or
	// https only.
	KindURL
	// KindLink is a typed Link resolved at render time.
	KindLink
	// KindList is an array of objects described by Prop.Item.
	KindList
)

var kindNames = map[Kind]string{KindString: "string", KindText: "text", KindRich: "rich", KindEnum: "enum", KindBool: "bool", KindURL: "url", KindLink: "link", KindList: "list"}

func (k Kind) String() string { return kindNames[k] }

// Prop describes one allow-listed prop of a section type.
type Prop struct {
	Name        string
	Kind        Kind
	Description string
	Enum        []string
	Required    bool
	// Max is the maximum length of a string value, or the maximum number of
	// items of a List. Zero means the default limit.
	Max int
	// Item describes the fields of each List item.
	Item []Prop
	// As is the component prop the value is rendered into, when it differs
	// from Name (a Link named "link" renders as "href").
	As string
	// Pixel marks a string prop holding a public pixel ID of the platform;
	// it is validated against the platform's ID format.
	Pixel pixel.Platform
}

// Children says how a container passes its children to its component.
type Children int

const (
	// NoChildren marks a content section.
	NoChildren Children = iota
	// ChildrenBody renders all children into the component's body slot.
	ChildrenBody
	// ChildrenItems renders each child as one item (column, tab, slide)
	// with a label taken from the child's "label" prop.
	ChildrenItems
)

// SectionType is a registry entry: the section type, the ui component that
// renders it, its props allow-list and its child rules.
type SectionType struct {
	Type        string
	Component   string
	Description string
	Props       []Prop
	Children    Children
	// ChildType, when set, is the only type allowed as a direct child.
	ChildType string
	// Heading marks types with the heading and level props, which take part
	// in the heading-order check.
	Heading bool
}

// Registry maps section types to their components and validation rules.
type Registry struct {
	types map[string]*SectionType
	order []string
}

// NewRegistry builds a registry. Every type gets the common props spacing,
// background and width; id and visibility live on Section itself.
func NewRegistry(types ...SectionType) (*Registry, error) {
	r := &Registry{types: map[string]*SectionType{}}
	for _, t := range types {
		if t.Type == "" || t.Component == "" {
			return nil, fmt.Errorf("landing: section type needs Type and Component: %+v", t)
		}
		if _, dup := r.types[t.Type]; dup {
			return nil, fmt.Errorf("landing: duplicate section type %q", t.Type)
		}
		t := t
		props := append([]Prop(nil), commonProps...)
		if t.Heading {
			props = append(props, headingProps...)
		}
		t.Props = append(props, t.Props...)
		seen := map[string]bool{}
		for _, p := range t.Props {
			if seen[p.Name] {
				return nil, fmt.Errorf("landing: %s: duplicate prop %q", t.Type, p.Name)
			}
			seen[p.Name] = true
		}
		r.types[t.Type] = &t
		r.order = append(r.order, t.Type)
	}
	sort.Strings(r.order)
	return r, nil
}

// Lookup returns the registry entry of a section type.
func (r *Registry) Lookup(typ string) (*SectionType, bool) {
	t, ok := r.types[typ]
	return t, ok
}

// Types returns the registered section types, sorted.
func (r *Registry) Types() []string { return append([]string(nil), r.order...) }

// Prop returns the spec of a prop of the type.
func (t *SectionType) Prop(name string) (Prop, bool) {
	for _, p := range t.Props {
		if p.Name == name {
			return p, true
		}
	}
	return Prop{}, false
}

var (
	commonProps = []Prop{
		{Name: "spacing", Kind: KindEnum, Enum: []string{"none", "sm", "md", "lg", "xl"}, Description: "Vertical padding."},
		{Name: "background", Kind: KindEnum, Enum: []string{"subtle", "muted", "primary", "dark"}, Description: "Background design token."},
		{Name: "width", Kind: KindEnum, Enum: []string{"narrow", "wide", "full"}, Description: "Content width; empty inherits the page and store default."},
	}
	headingProps = []Prop{
		{Name: "heading", Kind: KindString, Max: 200, Description: "Section heading."},
		{Name: "level", Kind: KindEnum, Enum: []string{"1", "2", "3", "4"}, Description: "Heading level (default 2); one h1 per page and no skipped levels."},
	}
	align = Prop{Name: "align", Kind: KindEnum, Enum: []string{"left", "center", "right"}, Description: "Horizontal alignment."}
	cols  = Prop{Name: "cols", Kind: KindEnum, Enum: []string{"2", "3", "4"}, Description: "Columns from the breakpoint up."}
	label = func(desc string) Prop { return Prop{Name: "label", Kind: KindString, Max: 120, Description: desc} }
	// tracking are the event attributes of buttons and forms
	// (krewire/krewire#845). Empty pixel IDs inherit the page, then the
	// store default.
	tracking = []Prop{
		{Name: "event", Kind: KindEnum, Enum: elementEvents(), Description: "Tracking event fired on click or submit, mapped to each platform's event name."},
		{Name: "pixelMeta", Kind: KindString, Max: 64, Pixel: pixel.Meta, Description: "Meta Pixel ID for this element; empty inherits the page, then the store."},
		{Name: "pixelTiktok", Kind: KindString, Max: 64, Pixel: pixel.TikTok, Description: "TikTok Pixel ID for this element; empty inherits the page, then the store."},
		{Name: "pixelGoogleAds", Kind: KindString, Max: 100, Pixel: pixel.GoogleAds, Description: "Google Ads AW-ID/LABEL for this element; empty inherits the page, then the store."},
	}
	link = func(as string, required bool) Prop {
		return Prop{Name: "link", Kind: KindLink, As: as, Required: required, Description: "Typed link: home, page, product, category or a manual url."}
	}
)

// DefaultSectionTypes is the catalog of section types backed by the
// krewire/ui landing components.
var DefaultSectionTypes = []SectionType{
	{Type: "text", Component: "SectionText", Heading: true, Description: "Heading and rich text.", Props: []Prop{
		{Name: "text", Kind: KindRich, Max: 20000, Description: "Rich text, sanitized before rendering."}, align}},
	{Type: "buttons", Component: "SectionButtons", Description: "Call-to-action buttons.", Props: []Prop{
		{Name: "items", Kind: KindList, Required: true, Max: 6, Description: "Buttons in order.", Item: append([]Prop{
			{Name: "label", Kind: KindString, Required: true, Max: 80, Description: "Button text."},
			link("href", true),
			{Name: "variant", Kind: KindEnum, Enum: []string{"primary", "secondary", "ghost"}, Description: "Button style."},
			{Name: "newTab", Kind: KindBool, Description: "Open in a new tab."}}, tracking...)},
		align, label("Accessible name of the group.")}},
	{Type: "quote", Component: "SectionQuote", Description: "Pull quote.", Props: []Prop{
		{Name: "quote", Kind: KindText, Required: true, Max: 2000, Description: "Quoted text."},
		{Name: "author", Kind: KindString, Max: 120, Description: "Who said it."},
		{Name: "source", Kind: KindString, Max: 200, Description: "Role, company or source."}, align}},
	{Type: "order_form", Component: "SectionOrderForm", Heading: true, Description: "Order form posted to the store.", Props: append([]Prop{
		{Name: "text", Kind: KindText, Max: 2000, Description: "Intro text."},
		{Name: "product", Kind: KindString, Max: 120, Description: "Fixed product id."},
		{Name: "productLabel", Kind: KindString, Max: 120, Description: "Label of the product select."},
		{Name: "products", Kind: KindList, Max: 50, Description: "Product options.", Item: []Prop{
			{Name: "value", Kind: KindString, Required: true, Max: 120, Description: "Option value."},
			{Name: "label", Kind: KindString, Required: true, Max: 200, Description: "Option text."}}},
		{Name: "fields", Kind: KindList, Max: 6, Description: "Customer fields in order.", Item: []Prop{
			{Name: "name", Kind: KindEnum, Required: true, Enum: []string{"name", "email", "phone", "address", "quantity", "note"}, Description: "Field kind."},
			{Name: "label", Kind: KindString, Required: true, Max: 120, Description: "Visible label."},
			{Name: "required", Kind: KindBool, Description: "Required field."}}},
		{Name: "submitLabel", Kind: KindString, Max: 80, Description: "Submit button text."}}, tracking...)},
	{Type: "spacer", Component: "SectionSpacer", Description: "Vertical space.", Props: []Prop{
		{Name: "size", Kind: KindEnum, Enum: []string{"sm", "md", "lg", "xl"}, Description: "Height."}}},
	{Type: "divider", Component: "SectionDivider", Description: "Horizontal rule.", Props: []Prop{
		{Name: "variant", Kind: KindEnum, Enum: []string{"solid", "dashed", "dotted"}, Description: "Line style."}}},
	{Type: "feature_list", Component: "SectionFeatureList", Heading: true, Description: "Feature grid.", Props: []Prop{cols,
		{Name: "items", Kind: KindList, Required: true, Max: 24, Description: "Features.", Item: []Prop{
			{Name: "icon", Kind: KindString, Max: 8, Description: "Decorative icon text or emoji."},
			{Name: "title", Kind: KindString, Required: true, Max: 120, Description: "Feature title."},
			{Name: "text", Kind: KindText, Max: 1000, Description: "Feature text."}}}}},
	{Type: "image_list", Component: "SectionImageList", Heading: true, Description: "Image grid.", Props: []Prop{cols,
		{Name: "items", Kind: KindList, Required: true, Max: 48, Description: "Images; alt is required (empty only for decorative images).", Item: []Prop{
			{Name: "src", Kind: KindURL, Required: true, Description: "Image URL."},
			{Name: "alt", Kind: KindString, Required: true, Max: 300, Description: "Alternative text."},
			{Name: "caption", Kind: KindString, Max: 300, Description: "Caption."},
			link("href", false)}}}},
	{Type: "faq", Component: "SectionFAQ", Heading: true, Description: "Searchable FAQ.", Props: []Prop{
		{Name: "searchLabel", Kind: KindString, Max: 80, Description: "Search box label."},
		{Name: "emptyText", Kind: KindString, Max: 200, Description: "Text when nothing matches."},
		{Name: "items", Kind: KindList, Required: true, Max: 100, Description: "Questions.", Item: []Prop{
			{Name: "question", Kind: KindString, Required: true, Max: 300, Description: "Question."},
			{Name: "answer", Kind: KindRich, Required: true, Max: 10000, Description: "Answer, sanitized."},
			{Name: "open", Kind: KindBool, Description: "Start expanded."}}}}},
	{Type: "testimonials", Component: "SectionTestimonials", Heading: true, Description: "Testimonial cards.", Props: []Prop{cols,
		{Name: "items", Kind: KindList, Required: true, Max: 24, Description: "Testimonials.", Item: []Prop{
			{Name: "quote", Kind: KindText, Required: true, Max: 2000, Description: "Quote."},
			{Name: "name", Kind: KindString, Required: true, Max: 120, Description: "Customer name."},
			{Name: "role", Kind: KindString, Max: 120, Description: "Role or city."},
			{Name: "avatar", Kind: KindURL, Description: "Avatar image URL."},
			{Name: "avatarAlt", Kind: KindString, Max: 300, Description: "Avatar alternative text."}}}}},
	{Type: "text_image", Component: "SectionTextImage", Heading: true, Description: "Text beside an image.", Props: []Prop{
		{Name: "text", Kind: KindRich, Max: 20000, Description: "Rich text, sanitized."},
		{Name: "image", Kind: KindURL, Description: "Image URL."},
		{Name: "alt", Kind: KindString, Max: 300, Description: "Alternative text; required with image."},
		{Name: "imagePosition", Kind: KindEnum, Enum: []string{"left", "right"}, Description: "Image side."},
		{Name: "buttonLabel", Kind: KindString, Max: 80, Description: "Call-to-action text."},
		link("buttonHref", false)}},
	{Type: "nav", Component: "SectionNav", Description: "Navigation links.", Props: []Prop{
		label("Accessible name of the navigation."), align,
		{Name: "items", Kind: KindList, Required: true, Max: 12, Description: "Links.", Item: []Prop{
			{Name: "label", Kind: KindString, Required: true, Max: 80, Description: "Link text."},
			link("href", true)}}}},
	{Type: "curtain", Component: "SectionCurtain", Children: ChildrenBody, Description: "Collapsible reveal of text and nested sections.", Props: []Prop{
		label("Summary text that toggles the curtain."),
		{Name: "open", Kind: KindBool, Description: "Start expanded."},
		{Name: "text", Kind: KindRich, Max: 20000, Description: "Rich text shown when there are no children."}}},
	{Type: "frame", Component: "SectionFrame", Heading: true, Children: ChildrenBody, Description: "Bordered container.", Props: []Prop{
		{Name: "variant", Kind: KindEnum, Enum: []string{"shadow", "plain"}, Description: "Frame style."}}},
	{Type: "group", Component: "SectionGroup", Children: ChildrenBody, Description: "Plain container; the pane of columns, tabs and carousels.", Props: []Prop{
		label("Tab or slide label when the group is a pane.")}},
	{Type: "columns", Component: "SectionColumns", Children: ChildrenItems, ChildType: "group", Description: "Responsive columns; each child group is a column.", Props: []Prop{cols,
		{Name: "gap", Kind: KindEnum, Enum: []string{"sm", "md", "lg"}, Description: "Column gap."},
		{Name: "align", Kind: KindEnum, Enum: []string{"start", "center"}, Description: "Vertical alignment."}}},
	{Type: "tabs", Component: "SectionTabs", Children: ChildrenItems, ChildType: "group", Description: "Tabs; each child group is a tab labelled by its label prop.", Props: []Prop{
		label("Accessible name of the tab list.")}},
	{Type: "carousel", Component: "SectionCarousel", Children: ChildrenItems, ChildType: "group", Description: "Carousel; each child group is a slide.", Props: []Prop{
		label("Accessible name of the carousel.")}},
	{Type: "template", Component: "SectionTemplate", Description: "A reusable saved block, resolved through a TemplateStore.", Props: []Prop{
		{Name: "templateId", Kind: KindString, Required: true, Max: 64, Description: "Id of the saved block."}}},
}

func elementEvents() []string {
	out := make([]string, len(pixel.ElementEvents))
	for i, e := range pixel.ElementEvents {
		out[i] = string(e)
	}
	return out
}

// DefaultRegistry returns a registry of DefaultSectionTypes.
func DefaultRegistry() *Registry {
	r, err := NewRegistry(DefaultSectionTypes...)
	if err != nil {
		panic(err)
	}
	return r
}
