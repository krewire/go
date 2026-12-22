export interface PreloaderOptions {
  /** Attribute/class prefix, defaults to "kui-". */
  prefix?: string;
  /** Respect reduced motion (disables artificial hold delay). */
  reduced?: boolean;
  /** Only reveal the preloader if loading takes longer than this (ms). Defaults to 250. */
  delayMs?: number;
}

/**
 * Initializes futuristic HUD preloaders matching [data-<prefix>preloader],
 * [data-preloader], .<prefix>preloader, or .preloader.
 */
export function initPreloader(
  doc: Document = globalThis.document,
  opts: PreloaderOptions = {},
): () => void {
  if (!doc || typeof doc.querySelector !== "function") {
    return () => {};
  }

  const prefix = opts.prefix ?? "kui-";
  const win = doc.defaultView ?? globalThis;
  const reduced =
    opts.reduced ??
    (typeof win?.matchMedia === "function" &&
      win.matchMedia("(prefers-reduced-motion: reduce)").matches);

  const el = doc.querySelector(
    `[data-${prefix}preloader], [data-preloader], .${prefix}preloader, .preloader`,
  ) as HTMLElement | null;
  if (!el) return () => {};

  const onceMode =
    el.getAttribute(`data-${prefix}preloader-once`) ??
    el.getAttribute("data-preloader-once") ??
    "";
  const storageKey = `${prefix}preloader_seen`;

  const hideNow = () => {
    el.classList.add("is-hidden");
    el.setAttribute("aria-hidden", "true");
  };

  if (onceMode === "session") {
    try {
      if (win.sessionStorage?.getItem(storageKey) === "1") {
        hideNow();
        return () => {};
      }
      win.sessionStorage?.setItem(storageKey, "1");
    } catch {
      // Ignore storage access errors in private contexts.
    }
  }

  const fillEl = el.querySelector(
    `.${prefix}preloader-bar-fill, .preloader-bar-fill`,
  ) as HTMLElement | null;
  const pctEl = el.querySelector(
    `[data-${prefix}preloader-pct], [data-preloader-pct], .${prefix}preloader-pct, .preloader-pct`,
  ) as HTMLElement | null;
  const statusEl = el.querySelector(
    `[data-${prefix}preloader-status], [data-preloader-status], .${prefix}preloader-status, .preloader-status`,
  ) as HTMLElement | null;

  const delayAttr = Number(
    el.getAttribute(`data-${prefix}preloader-delay`) ??
      el.getAttribute("data-preloader-delay") ??
      opts.delayMs ??
      250,
  );
  const delayMs = Number.isFinite(delayAttr) && delayAttr >= 0 ? delayAttr : 250;
  const minMsAttr = Number(
    el.getAttribute(`data-${prefix}preloader-min-ms`) ??
      el.getAttribute("data-preloader-min-ms") ??
      0,
  );
  const timeoutAttr = Number(
    el.getAttribute(`data-${prefix}preloader-timeout`) ??
      el.getAttribute("data-preloader-timeout") ??
      3500,
  );
  const minMs = reduced ? 0 : Number.isFinite(minMsAttr) && minMsAttr >= 0 ? minMsAttr : 0;
  const maxWait = Number.isFinite(timeoutAttr) && timeoutAttr > 0 ? timeoutAttr : 3500;
  const startedAt = Date.now();

  let pct = 18;
  let shown = false;
  let finished = false;
  let tick: number | undefined;
  let timers: number[] = [];

  if (doc.readyState === "complete") {
    hideNow();
    return () => {};
  }

  const render = (nextPct: number, label?: string) => {
    pct = Math.max(0, Math.min(100, Math.round(nextPct)));
    fillEl?.style?.setProperty("--preloader-progress", `${pct}%`);
    if (pctEl) pctEl.textContent = `${pct}%`;
    if (statusEl && label) statusEl.textContent = label;
  };

  const reveal = () => {
    if (finished || shown) return;
    shown = true;
    el.classList.remove("is-hidden");
    el.setAttribute("aria-hidden", "false");
    render(18, statusEl?.textContent || "INITIALIZING");
    tick = win.setInterval?.(() => {
      if (finished) return;
      if (pct < 84) {
        const next = pct + Math.max(2, (88 - pct) * 0.18);
        render(next, next >= 55 ? "SYNCING MODULES" : "INITIALIZING");
      }
    }, 110);
  };

  if (delayMs > 0) {
    hideNow();
    const showTimer = win.setTimeout?.(reveal, delayMs);
    if (typeof showTimer === "number") timers.push(showTimer);
  } else {
    reveal();
  }

  const dismiss = () => {
    if (finished) return;
    finished = true;
    if (tick !== undefined) win.clearInterval?.(tick);
    if (!shown) {
      hideNow();
      return;
    }
    render(100, "SYSTEM READY");
    el.classList.add("is-leaving");
    const exitDelay = reduced ? 60 : 380;
    const hideTimer = win.setTimeout?.(() => {
      hideNow();
    }, exitDelay);
    if (typeof hideTimer === "number") timers.push(hideTimer);
  };

  const scheduleDismiss = () => {
    if (finished) return;
    const elapsed = Date.now() - startedAt;
    const wait = Math.max(0, minMs - elapsed);
    if (wait === 0) {
      dismiss();
      return;
    }
    const t = win.setTimeout?.(dismiss, wait);
    if (typeof t === "number") timers.push(t);
  };

  const failsafe = win.setTimeout?.(dismiss, maxWait);
  if (typeof failsafe === "number") timers.push(failsafe);

  const onLoad = () => scheduleDismiss();
  if (doc.readyState === "complete") {
    scheduleDismiss();
  } else {
    win.addEventListener?.("load", onLoad, { once: true });
  }

  return () => {
    finished = true;
    if (tick !== undefined) win.clearInterval?.(tick);
    timers.forEach((t) => win.clearTimeout?.(t));
    timers = [];
    win.removeEventListener?.("load", onLoad);
  };
}
