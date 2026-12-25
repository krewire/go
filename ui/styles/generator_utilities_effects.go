package styles

func resolveEffectsUtility(cls string) string {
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
		return "animation: pulse 2s cubic-bezier(0.4, 0, 0.6, 1) infinite;"
	case "animate-spin":
		return "animation: spin 1s linear infinite;"
	}
	return ""
}
