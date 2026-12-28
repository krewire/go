package book

import (
	"html/template"

	ui "github.com/krewire/ui/web/core"
)

// ThemeModeVarsCSS and ThemeToggleCSS are now unified in github.com/krewire/ui/css
// so Books/Docs share one canonical stylesheet without duplication.
const ThemeModeVarsCSS = ""
const ThemeToggleCSS = ""

type Color = ui.Color

type Palette = ui.Palette

var DefaultLightPalette = ui.DefaultLightPalette

var DefaultDarkPalette = ui.DefaultDarkPalette

type Theme struct {
	StorageKey string
	Default    string
	Light      Palette
	Dark       Palette
}

// DefaultTheme returns a Theme configured for automatic light/dark switching.
func DefaultTheme() *Theme {
	return &Theme{
		Default: "auto",
		Light:   DefaultLightPalette,
		Dark:    DefaultDarkPalette,
	}
}

func (t Theme) toUI() ui.Theme {
	return ui.Theme{
		StorageKey: t.StorageKey,
		Default:    t.Default,
		Light:      t.Light,
		Dark:       t.Dark,
	}
}

func (t Theme) Style() template.CSS {
	return t.toUI().Style()
}

func (t Theme) Script() template.HTML {
	return t.toUI().Script()
}

func (t Theme) Button() template.HTML {
	return t.toUI().Button()
}
