package styles

import (
	"fmt"
	"sort"
	"strconv"
	"strings"
)

// Rule represents a parsed CSS utility rule.
type Rule struct {
	Selector    string
	Declaration string
	Media       string // e.g. "min-width: 640px" for sm
	Prefix      string // e.g. "sm:", "hover:", "dark:"
}

// Spacing scale mapping
var spacingScale = map[string]string{
	"0":    "0px",
	"px":   "1px",
	"0.5":  "0.125rem",
	"1":    "0.25rem",
	"1.5":  "0.375rem",
	"2":    "0.5rem",
	"2.5":  "0.625rem",
	"3":    "0.75rem",
	"3.5":  "0.875rem",
	"4":    "1rem",
	"5":    "1.25rem",
	"6":    "1.5rem",
	"7":    "1.75rem",
	"8":    "2rem",
	"9":    "2.25rem",
	"10":   "2.5rem",
	"11":   "2.75rem",
	"12":   "3rem",
	"14":   "3.5rem",
	"16":   "4rem",
	"20":   "5rem",
	"24":   "6rem",
	"28":   "7rem",
	"32":   "8rem",
	"36":   "9rem",
	"40":   "10rem",
	"44":   "11rem",
	"48":   "12rem",
	"52":   "13rem",
	"56":   "14rem",
	"60":   "15rem",
	"64":   "16rem",
	"72":   "18rem",
	"80":   "20rem",
	"96":   "24rem",
	"auto": "auto",
}

// Fractional scale mapping for responsive width/height layout
var fractionScale = map[string]string{
	"1/2":   "50%",
	"1/3":   "33.333333%",
	"2/3":   "66.666667%",
	"1/4":   "25%",
	"2/4":   "50%",
	"3/4":   "75%",
	"1/5":   "20%",
	"2/5":   "40%",
	"3/5":   "60%",
	"4/5":   "80%",
	"1/6":   "16.666667%",
	"2/6":   "33.333333%",
	"3/6":   "50%",
	"4/6":   "66.666667%",
	"5/6":   "83.333333%",
	"1/12":  "8.333333%",
	"2/12":  "16.666667%",
	"3/12":  "25%",
	"4/12":  "33.333333%",
	"5/12":  "41.666667%",
	"6/12":  "50%",
	"7/12":  "58.333333%",
	"8/12":  "66.666667%",
	"9/12":  "75%",
	"10/12": "83.333333%",
	"11/12": "91.666667%",
}

// Breakpoint scale
var breakpoints = map[string]string{
	"sm":  "640px",
	"md":  "768px",
	"lg":  "1024px",
	"xl":  "1280px",
	"2xl": "1536px",
}

// ResolveUtility parses a class name and generates a CSS Rule if it is a valid utility.
// DefaultPrefix is the default scoped CSS prefix for KrewireCSS utilities.
const DefaultPrefix = "kui-"

func ResolveUtility(rawClass string) (*Rule, bool) {
	return ResolveUtilityWithPrefix(rawClass, "")
}

// ResolveUtilityWithPrefix resolves a utility class with an optional scoped
// prefix (e.g. "kui-" or a custom scoped prefix). It supports both
// `<variant>:<prefix><utility>` (e.g. "md:kui-grid-cols-2") and
// `<prefix><variant>:<utility>` (e.g. "kui-md:grid-cols-2"), as well as
// unprefixed utilities for backward compatibility with embedded .kiw templates.
func ResolveUtilityWithPrefix(rawClass, scopePrefix string) (*Rule, bool) {
	class := rawClass
	if scopePrefix != "" && strings.HasPrefix(class, scopePrefix) {
		class = strings.TrimPrefix(class, scopePrefix)
	}
	media := ""
	pseudo := ""
	isDark := false
	isGroupHover := false

	// Check variant prefixes (e.g. sm:hover:kui-bg-primary, md:kui-flex, group-hover:kui-text-primary)
	for {
		if strings.HasPrefix(class, "sm:") {
			media = "min-width: 640px"
			class = strings.TrimPrefix(class, "sm:")
		} else if strings.HasPrefix(class, "md:") {
			media = "min-width: 768px"
			class = strings.TrimPrefix(class, "md:")
		} else if strings.HasPrefix(class, "lg:") {
			media = "min-width: 1024px"
			class = strings.TrimPrefix(class, "lg:")
		} else if strings.HasPrefix(class, "xl:") {
			media = "min-width: 1280px"
			class = strings.TrimPrefix(class, "xl:")
		} else if strings.HasPrefix(class, "2xl:") {
			media = "min-width: 1536px"
			class = strings.TrimPrefix(class, "2xl:")
		} else if strings.HasPrefix(class, "group-hover:") {
			isGroupHover = true
			class = strings.TrimPrefix(class, "group-hover:")
		} else if strings.HasPrefix(class, "hover:") {
			pseudo = ":hover"
			class = strings.TrimPrefix(class, "hover:")
		} else if strings.HasPrefix(class, "focus:") {
			pseudo = ":focus"
			class = strings.TrimPrefix(class, "focus:")
		} else if strings.HasPrefix(class, "focus-visible:") {
			pseudo = ":focus-visible"
			class = strings.TrimPrefix(class, "focus-visible:")
		} else if strings.HasPrefix(class, "focus-within:") {
			pseudo = ":focus-within"
			class = strings.TrimPrefix(class, "focus-within:")
		} else if strings.HasPrefix(class, "active:") {
			pseudo = ":active"
			class = strings.TrimPrefix(class, "active:")
		} else if strings.HasPrefix(class, "disabled:") {
			pseudo = ":disabled"
			class = strings.TrimPrefix(class, "disabled:")
		} else if strings.HasPrefix(class, "dark:") {
			isDark = true
			class = strings.TrimPrefix(class, "dark:")
		} else {
			break
		}
	}

	if scopePrefix != "" && strings.HasPrefix(class, scopePrefix) {
		class = strings.TrimPrefix(class, scopePrefix)
	}

	decl := resolveBaseUtility(class)
	if decl == "" {
		return nil, false
	}

	escapedSelector := escapeSelector(rawClass)
	if pseudo != "" {
		escapedSelector = escapedSelector + pseudo
	}
	var selector string
	if isGroupHover {
		groupSel := ".group:hover ." + escapedSelector + ", .kui-group:hover ." + escapedSelector
		if isDark {
			selector = fmt.Sprintf("[data-theme=\"dark\"] .group:hover .%s, .dark .group:hover .%s, [data-theme=\"dark\"] .kui-group:hover .%s, .dark .kui-group:hover .%s", escapedSelector, escapedSelector, escapedSelector, escapedSelector)
		} else {
			selector = groupSel
		}
	} else if isDark {
		selector = fmt.Sprintf("[data-theme=\"dark\"] .%s, .dark .%s", escapedSelector, escapedSelector)
	} else {
		selector = "." + escapedSelector
	}

	return &Rule{
		Selector:    selector,
		Declaration: decl,
		Media:       media,
	}, true
}

func escapeSelector(cls string) string {
	res := strings.ReplaceAll(cls, ":", `\:`)
	res = strings.ReplaceAll(res, "/", `\/`)
	res = strings.ReplaceAll(res, ".", `\.`)
	res = strings.ReplaceAll(res, "[", `\[`)
	res = strings.ReplaceAll(res, "]", `\]`)
	res = strings.ReplaceAll(res, "#", `\#`)
	res = strings.ReplaceAll(res, "%", `\%`)
	return res
}

func resolveBaseUtility(cls string) string {
	// 0. Arbitrary bracket values must run before generic prefix matchers (e.g. grid-cols-[240px_1fr]).
	if strings.ContainsRune(cls, '[') && strings.HasSuffix(cls, "]") {
		if decl := resolveExtendedUtility(cls); decl != "" {
			return decl
		}
	}

	// 1. Layout & Display
	switch cls {
	case "flex":
		return "display: flex;"
	case "inline-flex":
		return "display: inline-flex;"
	case "grid":
		return "display: grid;"
	case "inline-grid":
		return "display: inline-grid;"
	case "block":
		return "display: block;"
	case "inline-block":
		return "display: inline-block;"
	case "inline":
		return "display: inline;"
	case "hidden":
		return "display: none;"
	case "flex-col":
		return "flex-direction: column;"
	case "flex-col-reverse":
		return "flex-direction: column-reverse;"
	case "flex-row":
		return "flex-direction: row;"
	case "flex-row-reverse":
		return "flex-direction: row-reverse;"
	case "flex-wrap":
		return "flex-wrap: wrap;"
	case "flex-wrap-reverse":
		return "flex-wrap: wrap-reverse;"
	case "flex-nowrap":
		return "flex-wrap: nowrap;"
	case "items-center":
		return "align-items: center;"
	case "items-start":
		return "align-items: flex-start;"
	case "items-end":
		return "align-items: flex-end;"
	case "items-baseline":
		return "align-items: baseline;"
	case "items-stretch":
		return "align-items: stretch;"
	case "justify-center":
		return "justify-content: center;"
	case "justify-start":
		return "justify-content: flex-start;"
	case "justify-end":
		return "justify-content: flex-end;"
	case "justify-between":
		return "justify-content: space-between;"
	case "justify-around":
		return "justify-content: space-around;"
	case "justify-evenly":
		return "justify-content: space-evenly;"
	case "justify-stretch":
		return "justify-content: stretch;"
	case "self-auto":
		return "align-self: auto;"
	case "self-start":
		return "align-self: flex-start;"
	case "self-end":
		return "align-self: flex-end;"
	case "self-center":
		return "align-self: center;"
	case "self-stretch":
		return "align-self: stretch;"
	case "self-baseline":
		return "align-self: baseline;"
	case "justify-items-start":
		return "justify-items: start;"
	case "justify-items-end":
		return "justify-items: end;"
	case "justify-items-center":
		return "justify-items: center;"
	case "justify-items-stretch":
		return "justify-items: stretch;"
	case "justify-self-auto":
		return "justify-self: auto;"
	case "justify-self-start":
		return "justify-self: start;"
	case "justify-self-end":
		return "justify-self: end;"
	case "justify-self-center":
		return "justify-self: center;"
	case "justify-self-stretch":
		return "justify-self: stretch;"
	case "flex-1":
		return "flex: 1 1 0%;"
	case "flex-auto":
		return "flex: 1 1 auto;"
	case "flex-initial":
		return "flex: 0 1 auto;"
	case "flex-none":
		return "flex: none;"
	case "shrink":
		return "flex-shrink: 1;"
	case "shrink-0":
		return "flex-shrink: 0;"
	case "grow":
		return "flex-grow: 1;"
	case "grow-0":
		return "flex-grow: 0;"
	case "order-first":
		return "order: -9999;"
	case "order-last":
		return "order: 9999;"
	case "order-none":
		return "order: 0;"
	}

	if strings.HasPrefix(cls, "order-") {
		ord := strings.TrimPrefix(cls, "order-")
		return fmt.Sprintf("order: %s;", ord)
	}

	// 2. Position & Inset & Z-Index
	switch cls {
	case "relative":
		return "position: relative;"
	case "absolute":
		return "position: absolute;"
	case "sticky":
		return "position: sticky;"
	case "fixed":
		return "position: fixed;"
	case "static":
		return "position: static;"
	case "top-0":
		return "top: 0px;"
	case "bottom-0":
		return "bottom: 0px;"
	case "left-0":
		return "left: 0px;"
	case "right-0":
		return "right: 0px;"
	case "inset-0":
		return "inset: 0px;"
	case "inset-x-0":
		return "left: 0px; right: 0px;"
	case "inset-y-0":
		return "top: 0px; bottom: 0px;"
	case "inset-auto":
		return "inset: auto;"
	case "inset-x-auto":
		return "left: auto; right: auto;"
	case "inset-y-auto":
		return "top: auto; bottom: auto;"
	case "top-1/2":
		return "top: 50%;"
	case "bottom-1/2":
		return "bottom: 50%;"
	case "left-1/2":
		return "left: 50%;"
	case "right-1/2":
		return "right: 50%;"
	case "top-full":
		return "top: 100%;"
	case "bottom-full":
		return "bottom: 100%;"
	case "left-full":
		return "left: 100%;"
	case "right-full":
		return "right: 100%;"
	case "top-auto":
		return "top: auto;"
	case "bottom-auto":
		return "bottom: auto;"
	case "left-auto":
		return "left: auto;"
	case "right-auto":
		return "right: auto;"
	case "z-0":
		return "z-index: 0;"
	case "z-10":
		return "z-index: 10;"
	case "z-20":
		return "z-index: 20;"
	case "z-30":
		return "z-index: 30;"
	case "z-40":
		return "z-index: 40;"
	case "z-50":
		return "z-index: 50;"
	case "z-auto":
		return "z-index: auto;"
	}

	// 3. Grid Templates & Spans
	if strings.HasPrefix(cls, "grid-cols-") {
		cols := strings.TrimPrefix(cls, "grid-cols-")
		if cols == "none" {
			return "grid-template-columns: none;"
		}
		return fmt.Sprintf("grid-template-columns: repeat(%s, minmax(0, 1fr));", cols)
	}
	if strings.HasPrefix(cls, "grid-rows-") {
		rows := strings.TrimPrefix(cls, "grid-rows-")
		if rows == "none" {
			return "grid-template-rows: none;"
		}
		return fmt.Sprintf("grid-template-rows: repeat(%s, minmax(0, 1fr));", rows)
	}
	if strings.HasPrefix(cls, "grid-") {
		cols := strings.TrimPrefix(cls, "grid-")
		return fmt.Sprintf("grid-template-columns: repeat(%s, minmax(0, 1fr));", cols)
	}
	if strings.HasPrefix(cls, "col-span-") {
		span := strings.TrimPrefix(cls, "col-span-")
		if span == "full" {
			return "grid-column: 1 / -1;"
		}
		return fmt.Sprintf("grid-column: span %s / span %s;", span, span)
	}
	if strings.HasPrefix(cls, "row-span-") {
		span := strings.TrimPrefix(cls, "row-span-")
		if span == "full" {
			return "grid-row: 1 / -1;"
		}
		return fmt.Sprintf("grid-row: span %s / span %s;", span, span)
	}
	if strings.HasPrefix(cls, "col-start-") {
		start := strings.TrimPrefix(cls, "col-start-")
		return fmt.Sprintf("grid-column-start: %s;", start)
	}
	if strings.HasPrefix(cls, "col-end-") {
		end := strings.TrimPrefix(cls, "col-end-")
		return fmt.Sprintf("grid-column-end: %s;", end)
	}

	// 4. Sizing (Width, Height, Size, Min/Max)
	switch cls {
	case "w-full":
		return "width: 100%;"
	case "w-screen":
		return "width: 100vw;"
	case "w-auto":
		return "width: auto;"
	case "w-fit":
		return "width: fit-content;"
	case "w-min":
		return "width: min-content;"
	case "w-max":
		return "width: max-content;"
	case "h-full":
		return "height: 100%;"
	case "h-screen":
		return "height: 100vh;"
	case "h-auto":
		return "height: auto;"
	case "h-fit":
		return "height: fit-content;"
	case "h-min":
		return "height: min-content;"
	case "h-max":
		return "height: max-content;"
	case "size-full":
		return "width: 100%; height: 100%;"
	case "size-auto":
		return "width: auto; height: auto;"
	case "size-fit":
		return "width: fit-content; height: fit-content;"
	case "size-min":
		return "width: min-content; height: min-content;"
	case "size-max":
		return "width: max-content; height: max-content;"
	case "min-w-0":
		return "min-width: 0px;"
	case "min-w-full":
		return "min-width: 100%;"
	case "min-w-min":
		return "min-width: min-content;"
	case "min-w-max":
		return "min-width: max-content;"
	case "min-w-fit":
		return "min-width: fit-content;"
	case "max-w-0":
		return "max-width: 0px;"
	case "max-w-none":
		return "max-width: none;"
	case "max-w-xs":
		return "max-width: 20rem;"
	case "max-w-sm":
		return "max-width: 24rem;"
	case "max-w-md":
		return "max-width: 28rem;"
	case "max-w-lg":
		return "max-width: 32rem;"
	case "max-w-xl":
		return "max-width: 36rem;"
	case "max-w-2xl":
		return "max-width: 42rem;"
	case "max-w-3xl":
		return "max-width: 48rem;"
	case "max-w-4xl":
		return "max-width: 56rem;"
	case "max-w-5xl":
		return "max-width: 64rem;"
	case "max-w-6xl":
		return "max-width: 72rem;"
	case "max-w-7xl":
		return "max-width: 80rem;"
	case "max-w-full":
		return "max-width: 100%;"
	case "max-w-prose":
		return "max-width: 65ch;"
	case "max-w-screen-sm":
		return "max-width: 640px;"
	case "max-w-screen-md":
		return "max-width: 768px;"
	case "max-w-screen-lg":
		return "max-width: 1024px;"
	case "max-w-screen-xl":
		return "max-width: 1280px;"
	case "max-w-screen-2xl":
		return "max-width: 1536px;"
	case "max-w-site":
		return "max-width: 108rem;"
	case "min-h-0":
		return "min-height: 0px;"
	case "min-h-full":
		return "min-height: 100%;"
	case "min-h-screen":
		return "min-height: 100vh;"
	case "min-h-fit":
		return "min-height: fit-content;"
	case "max-h-0":
		return "max-height: 0px;"
	case "max-h-full":
		return "max-height: 100%;"
	case "max-h-screen":
		return "max-height: 100vh;"
	case "max-h-fit":
		return "max-height: fit-content;"
	case "container":
		return "width: 100%; max-width: 1240px; margin-left: auto; margin-right: auto; padding-left: 1rem; padding-right: 1rem;"
	case "container-fluid":
		return "width: 100%; padding-left: 1rem; padding-right: 1rem; margin-left: auto; margin-right: auto;"
	case "container-site":
		return "width: 100%; min-width: 0; max-width: var(--ui-max-width-site, 108rem); margin-left: auto; margin-right: auto; padding-left: 1rem; padding-right: 1rem;"
	case "section-py":
		return "padding-top: 3rem; padding-bottom: 3rem;"
	case "section-py-sm":
		return "padding-top: 1.5rem; padding-bottom: 1.5rem;"
	case "section-py-lg":
		return "padding-top: 5rem; padding-bottom: 5rem;"
	}

	// Dynamic w-*, h-*, size-* matching against spacingScale or fractionScale
	if strings.HasPrefix(cls, "w-") {
		valKey := strings.TrimPrefix(cls, "w-")
		valKeyNorm := strings.ReplaceAll(valKey, "_", ".")
		if fval, ok := fractionScale[valKeyNorm]; ok {
			return fmt.Sprintf("width: %s;", fval)
		}
		if sval, ok := spacingScale[valKeyNorm]; ok {
			return fmt.Sprintf("width: %s;", sval)
		}
	}
	if strings.HasPrefix(cls, "h-") {
		valKey := strings.TrimPrefix(cls, "h-")
		valKeyNorm := strings.ReplaceAll(valKey, "_", ".")
		if fval, ok := fractionScale[valKeyNorm]; ok {
			return fmt.Sprintf("height: %s;", fval)
		}
		if sval, ok := spacingScale[valKeyNorm]; ok {
			return fmt.Sprintf("height: %s;", sval)
		}
	}
	if strings.HasPrefix(cls, "size-") {
		valKey := strings.TrimPrefix(cls, "size-")
		valKeyNorm := strings.ReplaceAll(valKey, "_", ".")
		if sval, ok := spacingScale[valKeyNorm]; ok {
			return fmt.Sprintf("width: %s; height: %s;", sval, sval)
		}
	}

	// 5. Spacing: p, px, py, pt, pr, pb, pl, m, mx, my, mt, mr, mb, ml, gap, gap-x, gap-y
	var prefix, valKey string
	switch {
	case strings.HasPrefix(cls, "gap-x-"):
		prefix = "gap-x"
		valKey = strings.TrimPrefix(cls, "gap-x-")
	case strings.HasPrefix(cls, "gap-y-"):
		prefix = "gap-y"
		valKey = strings.TrimPrefix(cls, "gap-y-")
	default:
		if parts := strings.SplitN(cls, "-", 2); len(parts) == 2 {
			prefix = parts[0]
			valKey = parts[1]
		}
	}
	if prefix != "" {
		valKeyNorm := strings.ReplaceAll(valKey, "_", ".")
		if val, ok := spacingScale[valKeyNorm]; ok {
			switch prefix {
			case "p":
				return fmt.Sprintf("padding: %s;", val)
			case "px":
				return fmt.Sprintf("padding-left: %s; padding-right: %s;", val, val)
			case "py":
				return fmt.Sprintf("padding-top: %s; padding-bottom: %s;", val, val)
			case "pt":
				return fmt.Sprintf("padding-top: %s;", val)
			case "pr":
				return fmt.Sprintf("padding-right: %s;", val)
			case "pb":
				return fmt.Sprintf("padding-bottom: %s;", val)
			case "pl":
				return fmt.Sprintf("padding-left: %s;", val)
			case "m":
				return fmt.Sprintf("margin: %s;", val)
			case "mx":
				return fmt.Sprintf("margin-left: %s; margin-right: %s;", val, val)
			case "my":
				return fmt.Sprintf("margin-top: %s; margin-bottom: %s;", val, val)
			case "mt":
				return fmt.Sprintf("margin-top: %s;", val)
			case "mr":
				return fmt.Sprintf("margin-right: %s;", val)
			case "mb":
				return fmt.Sprintf("margin-bottom: %s;", val)
			case "ml":
				return fmt.Sprintf("margin-left: %s;", val)
			case "gap":
				return fmt.Sprintf("gap: %s;", val)
			case "gap-x":
				return fmt.Sprintf("column-gap: %s;", val)
			case "gap-y":
				return fmt.Sprintf("row-gap: %s;", val)
			}
		}
	}

	// Negative Margins: -m, -mx, -my, -mt, -mr, -mb, -ml
	if strings.HasPrefix(cls, "-m") {
		sub := strings.TrimPrefix(cls, "-")
		parts := strings.SplitN(sub, "-", 2)
		if len(parts) == 2 {
			prefix := parts[0]
			valKey := parts[1]
			valKeyNorm := strings.ReplaceAll(valKey, "_", ".")
			if val, ok := spacingScale[valKeyNorm]; ok && val != "0px" && val != "auto" {
				negVal := "-" + val
				switch prefix {
				case "m":
					return fmt.Sprintf("margin: %s;", negVal)
				case "mx":
					return fmt.Sprintf("margin-left: %s; margin-right: %s;", negVal, negVal)
				case "my":
					return fmt.Sprintf("margin-top: %s; margin-bottom: %s;", negVal, negVal)
				case "mt":
					return fmt.Sprintf("margin-top: %s;", negVal)
				case "mr":
					return fmt.Sprintf("margin-right: %s;", negVal)
				case "mb":
					return fmt.Sprintf("margin-bottom: %s;", negVal)
				case "ml":
					return fmt.Sprintf("margin-left: %s;", negVal)
				}
			}
		}
	}

	// 6. Typography
	switch cls {
	case "text-2xs":
		return "font-size: 0.625rem;"
	case "text-xs":
		return "font-size: 0.75rem;"
	case "text-sm":
		return "font-size: 0.875rem;"
	case "text-base":
		return "font-size: 1rem;"
	case "text-md":
		return "font-size: 1rem;"
	case "text-lg":
		return "font-size: 1.125rem;"
	case "text-xl":
		return "font-size: 1.25rem;"
	case "text-2xl":
		return "font-size: 1.5rem;"
	case "text-3xl":
		return "font-size: 1.875rem;"
	case "text-4xl":
		return "font-size: 2.25rem;"
	case "text-5xl":
		return "font-size: 3rem;"
	case "text-6xl":
		return "font-size: 3.75rem;"
	case "text-7xl":
		return "font-size: 4.5rem;"
	case "font-thin":
		return "font-weight: 100;"
	case "font-extralight":
		return "font-weight: 200;"
	case "font-light":
		return "font-weight: 300;"
	case "font-normal":
		return "font-weight: 400;"
	case "font-medium":
		return "font-weight: 500;"
	case "font-semibold":
		return "font-weight: 600;"
	case "font-bold":
		return "font-weight: 700;"
	case "font-extrabold":
		return "font-weight: 800;"
	case "font-black":
		return "font-weight: 900;"
	case "font-sans":
		return "font-family: var(--ui-font-sans);"
	case "font-mono":
		return "font-family: var(--ui-font-mono);"
	case "font-display":
		return "font-family: var(--ui-font-display);"
	case "font-serif":
		return "font-family: serif;"
	case "text-left":
		return "text-align: left;"
	case "text-center":
		return "text-align: center;"
	case "text-right":
		return "text-align: right;"
	case "text-justify":
		return "text-align: justify;"
	case "uppercase":
		return "text-transform: uppercase;"
	case "lowercase":
		return "text-transform: lowercase;"
	case "capitalize":
		return "text-transform: capitalize;"
	case "normal-case":
		return "text-transform: none;"
	case "truncate":
		return "overflow: hidden; text-overflow: ellipsis; white-space: nowrap;"
	case "whitespace-nowrap":
		return "white-space: nowrap;"
	case "whitespace-normal":
		return "white-space: normal;"
	case "whitespace-pre":
		return "white-space: pre;"
	case "whitespace-pre-line":
		return "white-space: pre-line;"
	case "whitespace-pre-wrap":
		return "white-space: pre-wrap;"
	case "break-words":
		return "overflow-wrap: break-word;"
	case "break-all":
		return "word-break: break-all;"
	case "underline":
		return "text-decoration-line: underline;"
	case "line-through":
		return "text-decoration-line: line-through;"
	case "no-underline":
		return "text-decoration-line: none;"
	case "box-border":
		return "box-sizing: border-box;"
	case "leading-none":
		return "line-height: 1;"
	case "leading-tight":
		return "line-height: 1.25;"
	case "leading-snug":
		return "line-height: 1.375;"
	case "leading-normal":
		return "line-height: 1.5;"
	case "leading-relaxed":
		return "line-height: 1.625;"
	case "leading-loose":
		return "line-height: 2;"
	case "tracking-tighter":
		return "letter-spacing: -0.05em;"
	case "tracking-tight":
		return "letter-spacing: -0.025em;"
	case "tracking-normal":
		return "letter-spacing: 0em;"
	case "tracking-wide":
		return "letter-spacing: 0.025em;"
	case "tracking-wider":
		return "letter-spacing: 0.05em;"
	case "tracking-widest":
		return "letter-spacing: 0.1em;"
	case "list-none":
		return "list-style-type: none;"
	case "list-disc":
		return "list-style-type: disc;"
	case "list-decimal":
		return "list-style-type: decimal;"
	}

	// 7. Colors
	switch cls {
	case "text-primary":
		return "color: var(--primary);"
	case "text-primary-content":
		return "color: var(--primary-content, #ffffff);"
	case "text-secondary":
		return "color: var(--secondary);"
	case "text-secondary-content":
		return "color: var(--secondary-content, #ffffff);"
	case "text-accent":
		return "color: var(--accent);"
	case "text-accent-content":
		return "color: var(--accent-content, #ffffff);"
	case "text-fg", "text-fg-dark":
		return "color: var(--fg);"
	case "text-muted", "text-muted-dark":
		return "color: var(--fg-muted);"
	case "text-subtle":
		return "color: var(--fg-subtle, var(--fg-muted));"
	case "text-white":
		return "color: #ffffff;"
	case "text-black":
		return "color: #000000;"
	case "text-transparent":
		return "color: transparent;"
	case "text-current":
		return "color: currentColor;"
	case "text-error":
		return "color: var(--error);"
	case "text-success":
		return "color: var(--success, #10b981);"
	case "text-warning":
		return "color: var(--warning, #f59e0b);"
	case "text-info":
		return "color: var(--info, #3b82f6);"
	case "bg-primary":
		return "background-color: var(--primary);"
	case "bg-primary-content":
		return "background-color: var(--primary-content, #ffffff);"
	case "bg-secondary":
		return "background-color: var(--secondary);"
	case "bg-accent":
		return "background-color: var(--accent);"
	case "bg-surface":
		return "background-color: var(--surface);"
	case "bg-bg", "bg-bg-dark":
		return "background-color: var(--bg);"
	case "bg-bg-2", "bg-bg-dark-2":
		return "background-color: var(--bg-2);"
	case "bg-bg-3":
		return "background-color: var(--bg-3);"
	case "bg-card":
		return "background-color: var(--card, var(--surface));"
	case "bg-muted":
		return "background-color: var(--bg-2);"
	case "bg-subtle":
		return "background-color: var(--surface-subtle, var(--bg-2));"
	case "bg-white":
		return "background-color: #ffffff;"
	case "bg-black":
		return "background-color: #000000;"
	case "bg-transparent":
		return "background-color: transparent;"
	case "bg-error":
		return "background-color: var(--error);"
	case "bg-success":
		return "background-color: var(--success, #10b981);"
	case "bg-warning":
		return "background-color: var(--warning, #f59e0b);"
	case "bg-info":
		return "background-color: var(--info, #3b82f6);"
	case "bg-glass":
		return "background: rgba(255, 255, 255, 0.65); backdrop-filter: blur(16px) saturate(180%); -webkit-backdrop-filter: blur(16px) saturate(180%);"
	case "bg-surface-glass":
		return "background: var(--surface-glass, rgba(255, 255, 255, 0.78)); backdrop-filter: blur(12px) saturate(160%); -webkit-backdrop-filter: blur(12px) saturate(160%);"
	}

	// 8. Borders, Radius & Rings
	switch cls {
	case "border":
		return "border: 1px solid var(--border);"
	case "border-0":
		return "border-width: 0px;"
	case "border-2":
		return "border-width: 2px;"
	case "border-3":
		return "border-width: 3px;"
	case "border-4":
		return "border-width: 4px;"
	case "border-t":
		return "border-top: 1px solid var(--border);"
	case "border-b":
		return "border-bottom: 1px solid var(--border);"
	case "border-l":
		return "border-left: 1px solid var(--border);"
	case "border-r":
		return "border-right: 1px solid var(--border);"
	case "border-t-0":
		return "border-top-width: 0px;"
	case "border-b-0":
		return "border-bottom-width: 0px;"
	case "border-l-0":
		return "border-left-width: 0px;"
	case "border-r-0":
		return "border-right-width: 0px;"
	case "border-t-2":
		return "border-top-width: 2px;"
	case "border-b-2":
		return "border-bottom-width: 2px;"
	case "border-l-2":
		return "border-left-width: 2px;"
	case "border-r-2":
		return "border-right-width: 2px;"
	case "border-solid":
		return "border-style: solid;"
	case "border-dashed":
		return "border-style: dashed;"
	case "border-dotted":
		return "border-style: dotted;"
	case "border-none":
		return "border-style: none;"
	case "border-border":
		return "border-color: var(--border);"
	case "border-subtle":
		return "border-color: var(--border-subtle, var(--border));"
	case "border-border-subtle":
		return "border-color: var(--border-subtle, var(--border));"
	case "border-muted":
		return "border-color: var(--border);"
	case "border-primary":
		return "border-color: var(--primary);"
	case "border-secondary":
		return "border-color: var(--secondary);"
	case "border-accent":
		return "border-color: var(--accent);"
	case "border-transparent":
		return "border-color: transparent;"
	case "border-error":
		return "border-color: var(--error);"
	case "border-success":
		return "border-color: var(--success, #10b981);"
	case "border-warning":
		return "border-color: var(--warning, #f59e0b);"
	case "border-glass":
		return "border: 1px solid var(--border-glass, rgba(226, 222, 212, 0.75));"
	case "border-pop":
		return "border: 1px solid var(--border);"
	case "border-pop-thin":
		return "border: 1px solid var(--border-subtle, var(--border));"
	case "rounded-none":
		return "border-radius: 0px;"
	case "rounded-xs":
		return "border-radius: var(--ui-radius-xs, 4px);"
	case "rounded-sm":
		return "border-radius: var(--radius-sm, 6px);"
	case "rounded":
		return "border-radius: var(--radius, 8px);"
	case "rounded-md":
		return "border-radius: var(--radius-md, 10px);"
	case "rounded-lg":
		return "border-radius: var(--radius-lg, 12px);"
	case "rounded-xl":
		return "border-radius: var(--radius-xl, 16px);"
	case "rounded-2xl":
		return "border-radius: 1.25rem;"
	case "rounded-3xl":
		return "border-radius: 1.5rem;"
	case "rounded-full":
		return "border-radius: 9999px;"
	case "rounded-t-none":
		return "border-top-left-radius: 0px; border-top-right-radius: 0px;"
	case "rounded-t-sm":
		return "border-top-left-radius: var(--radius-sm, 6px); border-top-right-radius: var(--radius-sm, 6px);"
	case "rounded-t-md":
		return "border-top-left-radius: var(--radius-md, 10px); border-top-right-radius: var(--radius-md, 10px);"
	case "rounded-t-lg":
		return "border-top-left-radius: var(--radius-lg, 12px); border-top-right-radius: var(--radius-lg, 12px);"
	case "rounded-t-xl":
		return "border-top-left-radius: var(--radius-xl, 16px); border-top-right-radius: var(--radius-xl, 16px);"
	case "rounded-t-full":
		return "border-top-left-radius: 9999px; border-top-right-radius: 9999px;"
	case "rounded-b-none":
		return "border-bottom-left-radius: 0px; border-bottom-right-radius: 0px;"
	case "rounded-b-sm":
		return "border-bottom-left-radius: var(--radius-sm, 6px); border-bottom-right-radius: var(--radius-sm, 6px);"
	case "rounded-b-md":
		return "border-bottom-left-radius: var(--radius-md, 10px); border-bottom-right-radius: var(--radius-md, 10px);"
	case "rounded-b-lg":
		return "border-bottom-left-radius: var(--radius-lg, 12px); border-bottom-right-radius: var(--radius-lg, 12px);"
	case "rounded-b-xl":
		return "border-bottom-left-radius: var(--radius-xl, 16px); border-bottom-right-radius: var(--radius-xl, 16px);"
	case "rounded-b-full":
		return "border-bottom-left-radius: 9999px; border-bottom-right-radius: 9999px;"
	case "ring":
		return "box-shadow: 0 0 0 3px var(--ring, rgba(16, 185, 129, 0.4));"
	case "ring-0":
		return "box-shadow: 0 0 0 0 transparent;"
	case "ring-1":
		return "box-shadow: 0 0 0 1px var(--ring, rgba(16, 185, 129, 0.4));"
	case "ring-2":
		return "box-shadow: 0 0 0 2px var(--ring, rgba(16, 185, 129, 0.4));"
	case "ring-4":
		return "box-shadow: 0 0 0 4px var(--ring, rgba(16, 185, 129, 0.4));"
	case "ring-primary":
		return "box-shadow: 0 0 0 3px var(--primary-focus, rgba(16, 185, 129, 0.4));"
	case "ring-offset-1":
		return "outline-offset: 1px;"
	case "ring-offset-2":
		return "outline-offset: 2px;"
	case "outline-none":
		return "outline: 2px solid transparent; outline-offset: 2px;"
	}

	// 9. Shadows & Backdrop Blur
	switch cls {
	case "shadow-none":
		return "box-shadow: none;"
	case "shadow-sm":
		return "box-shadow: var(--ui-shadow-sm);"
	case "shadow":
		return "box-shadow: var(--ui-shadow);"
	case "shadow-md":
		return "box-shadow: var(--ui-shadow-md);"
	case "shadow-lg":
		return "box-shadow: var(--ui-shadow-lg);"
	case "shadow-xl":
		return "box-shadow: var(--ui-shadow-xl);"
	case "shadow-2xl":
		return "box-shadow: 0 25px 50px -12px rgba(11, 31, 59, 0.25);"
	case "shadow-inner":
		return "box-shadow: inset 0 2px 4px 0 rgba(0, 0, 0, 0.05);"
	case "shadow-pop":
		return "box-shadow: var(--shadow-sm, 0 1px 2px 0 rgba(0,0,0,0.05));"
	case "shadow-pop-sm":
		return "box-shadow: var(--shadow-sm, 0 1px 2px 0 rgba(0,0,0,0.05));"
	case "shadow-pop-lg":
		return "box-shadow: var(--shadow-md, 0 4px 6px -1px rgba(0,0,0,0.08));"
	case "backdrop-blur-none":
		return "backdrop-filter: blur(0); -webkit-backdrop-filter: blur(0);"
	case "backdrop-blur-xs":
		return "backdrop-filter: blur(2px); -webkit-backdrop-filter: blur(2px);"
	case "backdrop-blur-sm":
		return "backdrop-filter: blur(4px); -webkit-backdrop-filter: blur(4px);"
	case "backdrop-blur":
		return "backdrop-filter: blur(8px); -webkit-backdrop-filter: blur(8px);"
	case "backdrop-blur-md":
		return "backdrop-filter: blur(12px); -webkit-backdrop-filter: blur(12px);"
	case "backdrop-blur-lg":
		return "backdrop-filter: blur(16px); -webkit-backdrop-filter: blur(16px);"
	case "backdrop-blur-xl":
		return "backdrop-filter: blur(24px); -webkit-backdrop-filter: blur(24px);"
	case "backdrop-blur-2xl":
		return "backdrop-filter: blur(40px); -webkit-backdrop-filter: blur(40px);"
	}

	// 10. Opacity
	switch cls {
	case "opacity-0":
		return "opacity: 0;"
	case "opacity-5":
		return "opacity: 0.05;"
	case "opacity-10":
		return "opacity: 0.1;"
	case "opacity-20":
		return "opacity: 0.2;"
	case "opacity-25":
		return "opacity: 0.25;"
	case "opacity-30":
		return "opacity: 0.3;"
	case "opacity-40":
		return "opacity: 0.4;"
	case "opacity-50":
		return "opacity: 0.5;"
	case "opacity-60":
		return "opacity: 0.6;"
	case "opacity-70":
		return "opacity: 0.7;"
	case "opacity-75":
		return "opacity: 0.75;"
	case "opacity-80":
		return "opacity: 0.8;"
	case "opacity-90":
		return "opacity: 0.9;"
	case "opacity-95":
		return "opacity: 0.95;"
	case "opacity-100":
		return "opacity: 1;"
	}

	// 11. Transitions, Transforms & Interactivity
	switch cls {
	case "transition-none":
		return "transition-property: none;"
	case "transition-all":
		return "transition-property: all; transition-timing-function: cubic-bezier(0.4, 0, 0.2, 1); transition-duration: 150ms;"
	case "transition":
		return "transition-property: color, background-color, border-color, text-decoration-color, fill, stroke, opacity, box-shadow, transform, filter, backdrop-filter; transition-timing-function: cubic-bezier(0.4, 0, 0.2, 1); transition-duration: 150ms;"
	case "transition-colors":
		return "transition-property: color, background-color, border-color; transition-timing-function: cubic-bezier(0.4, 0, 0.2, 1); transition-duration: 150ms;"
	case "transition-opacity":
		return "transition-property: opacity; transition-timing-function: cubic-bezier(0.4, 0, 0.2, 1); transition-duration: 150ms;"
	case "transition-shadow":
		return "transition-property: box-shadow; transition-timing-function: cubic-bezier(0.4, 0, 0.2, 1); transition-duration: 150ms;"
	case "transition-transform":
		return "transition-property: transform; transition-timing-function: cubic-bezier(0.4, 0, 0.2, 1); transition-duration: 150ms;"
	case "duration-75":
		return "transition-duration: 75ms;"
	case "duration-100":
		return "transition-duration: 100ms;"
	case "duration-150":
		return "transition-duration: 150ms;"
	case "duration-200":
		return "transition-duration: 200ms;"
	case "duration-300":
		return "transition-duration: 300ms;"
	case "duration-500":
		return "transition-duration: 500ms;"
	case "duration-700":
		return "transition-duration: 700ms;"
	case "duration-1000":
		return "transition-duration: 1000ms;"
	case "ease-linear":
		return "transition-timing-function: linear;"
	case "ease-in":
		return "transition-timing-function: cubic-bezier(0.4, 0, 1, 1);"
	case "ease-out":
		return "transition-timing-function: cubic-bezier(0, 0, 0.2, 1);"
	case "ease-in-out":
		return "transition-timing-function: cubic-bezier(0.4, 0, 0.2, 1);"
	case "scale-0":
		return "transform: scale(0);"
	case "scale-50":
		return "transform: scale(0.5);"
	case "scale-75":
		return "transform: scale(0.75);"
	case "scale-90":
		return "transform: scale(0.9);"
	case "scale-95":
		return "transform: scale(0.95);"
	case "scale-100":
		return "transform: scale(1);"
	case "scale-105":
		return "transform: scale(1.05);"
	case "scale-110":
		return "transform: scale(1.1);"
	case "scale-125":
		return "transform: scale(1.25);"
	case "scale-150":
		return "transform: scale(1.5);"
	case "rotate-0":
		return "transform: rotate(0deg);"
	case "rotate-45":
		return "transform: rotate(45deg);"
	case "rotate-90":
		return "transform: rotate(90deg);"
	case "rotate-180":
		return "transform: rotate(180deg);"
	case "-rotate-45":
		return "transform: rotate(-45deg);"
	case "-rotate-90":
		return "transform: rotate(-90deg);"
	case "-rotate-180":
		return "transform: rotate(-180deg);"
	case "-translate-x-1/2":
		return "transform: translateX(-50%);"
	case "-translate-y-1/2":
		return "transform: translateY(-50%);"
	case "-translate-x-full":
		return "transform: translateX(-100%);"
	case "-translate-y-full":
		return "transform: translateY(-100%);"
	case "translate-x-1/2":
		return "transform: translateX(50%);"
	case "translate-y-1/2":
		return "transform: translateY(50%);"
	case "translate-x-full":
		return "transform: translateX(100%);"
	case "translate-y-full":
		return "transform: translateY(100%);"
	case "cursor-auto":
		return "cursor: auto;"
	case "cursor-default":
		return "cursor: default;"
	case "cursor-pointer":
		return "cursor: pointer;"
	case "cursor-not-allowed":
		return "cursor: not-allowed;"
	case "cursor-text":
		return "cursor: text;"
	case "cursor-move":
		return "cursor: move;"
	case "select-none":
		return "user-select: none;"
	case "select-text":
		return "user-select: text;"
	case "select-all":
		return "user-select: all;"
	case "select-auto":
		return "user-select: auto;"
	case "pointer-events-none":
		return "pointer-events: none;"
	case "pointer-events-auto":
		return "pointer-events: auto;"
	case "overflow-auto":
		return "overflow: auto;"
	case "overflow-hidden":
		return "overflow: hidden;"
	case "overflow-visible":
		return "overflow: visible;"
	case "overflow-scroll":
		return "overflow: scroll;"
	case "overflow-x-auto":
		return "overflow-x: auto;"
	case "overflow-y-auto":
		return "overflow-y: auto;"
	case "overflow-x-hidden":
		return "overflow-x: hidden;"
	case "overflow-y-hidden":
		return "overflow-y: hidden;"
	case "visible":
		return "visibility: visible;"
	case "invisible":
		return "visibility: hidden;"
	case "object-cover":
		return "object-fit: cover;"
	case "object-contain":
		return "object-fit: contain;"
	case "object-fill":
		return "object-fit: fill;"
	case "aspect-square":
		return "aspect-ratio: 1 / 1;"
	case "aspect-video":
		return "aspect-ratio: 16 / 9;"
	case "aspect-auto":
		return "aspect-ratio: auto;"
	case "animate-pulse":
		return "animation: kui-pulse 2s cubic-bezier(0.4, 0, 0.6, 1) infinite;"
	case "animate-spin":
		return "animation: kui-spin 1s linear infinite;"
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

// resolveExtendedUtility covers modern universal framework utilities:
// arbitrary values ([...]), gradients, line-clamp, spacing stacks, dividers,
// typography polish, accessibility helpers, and SVG helpers.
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
		return "box-shadow: var(--kui-glow-secondary, 0 0 24px rgba(0, 209, 193, 0.24));"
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

	// Arbitrary bracket values: e.g. text-[11px], min-h-[44px], w-[280px], bg-[#0B1F3B], grid-cols-[240px_1fr]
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
func resolveColorOpacity(cls string) string {
	base, alphaStr, ok := strings.Cut(cls, "/")
	if !ok {
		return ""
	}
	pct, err := strconv.Atoi(alphaStr)
	if err != nil || pct < 0 || pct > 100 {
		return ""
	}
	prefixes := []struct {
		prefix string
		prop   string
	}{
		{"bg-", "background-color"},
		{"text-", "color"},
		{"border-", "border-color"},
	}
	for _, p := range prefixes {
		if strings.HasPrefix(base, p.prefix) {
			token := strings.TrimPrefix(base, p.prefix)
			if expr, exists := colorTokenExprs[token]; exists {
				return fmt.Sprintf("%s: color-mix(in srgb, %s %d%%, transparent);", p.prop, expr, pct)
			}
		}
	}
	return ""
}

// GenerateStaticUtilities produces a CSS string of all fundamental utility classes
// for inclusion in pre-compiled static bundles.
func GenerateStaticUtilities() string {
	classes := []string{
		"container", "container-fluid", "container-site",
		"flex", "inline-flex", "grid", "inline-grid", "block", "inline-block", "hidden",
		"flex-col", "flex-row", "flex-wrap", "flex-nowrap",
		"items-start", "items-center", "items-end", "items-baseline", "items-stretch",
		"justify-start", "justify-center", "justify-end", "justify-between", "justify-around", "justify-evenly",
		"self-auto", "self-start", "self-end", "self-center", "self-stretch",
		"flex-1", "flex-auto", "flex-none", "shrink-0", "grow",
		"relative", "absolute", "sticky", "fixed",
		"top-0", "bottom-0", "left-0", "right-0", "inset-0", "inset-x-0", "inset-y-0",
		"z-0", "z-10", "z-20", "z-30", "z-40", "z-50",
		"w-full", "w-screen", "w-auto", "w-fit", "w-1/2", "w-1/3", "w-2/3", "w-1/4", "w-3/4",
		"h-full", "h-screen", "h-auto", "h-fit",
		"size-full", "size-auto", "size-fit",
		"min-w-0", "min-w-full", "max-w-xs", "max-w-sm", "max-w-md", "max-w-lg", "max-w-xl", "max-w-2xl", "max-w-3xl", "max-w-site", "max-w-full",
		"min-h-0", "min-h-screen", "max-h-full", "max-h-screen",
		"text-xs", "text-sm", "text-base", "text-lg", "text-xl", "text-2xl", "text-3xl", "text-4xl", "text-5xl",
		"font-normal", "font-medium", "font-semibold", "font-bold", "font-extrabold",
		"font-sans", "font-mono", "font-display",
		"text-left", "text-center", "text-right", "uppercase", "lowercase", "capitalize", "truncate", "whitespace-nowrap",
		"leading-none", "leading-tight", "leading-normal", "leading-relaxed",
		"tracking-tight", "tracking-normal", "tracking-wide", "tracking-wider",
		"text-primary", "text-primary-content", "text-secondary", "text-accent", "text-fg", "text-muted", "text-subtle", "text-white", "text-error", "text-success", "text-warning", "text-info",
		"bg-primary", "bg-primary-content", "bg-secondary", "bg-accent", "bg-surface", "bg-bg", "bg-bg-2", "bg-muted", "bg-subtle", "bg-white", "bg-transparent", "bg-error", "bg-success", "bg-warning", "bg-info", "bg-glass", "bg-surface-glass",
		"border", "border-0", "border-2", "border-t", "border-b", "border-l", "border-r", "border-solid", "border-dashed", "border-none",
		"border-border", "border-subtle", "border-primary", "border-secondary", "border-transparent", "border-glass",
		"rounded-none", "rounded-xs", "rounded-sm", "rounded", "rounded-md", "rounded-lg", "rounded-xl", "rounded-2xl", "rounded-full",
		"ring", "ring-0", "ring-1", "ring-2", "ring-primary", "outline-none",
		"shadow-none", "shadow-sm", "shadow", "shadow-md", "shadow-lg", "shadow-xl",
		"backdrop-blur-none", "backdrop-blur-xs", "backdrop-blur-sm", "backdrop-blur", "backdrop-blur-md", "backdrop-blur-lg", "backdrop-blur-xl",
		"opacity-0", "opacity-25", "opacity-50", "opacity-75", "opacity-100",
		"transition-all", "transition-colors", "transition-transform", "duration-150", "duration-200", "duration-300",
		"cursor-pointer", "cursor-not-allowed", "cursor-default", "select-none", "pointer-events-none", "pointer-events-auto",
		"overflow-auto", "overflow-hidden", "overflow-visible", "visible", "invisible",
	}

	// Add standard spacing for p-*, m-*, gap-*
	standardKeys := []string{"0", "0.5", "1", "1.5", "2", "2.5", "3", "3.5", "4", "5", "6", "7", "8", "9", "10", "11", "12", "14", "16", "20", "24", "auto"}
	for _, k := range standardKeys {
		classes = append(classes, "p-"+k, "px-"+k, "py-"+k, "pt-"+k, "pb-"+k, "pl-"+k, "pr-"+k)
		classes = append(classes, "m-"+k, "mx-"+k, "my-"+k, "mt-"+k, "mb-"+k, "ml-"+k, "mr-"+k)
		classes = append(classes, "gap-"+k, "gap-x-"+k, "gap-y-"+k)
		classes = append(classes, "w-"+k, "h-"+k, "size-"+k)
	}

	// Essential responsive utility samples
	classes = append(classes, "sm:p-4", "md:py-6", "lg:gap-8", "xl:m-auto")

	var sb strings.Builder
	seen := make(map[string]bool)
	baseRules := make([]*Rule, 0, len(classes))
	mediaRules := make(map[string][]*Rule)

	for _, cls := range classes {
		r, ok := ResolveUtility(cls)
		if ok && !seen[r.Selector] {
			seen[r.Selector] = true
			if r.Media == "" {
				baseRules = append(baseRules, r)
			} else {
				mediaRules[r.Media] = append(mediaRules[r.Media], r)
			}
		}
	}

	sort.Slice(baseRules, func(i, j int) bool {
		return baseRules[i].Selector < baseRules[j].Selector
	})

	for _, r := range baseRules {
		sb.WriteString(fmt.Sprintf("%s { %s }\n", r.Selector, r.Declaration))
	}

	// Render media queries in standard breakpoint order
	mediaKeys := []string{
		"min-width: 640px",
		"min-width: 768px",
		"min-width: 1024px",
		"min-width: 1280px",
		"min-width: 1536px",
	}
	for _, m := range mediaKeys {
		rules := mediaRules[m]
		if len(rules) == 0 {
			continue
		}
		sort.Slice(rules, func(i, j int) bool {
			return rules[i].Selector < rules[j].Selector
		})
		sb.WriteString(fmt.Sprintf("@media (%s) {\n", m))
		for _, r := range rules {
			sb.WriteString(fmt.Sprintf("  %s { %s }\n", r.Selector, r.Declaration))
		}
		sb.WriteString("}\n")
	}

	return sb.String()
}
