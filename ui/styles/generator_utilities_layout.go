package styles

import (
	"fmt"
	"strings"
)

func resolveLayoutUtility(cls string) string {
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
		return "width: 100%; min-width: 0; max-width: var(--ui-max-width, 75rem); margin-left: auto; margin-right: auto;"
	case "container-fluid":
		return "width: 100%; padding-left: 1rem; padding-right: 1rem; margin-left: auto; margin-right: auto;"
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

	return ""
}
