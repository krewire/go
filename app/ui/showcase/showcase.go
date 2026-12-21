package showcase

import (
	"context"

	"pkg.krewire.com/go/ui/node"
)

// RenderBanner renders a futuristic Krewire UI HUD card banner.
func RenderBanner(title string) string {
	card := node.Card(
		node.CardProps{Class: "kui-card card"},
		node.Element("div", node.Attrs{"class": "kui-flex kui-items-center kui-gap-2"},
			node.Element("span", node.Attrs{"class": "kui-badge kui-badge-info"}, node.Text("HUD")),
			node.Element("strong", nil, node.Text(title)),
		),
	)
	html, err := card.RenderHTML(context.Background())
	if err != nil {
		return ""
	}
	return string(html)
}
