package styles

import (
	"os"
	"path/filepath"
	"strings"
)

// DetectTailwind reports whether dir appears to use Tailwind CSS v3 or v4.
func DetectTailwind(dir string) bool {
	for _, name := range []string{"tailwind.config.js", "tailwind.config.cjs", "tailwind.config.mjs", "tailwind.config.ts"} {
		if _, err := os.Stat(filepath.Join(dir, name)); err == nil {
			return true
		}
	}
	for _, cssPath := range []string{"public/app.css", "public/styles.css", "styles/app.css", "assets/app.css", "app.css"} {
		data, err := os.ReadFile(filepath.Join(dir, cssPath))
		if err == nil && strings.Contains(string(data), `@import "tailwindcss"`) {
			return true
		}
	}
	return false
}
