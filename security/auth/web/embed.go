package web

import (
	"embed"
)

// WebFS embeds the canonical Krewire Auth UI layouts, pages, and public assets.
//
//go:embed layouts/* pages/* public/*
var WebFS embed.FS
