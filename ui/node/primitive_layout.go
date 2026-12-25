package node

// CardProps defines options for Card component.
type CardProps struct {
	Title    string
	Subtitle string
	Variant  Variant
	Slots    SlotMap // named slots: "header", "footer", "actions"
	Class    string
	Attrs    Attrs
}

// Card renders a container card with optional header, footer, and body slots.
func Card(props CardProps, children ...Node) Node {
	attrs := make(Attrs)
	for k, v := range props.Attrs {
		attrs[k] = v
	}

	classes := []string{"card"}
	if props.Class != "" {
		classes = append(classes, props.Class)
	}
	attrs["class"] = ClassNames(classes...)

	var cardContent []Node

	// Header
	headerSlot := Slot("header")
	if props.Title != "" || props.Subtitle != "" {
		var headerNodes []Node
		if props.Title != "" {
			headerNodes = append(headerNodes, Heading(HeadingProps{Level: 3}, Text(props.Title)))
		}
		if props.Subtitle != "" {
			headerNodes = append(headerNodes, Paragraph(TextProps{Muted: true}, Text(props.Subtitle)))
		}
		headerSlot = Slot("header", Element("div", Attrs{"class": "card-header"}, headerNodes...))
	}
	cardContent = append(cardContent, headerSlot)

	// Body / default slot
	if len(children) > 0 {
		cardContent = append(cardContent, Element("div", Attrs{"class": "card-body"}, children...))
	} else {
		cardContent = append(cardContent, Slot("default"))
	}

	// Footer slot
	cardContent = append(cardContent, Slot("footer"))

	nodeTree := Element("div", attrs, cardContent...)
	if len(props.Slots) > 0 {
		return WithSlots(nodeTree, props.Slots)
	}
	return nodeTree
}

// AlertProps defines options for an Alert box.
type AlertProps struct {
	Variant     Variant // error, warning, success, info, default
	Title       string
	Dismissible bool
	Class       string
	Attrs       Attrs
}

// Alert renders an alert message box.
func Alert(props AlertProps, children ...Node) Node {
	attrs := make(Attrs)
	for k, v := range props.Attrs {
		attrs[k] = v
	}

	classes := []string{"alert"}
	switch props.Variant {
	case VariantError:
		classes = append(classes, "alert-error")
	case VariantWarning:
		classes = append(classes, "alert-warning")
	case VariantSuccess:
		classes = append(classes, "alert-success")
	case VariantInfo:
		classes = append(classes, "alert-info")
	default:
		classes = append(classes, "alert-default")
	}

	if props.Class != "" {
		classes = append(classes, props.Class)
	}
	attrs["class"] = ClassNames(classes...)
	attrs["role"] = "alert"

	var content []Node
	if props.Title != "" {
		content = append(content, Element("strong", Attrs{"class": "alert-title"}, Text(props.Title)))
	}
	content = append(content, children...)

	return Element("div", attrs, content...)
}

// DividerProps defines options for a Divider line.
type DividerProps struct {
	Label    string
	Vertical bool
	Class    string
	Attrs    Attrs
}

// Divider renders a horizontal or vertical rule with optional text label.
func Divider(props DividerProps) Node {
	attrs := make(Attrs)
	for k, v := range props.Attrs {
		attrs[k] = v
	}

	if props.Vertical {
		classes := []string{"divider-v"}
		if props.Class != "" {
			classes = append(classes, props.Class)
		}
		attrs["class"] = ClassNames(classes...)
		attrs["role"] = "separator"
		attrs["aria-orientation"] = "vertical"
		return Element("div", attrs)
	}

	if props.Label != "" {
		classes := []string{"divider-with-label"}
		if props.Class != "" {
			classes = append(classes, props.Class)
		}
		attrs["class"] = ClassNames(classes...)
		attrs["role"] = "separator"
		return Element("div", attrs,
			Element("span", Attrs{"class": "divider-line"}),
			Element("span", Attrs{"class": "divider-text"}, Text(props.Label)),
			Element("span", Attrs{"class": "divider-line"}),
		)
	}

	classes := []string{"divider"}
	if props.Class != "" {
		classes = append(classes, props.Class)
	}
	attrs["class"] = ClassNames(classes...)
	return Element("hr", attrs)
}

// ModalProps defines options for a dialog modal.
type ModalProps struct {
	ID    string
	Title string
	Open  bool
	Slots SlotMap // "footer", "body"
	Class string
	Attrs Attrs
}

// Modal renders a dialog or modal window.
func Modal(props ModalProps, children ...Node) Node {
	attrs := make(Attrs)
	for k, v := range props.Attrs {
		attrs[k] = v
	}

	if props.ID != "" {
		attrs["id"] = props.ID
	}
	if props.Open {
		attrs["open"] = true
	}

	classes := []string{"modal"}
	if props.Class != "" {
		classes = append(classes, props.Class)
	}
	attrs["class"] = ClassNames(classes...)

	var modalBox []Node
	if props.Title != "" {
		modalBox = append(modalBox, Element("div", Attrs{"class": "modal-header"},
			Heading(HeadingProps{Level: 3}, Text(props.Title)),
		))
	}

	if len(children) > 0 {
		modalBox = append(modalBox, Element("div", Attrs{"class": "modal-body"}, children...))
	} else {
		modalBox = append(modalBox, Slot("default"))
	}

	modalBox = append(modalBox, Slot("footer"))

	box := Element("div", Attrs{"class": "modal-box"}, modalBox...)
	tree := Element("dialog", attrs, box)

	if len(props.Slots) > 0 {
		return WithSlots(tree, props.Slots)
	}
	return tree
}

// TableProps defines options for a Table component.
type TableProps struct {
	Headers   []string
	Rows      [][]Node
	Striped   bool
	Hoverable bool
	Class     string
	Attrs     Attrs
}

// Table renders an HTML <table> with structured headers and rows.
func Table(props TableProps) Node {
	attrs := make(Attrs)
	for k, v := range props.Attrs {
		attrs[k] = v
	}

	classes := []string{"table"}
	if props.Striped {
		classes = append(classes, "table-striped")
	}
	if props.Hoverable {
		classes = append(classes, "table-hover")
	}
	if props.Class != "" {
		classes = append(classes, props.Class)
	}
	attrs["class"] = ClassNames(classes...)

	var tableChildren []Node

	if len(props.Headers) > 0 {
		var headerCells []Node
		for _, h := range props.Headers {
			headerCells = append(headerCells, Element("th", nil, Text(h)))
		}
		tableChildren = append(tableChildren,
			Element("thead", nil, Element("tr", nil, headerCells...)),
		)
	}

	var rowNodes []Node
	for _, row := range props.Rows {
		var cells []Node
		for _, cell := range row {
			cells = append(cells, Element("td", nil, cell))
		}
		rowNodes = append(rowNodes, Element("tr", nil, cells...))
	}
	tableChildren = append(tableChildren, Element("tbody", nil, rowNodes...))

	return Element("table", attrs, tableChildren...)
}
