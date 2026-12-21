package styles

import (
	"reflect"
	"testing"
)

func TestThemeTokensAreDerivedFromCanonicalStylesheet(t *testing.T) {
	for name, theme := range map[string]ThemeTokens{"light": LightTheme, "dark": DarkTheme} {
		v := reflect.ValueOf(theme)
		for i := 0; i < v.NumField(); i++ {
			field := v.Type().Field(i).Name
			if v.Field(i).String() == "" {
				t.Errorf("%s theme token %s has no value in the canonical stylesheet", name, field)
			}
		}
	}
}

func TestThemeTokensDoNotDuplicateStylesheetValues(t *testing.T) {
	light := cssVars(cssThemeBlock(baseCSS, ":root"))
	if LightTheme.Primary != light["primary"] {
		t.Fatalf("primary token drifted: got %q, stylesheet has %q", LightTheme.Primary, light["primary"])
	}
	dark := cssVars(cssThemeBlock(baseCSS, `[data-theme="dark"]`))
	if DarkTheme.BG != dark["bg"] {
		t.Fatalf("dark background token drifted: got %q, stylesheet has %q", DarkTheme.BG, dark["bg"])
	}
}
