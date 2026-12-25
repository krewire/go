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
// DefaultPrefix is the default CSS prefix for KrewireCSS (empty = prefix-free).
const DefaultPrefix = ""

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
		groupClass := ".group"
		if scopePrefix != "" {
			groupClass = "." + scopePrefix + "group"
		}
		groupSel := groupClass + ":hover ." + escapedSelector
		if isDark {
			selector = fmt.Sprintf("[data-theme=\"dark\"] %s:hover .%s, .dark %s:hover .%s", groupClass, escapedSelector, groupClass, escapedSelector)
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
		"container", "container-fluid", "container",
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
