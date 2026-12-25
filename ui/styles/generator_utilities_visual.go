package styles

import (
	"fmt"
	"strings"
)

func resolveVisualUtility(cls string) string {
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

	return ""
}
