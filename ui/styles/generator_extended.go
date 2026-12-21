package styles

import (
	"fmt"
	"strconv"
	"strings"
)

func resolveExtendedUtility(cls string) string {
	switch cls {
	case "sr-only":
		return "position: absolute; width: 1px; height: 1px; padding: 0; margin: -1px; overflow: hidden; clip: rect(0, 0, 0, 0); white-space: nowrap; border-width: 0;"
	case "not-sr-only":
		return "position: static; width: auto; height: auto; padding: 0; margin: 0; overflow: visible; clip: auto; white-space: normal;"
	case "italic":
		return "font-style: italic;"
	case "not-italic":
		return "font-style: normal;"
	case "tabular-nums":
		return "font-variant-numeric: tabular-nums;"
	case "lining-nums":
		return "font-variant-numeric: lining-nums;"
	case "bg-clip-text":
		return "-webkit-background-clip: text; background-clip: text;"
	case "scroll-smooth":
		return "scroll-behavior: smooth;"
	case "fill-current":
		return "fill: currentColor;"
	case "stroke-current":
		return "stroke: currentColor;"
	case "appearance-none":
		return "appearance: none; -webkit-appearance: none;"
	case "resize-none":
		return "resize: none;"
	case "resize-y":
		return "resize: vertical;"
	case "resize-x":
		return "resize: horizontal;"
	case "border-x":
		return "border-left: 1px solid var(--border); border-right: 1px solid var(--border);"
	case "border-y":
		return "border-top: 1px solid var(--border); border-bottom: 1px solid var(--border);"
	case "divide-border":
		return "border-color: var(--border);"
	case "place-items-center":
		return "place-items: center;"
	case "place-items-start":
		return "place-items: start;"
	case "place-items-end":
		return "place-items: end;"
	case "place-content-center":
		return "place-content: center;"
	case "grid-flow-col":
		return "grid-auto-flow: column;"
	case "grid-flow-row":
		return "grid-auto-flow: row;"
	case "grid-flow-dense":
		return "grid-auto-flow: dense;"
	case "auto-rows-fr":
		return "grid-auto-rows: minmax(0, 1fr);"
	case "auto-rows-auto":
		return "grid-auto-rows: auto;"
	case "auto-cols-fr":
		return "grid-auto-columns: minmax(0, 1fr);"
	case "shadow-glow-primary":
		return "box-shadow: var(--kui-glow-primary, 0 0 24px rgba(57, 211, 83, 0.28));"
	case "shadow-glow-secondary":
		return "box-shadow: var(--kui-glow-secondary, 0 0 24px rgba(57, 211, 83, 0.24));"
	case "bg-gradient-to-r":
		return "background-image: linear-gradient(to right, var(--kui-grad-from, var(--primary)), var(--kui-grad-to, var(--secondary)));"
	case "bg-gradient-to-l":
		return "background-image: linear-gradient(to left, var(--kui-grad-from, var(--primary)), var(--kui-grad-to, var(--secondary)));"
	case "bg-gradient-to-b":
		return "background-image: linear-gradient(to bottom, var(--kui-grad-from, var(--primary)), var(--kui-grad-to, var(--secondary)));"
	case "bg-gradient-to-t":
		return "background-image: linear-gradient(to top, var(--kui-grad-from, var(--primary)), var(--kui-grad-to, var(--secondary)));"
	case "bg-gradient-to-br":
		return "background-image: linear-gradient(to bottom right, var(--kui-grad-from, var(--primary)), var(--kui-grad-to, var(--secondary)));"
	case "bg-gradient-to-tr":
		return "background-image: linear-gradient(to top right, var(--kui-grad-from, var(--primary)), var(--kui-grad-to, var(--secondary)));"
	case "rounded-l":
		return "border-top-left-radius: var(--ui-radius, 10px); border-bottom-left-radius: var(--ui-radius, 10px);"
	case "rounded-r":
		return "border-top-right-radius: var(--ui-radius, 10px); border-bottom-right-radius: var(--ui-radius, 10px);"
	case "rounded-l-lg":
		return "border-top-left-radius: var(--ui-radius-lg, 14px); border-bottom-left-radius: var(--ui-radius-lg, 14px);"
	case "rounded-r-lg":
		return "border-top-right-radius: var(--ui-radius-lg, 14px); border-bottom-right-radius: var(--ui-radius-lg, 14px);"
	case "text-balance":
		return "text-wrap: balance;"
	case "text-pretty":
		return "text-wrap: pretty;"
	case "underline-offset-2":
		return "text-underline-offset: 2px;"
	case "underline-offset-4":
		return "text-underline-offset: 4px;"
	case "backdrop-saturate-150":
		return "backdrop-filter: saturate(1.5);"
	case "backdrop-saturate-200":
		return "backdrop-filter: saturate(2);"
	case "overscroll-contain":
		return "overscroll-behavior: contain;"
	case "snap-x":
		return "scroll-snap-type: x var(--kui-snap-strictness, proximity);"
	case "snap-mandatory":
		return "--kui-snap-strictness: mandatory;"
	case "snap-start":
		return "scroll-snap-align: start;"
	case "snap-center":
		return "scroll-snap-align: center;"
	}

	// Gradient stop tokens: from-primary, via-secondary, to-accent
	for _, g := range []struct{ pfx, v string }{{"from-", "--kui-grad-from"}, {"via-", "--kui-grad-via"}, {"to-", "--kui-grad-to"}} {
		if strings.HasPrefix(cls, g.pfx) {
			tok := strings.TrimPrefix(cls, g.pfx)
			if expr, ok := colorTokenExprs[tok]; ok {
				return fmt.Sprintf("%s: %s;", g.v, expr)
			}
			if tok == "transparent" {
				return fmt.Sprintf("%s: transparent;", g.v)
			}
		}
	}

	// Line clamp: line-clamp-1..6
	if strings.HasPrefix(cls, "line-clamp-") {
		n := strings.TrimPrefix(cls, "line-clamp-")
		if n == "none" {
			return "overflow: visible; display: block; -webkit-line-clamp: none;"
		}
		if v, err := strconv.Atoi(n); err == nil && v >= 1 && v <= 6 {
			return fmt.Sprintf("overflow: hidden; display: -webkit-box; -webkit-box-orient: vertical; -webkit-line-clamp: %d;", v)
		}
	}

	// Space / Divide utilities (margin/border between siblings)
	if strings.HasPrefix(cls, "space-y-") {
		if val, ok := spacingScale[strings.TrimPrefix(cls, "space-y-")]; ok {
			return fmt.Sprintf("--kui-space-y: %s;", val)
		}
	}
	if strings.HasPrefix(cls, "space-x-") {
		if val, ok := spacingScale[strings.TrimPrefix(cls, "space-x-")]; ok {
			return fmt.Sprintf("--kui-space-x: %s;", val)
		}
	}
	if cls == "divide-y" {
		return "border-top: 1px solid var(--border);"
	}
	if cls == "divide-x" {
		return "border-left: 1px solid var(--border);"
	}

	// Arbitrary bracket values: e.g. text-[11px], min-h-[44px], w-[280px], bg-[#090C0A], grid-cols-[240px_1fr]
	if open := strings.IndexByte(cls, '['); open > 0 && strings.HasSuffix(cls, "]") {
		pfx := cls[:open]
		rawVal := strings.TrimSuffix(cls[open+1:], "]")
		if isSafeArbitraryValue(rawVal) {
			cssVal := strings.ReplaceAll(rawVal, "_", " ")
			switch pfx {
			case "w-":
				return "width: " + cssVal + ";"
			case "h-":
				return "height: " + cssVal + ";"
			case "min-w-":
				return "min-width: " + cssVal + ";"
			case "max-w-":
				return "max-width: " + cssVal + ";"
			case "min-h-":
				return "min-height: " + cssVal + ";"
			case "max-h-":
				return "max-height: " + cssVal + ";"
			case "p-":
				return "padding: " + cssVal + ";"
			case "px-":
				return "padding-left: " + cssVal + "; padding-right: " + cssVal + ";"
			case "py-":
				return "padding-top: " + cssVal + "; padding-bottom: " + cssVal + ";"
			case "gap-":
				return "gap: " + cssVal + ";"
			case "z-":
				return "z-index: " + cssVal + ";"
			case "top-":
				return "top: " + cssVal + ";"
			case "right-":
				return "right: " + cssVal + ";"
			case "bottom-":
				return "bottom: " + cssVal + ";"
			case "left-":
				return "left: " + cssVal + ";"
			case "rounded-":
				return "border-radius: " + cssVal + ";"
			case "grid-cols-":
				return "grid-template-columns: " + cssVal + ";"
			case "grid-rows-":
				return "grid-template-rows: " + cssVal + ";"
			case "text-":
				if strings.HasPrefix(cssVal, "#") || strings.HasPrefix(cssVal, "rgb") || strings.HasPrefix(cssVal, "hsl") || strings.HasPrefix(cssVal, "var(") {
					return "color: " + cssVal + ";"
				}
				return "font-size: " + cssVal + ";"
			case "bg-":
				return "background-color: " + cssVal + ";"
			case "border-":
				if strings.HasPrefix(cssVal, "#") || strings.HasPrefix(cssVal, "rgb") || strings.HasPrefix(cssVal, "hsl") || strings.HasPrefix(cssVal, "var(") {
					return "border-color: " + cssVal + ";"
				}
				return "border-width: " + cssVal + ";"
			}
		}
	}

	return ""
}

func isSafeArbitraryValue(v string) bool {
	if v == "" || len(v) > 80 {
		return false
	}
	lower := strings.ToLower(v)
	if strings.ContainsAny(v, ";{}<>\\") || strings.Contains(lower, "url(") || strings.Contains(lower, "expression(") {
		return false
	}
	return true
}

var colorTokenExprs = map[string]string{
	"primary":         "var(--primary)",
	"primary-content": "var(--primary-content, #ffffff)",
	"secondary":       "var(--secondary)",
	"accent":          "var(--accent)",
	"surface":         "var(--surface)",
	"bg":              "var(--bg)",
	"bg-2":            "var(--bg-2)",
	"bg-dark":         "var(--bg)",
	"bg-dark-2":       "var(--bg-2)",
	"card":            "var(--card, var(--surface))",
	"fg":              "var(--fg)",
	"fg-dark":         "var(--fg)",
	"muted":           "var(--fg-muted)",
	"muted-dark":      "var(--fg-muted)",
	"subtle":          "var(--fg-subtle, var(--fg-muted))",
	"border":          "var(--border)",
	"border-subtle":   "var(--border-subtle, var(--border))",
	"error":           "var(--error)",
	"success":         "var(--success, #10b981)",
	"warning":         "var(--warning, #f59e0b)",
	"info":            "var(--info, #3b82f6)",
	"white":           "#ffffff",
	"black":           "#000000",
}

// resolveColorOpacity resolves color utilities with an explicit /opacity suffix
// (e.g., bg-primary/20, text-fg/80, border-border/50) using CSS color-mix.
