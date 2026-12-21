import { computeCardPointerMetrics } from "./metrics.ts";

export interface PointerEffectsOptions {
  prefix: string;
  maxTilt: number;
  reduced: boolean;
}

/**
 * Initializes card spotlight/3D tilt tracking, magnetic button hover,
 * and button press pulse feedback.
 */
export function initPointerEffects(
  doc: Document,
  opts: PointerEffectsOptions,
): () => void {
  const { prefix, maxTilt, reduced } = opts;
  const win = doc.defaultView ?? globalThis;

  const cardSelector = `.kui-card, .kui-metric-card, .kui-stat, .kui-stat-card, .kui-chapter-card, .kui-learning-guide, .card, .metric-card, .stat-card, .chapter-card, .learning-guide, .${prefix}glow-card, [data-${prefix}fx="spotlight"]`;
  const magneticSelector = `.kui-btn-primary, .kui-btn-secondary, .kui-btn-sso, .btn-primary, .btn-secondary, .btn-sso, .${prefix}btn-cyber, [data-${prefix}fx="magnetic"]`;

  let rafId = 0;
  let lastCard: HTMLElement | null = null;

  const onPointerMove = (e: PointerEvent) => {
    const target = e.target as HTMLElement | null;
    if (!target || typeof target.closest !== "function") return;

    const card = target.closest(cardSelector) as HTMLElement | null;
    if (card) {
      if (lastCard && lastCard !== card) {
        lastCard.style.removeProperty("--rx");
        lastCard.style.removeProperty("--ry");
      }
      lastCard = card;
      if (rafId) win.cancelAnimationFrame?.(rafId);
      const cx = e.clientX;
      const cy = e.clientY;
      const apply = () => {
        const metrics = computeCardPointerMetrics(
          cx,
          cy,
          card.getBoundingClientRect(),
          reduced ? 0 : maxTilt,
        );
        card.style.setProperty("--mx", `${metrics.x}px`);
        card.style.setProperty("--my", `${metrics.y}px`);
        if (!reduced) {
          card.style.setProperty("--rx", `${metrics.rx}deg`);
          card.style.setProperty("--ry", `${metrics.ry}deg`);
        }
      };
      if (typeof win.requestAnimationFrame === "function") {
        rafId = win.requestAnimationFrame(apply);
      } else {
        apply();
      }
    } else if (lastCard) {
      lastCard.style.removeProperty("--rx");
      lastCard.style.removeProperty("--ry");
      lastCard = null;
    }

    const mag = target.closest(magneticSelector) as HTMLElement | null;
    if (mag) {
      const r = mag.getBoundingClientRect();
      mag.style.setProperty("--btn-mx", `${Math.round((e.clientX - r.left) * 10) / 10}px`);
      mag.style.setProperty("--btn-my", `${Math.round((e.clientY - r.top) * 10) / 10}px`);
      if (!reduced) {
        const dx = Math.round((e.clientX - r.left - r.width / 2) * 0.1 * 10) / 10;
        const dy = Math.round((e.clientY - r.top - r.height / 2) * 0.1 * 10) / 10;
        mag.style.setProperty("--mag-x", `${dx}px`);
        mag.style.setProperty("--mag-y", `${dy}px`);
      }
    }
  };

  const onPointerOut = (e: PointerEvent) => {
    const target = e.target as HTMLElement | null;
    if (!target || typeof target.closest !== "function") return;
    const card = target.closest(cardSelector) as HTMLElement | null;
    if (card && !card.contains(e.relatedTarget as Node | null)) {
      card.style.removeProperty("--rx");
      card.style.removeProperty("--ry");
    }
    const mag = target.closest(magneticSelector) as HTMLElement | null;
    if (mag && !mag.contains(e.relatedTarget as Node | null)) {
      mag.style.removeProperty("--mag-x");
      mag.style.removeProperty("--mag-y");
    }
  };

  const onPointerDown = (e: PointerEvent) => {
    if (reduced) return;
    const target = e.target as HTMLElement | null;
    if (!target || typeof target.closest !== "function") return;
    const btn = target.closest(`.kui-btn, .btn, .${prefix}btn-cyber`) as HTMLElement | null;
    if (!btn) return;
    btn.setAttribute(`data-${prefix}pulse`, "1");
    win.setTimeout?.(() => btn.removeAttribute(`data-${prefix}pulse`), 320);
  };

  doc.addEventListener("pointermove", onPointerMove, { passive: true });
  doc.addEventListener("pointerout", onPointerOut, { passive: true });
  doc.addEventListener("pointerdown", onPointerDown, { passive: true });

  return () => {
    if (rafId) win.cancelAnimationFrame?.(rafId);
    doc.removeEventListener("pointermove", onPointerMove);
    doc.removeEventListener("pointerout", onPointerOut);
    doc.removeEventListener("pointerdown", onPointerDown);
  };
}
