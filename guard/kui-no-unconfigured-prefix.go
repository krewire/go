package guard

// Rule forbids hardcoded kui- or data-kui- prefixes in default UI components and styles.
var Rule = struct {
	ID          string
	Description string
	Pattern     string
	Include     []string
	Exclude     []string
	Severity    string
	Message     string
}{
	ID:          "KUI-NO-UNCONFIGURED-PREFIX",
	Description: "Forbid hardcoded kui- or data-kui- prefixes in default UI components and styles",
	Pattern:     `(data-kui-|\bkui-)`,
	Include:     []string{"*.kiw", "*.css", "*.html"},
	Exclude:     []string{"guard/*", "krewire.yaml"},
	Severity:    "error",
	Message:     "Do not hardcode kui- or data-kui- prefix; default UI output must be prefix-free unless configured in krewire.yaml.",
}
