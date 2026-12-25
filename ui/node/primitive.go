package node

import (
	"fmt"
	"strings"
)

// ButtonProps defines options for a Button component.
type ButtonProps struct {
	Variant  Variant // primary, secondary, outline, ghost, error, default
	Size     Size    // sm, md, lg
	Type     string  // button, submit, reset
	Disabled bool    // disabled state
	URL      string  // if provided, renders an <a> anchor styled as button
	Icon     string  // leading raw SVG or text icon
	OnClick  string  // client-side handler or action attribute
	Class    string
	Attrs    Attrs
}

// Button renders a clickable button or anchor link.
func Button(props ButtonProps, children ...Node) Node {
	var tag string
	attrs := make(Attrs)
	for k, v := range props.Attrs {
		attrs[k] = v
	}

	classes := []string{"btn"}
	switch props.Variant {
	case VariantPrimary:
		classes = append(classes, "btn-primary")
	case VariantSecondary:
		classes = append(classes, "btn-secondary")
	case VariantOutline:
		classes = append(classes, "btn-outline")
	case VariantGhost:
		classes = append(classes, "btn-ghost")
	case VariantError:
		classes = append(classes, "btn-error")
	case VariantSuccess:
		classes = append(classes, "btn-success")
	default:
		classes = append(classes, "btn-default")
	}

	switch props.Size {
	case SizeSmall:
		classes = append(classes, "btn-sm")
	case SizeLarge:
		classes = append(classes, "btn-lg")
	default:
		classes = append(classes, "btn-md")
	}

	if props.Class != "" {
		classes = append(classes, props.Class)
	}
	attrs["class"] = ClassNames(classes...)

	var content []Node
	if props.Icon != "" {
		content = append(content, RawHTML(props.Icon))
	}
	content = append(content, children...)

	if props.URL != "" {
		tag = "a"
		attrs["href"] = SafeURL(props.URL)
		if props.Disabled {
			attrs["aria-disabled"] = "true"
			attrs["tabindex"] = "-1"
		}
	} else {
		tag = "button"
		btnType := props.Type
		if btnType == "" {
			btnType = "button"
		}
		attrs["type"] = btnType
		if props.Disabled {
			attrs["disabled"] = true
		}
	}

	if props.OnClick != "" {
		attrs["onclick"] = props.OnClick
	}

	return Element(tag, attrs, content...)
}

// InputProps defines options for an Input field.
type InputProps struct {
	Type        InputType // text, email, password, etc.
	Name        string
	Value       string
	Placeholder string
	Required    bool
	Disabled    bool
	ReadOnly    bool
	AutoFocus   bool
	Class       string
	Attrs       Attrs
}

// Input renders an HTML form input element.
func Input(props InputProps) Node {
	attrs := make(Attrs)
	for k, v := range props.Attrs {
		attrs[k] = v
	}

	inputType := string(props.Type)
	if inputType == "" {
		inputType = string(InputText)
	}
	attrs["type"] = inputType

	if props.Name != "" {
		attrs["name"] = props.Name
	}
	if props.Value != "" {
		attrs["value"] = props.Value
	}
	if props.Placeholder != "" {
		attrs["placeholder"] = props.Placeholder
	}
	if props.Required {
		attrs["required"] = true
	}
	if props.Disabled {
		attrs["disabled"] = true
	}
	if props.ReadOnly {
		attrs["readonly"] = true
	}
	if props.AutoFocus {
		attrs["autofocus"] = true
	}

	classes := []string{"input"}
	if props.Class != "" {
		classes = append(classes, props.Class)
	}
	attrs["class"] = ClassNames(classes...)

	return Element("input", attrs)
}

// HeadingProps defines options for a Heading element.
type HeadingProps struct {
	Level HeadingLevel // 1–6 (defaults to 1)
	Class string
	Attrs Attrs
}

// Heading renders a semantic HTML heading element (h1 to h6).
func Heading(props HeadingProps, children ...Node) Node {
	level := int(props.Level)
	if level < 1 || level > 6 {
		level = 1
	}
	tag := fmt.Sprintf("h%d", level)

	attrs := make(Attrs)
	for k, v := range props.Attrs {
		attrs[k] = v
	}

	classes := []string{fmt.Sprintf("heading-%d", level)}
	if props.Class != "" {
		classes = append(classes, props.Class)
	}
	attrs["class"] = ClassNames(classes...)

	return Element(tag, attrs, children...)
}

// TextProps defines options for text paragraphs or spans.
type TextProps struct {
	Tag   string // p, span, div (defaults to p)
	Muted bool
	Bold  bool
	Class string
	Attrs Attrs
}

// Paragraph renders a styled text element.
func Paragraph(props TextProps, children ...Node) Node {
	tag := strings.TrimSpace(props.Tag)
	if tag == "" {
		tag = "p"
	}

	attrs := make(Attrs)
	for k, v := range props.Attrs {
		attrs[k] = v
	}

	var classes []string
	if props.Muted {
		classes = append(classes, "text-muted")
	}
	if props.Bold {
		classes = append(classes, "font-bold")
	}
	if props.Class != "" {
		classes = append(classes, props.Class)
	}
	if len(classes) > 0 {
		attrs["class"] = ClassNames(classes...)
	}

	return Element(tag, attrs, children...)
}

// BadgeProps defines options for a Badge component.
type BadgeProps struct {
	Variant Variant // default, primary, secondary, success, error, warning
	Size    Size    // sm, md, lg
	Class   string
	Attrs   Attrs
}

// Badge renders an inline tag or badge indicator.
func Badge(props BadgeProps, children ...Node) Node {
	attrs := make(Attrs)
	for k, v := range props.Attrs {
		attrs[k] = v
	}

	classes := []string{"badge"}
	switch props.Variant {
	case VariantPrimary:
		classes = append(classes, "badge-primary")
	case VariantSecondary:
		classes = append(classes, "badge-secondary")
	case VariantSuccess:
		classes = append(classes, "badge-success")
	case VariantError:
		classes = append(classes, "badge-error")
	case VariantWarning:
		classes = append(classes, "badge-warning")
	default:
		classes = append(classes, "badge-default")
	}

	if props.Size == SizeSmall {
		classes = append(classes, "badge-sm")
	} else if props.Size == SizeLarge {
		classes = append(classes, "badge-lg")
	}

	if props.Class != "" {
		classes = append(classes, props.Class)
	}
	attrs["class"] = ClassNames(classes...)

	return Element("span", attrs, children...)
}
