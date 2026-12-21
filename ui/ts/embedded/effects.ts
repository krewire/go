import type { VisualEffectsOptions } from "./effects/metrics.ts";
import { initPointerEffects } from "./effects/pointer.ts";
import { initNavbarScroll } from "./effects/navbar.ts";
import { initTelemetryCounters } from "./effects/counters.ts";
import { initPreloader } from "./effects/preloader.ts";

export type { VisualEffectsOptions, PointerCoords } from "./effects/metrics.ts";
export { computeCardPointerMetrics, easeOutCubic } from "./effects/metrics.ts";
export { initPointerEffects } from "./effects/pointer.ts";
export { initNavbarScroll } from "./effects/navbar.ts";
export { initTelemetryCounters } from "./effects/counters.ts";
export type { PreloaderOptions } from "./effects/preloader.ts";
export { initPreloader } from "./effects/preloader.ts";

/**
 * Initializes futuristic Krewire UI interactive visual effects:
 * - Cursor spotlight & 3D tilt on cards
 * - Magnetic pull & glow tracking on primary/secondary buttons
 * - Button press pulse feedback
 * - Navbar scroll state ([data-<prefix>scrolled="true"])
 * - Telemetry counter animation for [data-<prefix>count]
 * - Futuristic HUD preloader ([data-<prefix>preloader] / .preloader)
 */
export function initVisualEffects(
  doc: Document = globalThis.document,
  opts: VisualEffectsOptions = {},
): () => void {
  if (!doc || typeof doc.addEventListener !== "function") {
    return () => {};
  }

  const prefix = opts.prefix ?? "kui-";
  const maxTilt = opts.maxTiltDeg ?? 2.5;
  const respectReduced = opts.respectReducedMotion !== false;
  const win = doc.defaultView ?? globalThis;
  const reduced =
    respectReduced &&
    typeof win?.matchMedia === "function" &&
    win.matchMedia("(prefers-reduced-motion: reduce)").matches;

  const disposePointer = initPointerEffects(doc, { prefix, maxTilt, reduced });
  const disposeNavbar = initNavbarScroll(doc, { prefix });
  const disposeCounters = initTelemetryCounters(doc, { prefix, reduced });
  const disposePreloader = initPreloader(doc, { prefix, reduced });

  return () => {
    disposePreloader();
    disposeCounters();
    disposeNavbar();
    disposePointer();
  };
}
