import { easeOutCubic } from "./metrics.ts";

export interface TelemetryCountersOptions {
  prefix: string;
  reduced: boolean;
}

/**
 * Animates numeric counters matching [data-<prefix>count] when scrolled into view.
 */
export function initTelemetryCounters(
  doc: Document,
  opts: TelemetryCountersOptions,
): () => void {
  const { prefix, reduced } = opts;
  const win = doc.defaultView ?? globalThis;

  if (reduced || typeof win.IntersectionObserver !== "function") {
    return () => {};
  }

  const counters = doc.querySelectorAll(`[data-${prefix}count]`);
  if (counters.length === 0) {
    return () => {};
  }

  const obs = new win.IntersectionObserver((entries) => {
    entries.forEach((entry) => {
      if (!entry.isIntersecting) return;
      const el = entry.target as HTMLElement;
      const targetVal = Number(el.getAttribute(`data-${prefix}count`) || 0);
      if (!Number.isFinite(targetVal) || targetVal <= 0) return;
      obs.unobserve(el);
      const suffix = el.getAttribute(`data-${prefix}count-suffix`) || "";
      const start = win.performance?.now?.() ?? Date.now();
      const duration = 680;
      const step = (now: number) => {
        const elapsed = (now || Date.now()) - start;
        const eased = easeOutCubic(elapsed / duration);
        el.textContent = `${Math.round(targetVal * eased)}${suffix}`;
        if (elapsed < duration) win.requestAnimationFrame?.(step);
      };
      win.requestAnimationFrame?.(step);
    });
  }, { threshold: 0.2 });

  counters.forEach((c) => obs.observe(c));

  return () => {
    obs.disconnect();
  };
}
