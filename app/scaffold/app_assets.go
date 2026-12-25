package scaffold

func publicCssTemplate() string {
	return `/* extra application styles */
`
}

func publicJsTemplate() string {
	return `console.log("krewire app loaded");
`
}

func assetsEmbedTemplate() string {
	return `// Package public embeds static assets served from /assets.
package public

import "embed"

//go:embed assets
var Files embed.FS
`
}
