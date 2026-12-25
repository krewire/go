package styles

import "strings"

func resolveBaseUtility(cls string) string {
	// 0. Arbitrary bracket values must run before generic prefix matchers (e.g. grid-cols-[240px_1fr]).
	if strings.ContainsRune(cls, '[') && strings.HasSuffix(cls, "]") {
		if decl := resolveExtendedUtility(cls); decl != "" {
			return decl
		}
	}

	if decl := resolveLayoutUtility(cls); decl != "" {
		return decl
	}
	if decl := resolveVisualUtility(cls); decl != "" {
		return decl
	}
	if decl := resolveEffectsUtility(cls); decl != "" {
		return decl
	}

	if strings.Contains(cls, "/") {
		if decl := resolveColorOpacity(cls); decl != "" {
			return decl
		}
	}

	if decl := resolveExtendedUtility(cls); decl != "" {
		return decl
	}

	return ""
}
