/**
 * Computes pointer spotlight coordinates (px) and subtle 3D tilt angles (deg)
 * relative to a bounding box.
 */
export function computeCardPointerMetrics(clientX, clientY, rect, maxTiltDeg = 2.5) {
    const x = clientX - rect.left;
    const y = clientY - rect.top;
    const w = rect.width > 0 ? rect.width : 1;
    const h = rect.height > 0 ? rect.height : 1;
    const nx = Math.max(-0.5, Math.min(0.5, x / w - 0.5));
    const ny = Math.max(-0.5, Math.min(0.5, y / h - 0.5));
    return {
        x: Math.round(x * 10) / 10 || 0,
        y: Math.round(y * 10) / 10 || 0,
        rx: Math.round(-ny * 2 * maxTiltDeg * 100) / 100 || 0,
        ry: Math.round(nx * 2 * maxTiltDeg * 100) / 100 || 0,
    };
}
/**
 * Computes smooth ease-out cubic interpolation for animated telemetry counters.
 */
export function easeOutCubic(progress) {
    const t = Math.max(0, Math.min(1, progress));
    return 1 - Math.pow(1 - t, 3);
}
/**
 * Initializes futuristic interactive visual effects in a browser DOM:
 * - Pointer spotlight & 3D micro-tilt on cards and panels
 * - Magnetic hover & radial glow tracking on buttons
 * - Tactile click pulse feedback
 * - Scroll-aware navbar glass elevation
 * - Telemetry counter animation for [data-<prefix>count]
 */
export function initVisualEffects(doc = globalThis.document, opts = {}) {
    if (!doc || typeof doc.addEventListener !== "function") {
        return () => { };
    }
    const prefix = opts.prefix ?? "kui-";
    const maxTilt = opts.maxTiltDeg ?? 2.5;
    const respectReduced = opts.respectReducedMotion !== false;
    const win = doc.defaultView ?? globalThis;
    const reduced = respectReduced &&
        typeof win?.matchMedia === "function" &&
        win.matchMedia("(prefers-reduced-motion: reduce)").matches;
    const cardSelector = `.kui-card, .kui-metric-card, .kui-stat, .kui-stat-card, .kui-chapter-card, .kui-learning-guide, .card, .metric-card, .stat-card, .chapter-card, .learning-guide, .${prefix}glow-card, [data-${prefix}fx="spotlight"]`;
    const magneticSelector = `.kui-btn-primary, .kui-btn-secondary, .kui-btn-sso, .btn-primary, .btn-secondary, .btn-sso, .${prefix}btn-cyber, [data-${prefix}fx="magnetic"]`;
    let rafId = 0;
    let lastCard = null;
    const onPointerMove = (e) => {
        const target = e.target;
        if (!target || typeof target.closest !== "function")
            return;
        const card = target.closest(cardSelector);
        if (card) {
            if (lastCard && lastCard !== card) {
                lastCard.style.removeProperty("--rx");
                lastCard.style.removeProperty("--ry");
            }
            lastCard = card;
            if (rafId)
                win.cancelAnimationFrame?.(rafId);
            const cx = e.clientX;
            const cy = e.clientY;
            const apply = () => {
                const metrics = computeCardPointerMetrics(cx, cy, card.getBoundingClientRect(), reduced ? 0 : maxTilt);
                card.style.setProperty("--mx", `${metrics.x}px`);
                card.style.setProperty("--my", `${metrics.y}px`);
                if (!reduced) {
                    card.style.setProperty("--rx", `${metrics.rx}deg`);
                    card.style.setProperty("--ry", `${metrics.ry}deg`);
                }
            };
            if (typeof win.requestAnimationFrame === "function") {
                rafId = win.requestAnimationFrame(apply);
            }
            else {
                apply();
            }
        }
        else if (lastCard) {
            lastCard.style.removeProperty("--rx");
            lastCard.style.removeProperty("--ry");
            lastCard = null;
        }
        const mag = target.closest(magneticSelector);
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
    const onPointerOut = (e) => {
        const target = e.target;
        if (!target || typeof target.closest !== "function")
            return;
        const card = target.closest(cardSelector);
        if (card && !card.contains(e.relatedTarget)) {
            card.style.removeProperty("--rx");
            card.style.removeProperty("--ry");
        }
        const mag = target.closest(magneticSelector);
        if (mag && !mag.contains(e.relatedTarget)) {
            mag.style.removeProperty("--mag-x");
            mag.style.removeProperty("--mag-y");
        }
    };
    const onPointerDown = (e) => {
        if (reduced)
            return;
        const target = e.target;
        if (!target || typeof target.closest !== "function")
            return;
        const btn = target.closest(`.kui-btn, .btn, .${prefix}btn-cyber`);
        if (!btn)
            return;
        btn.setAttribute(`data-${prefix}pulse`, "1");
        win.setTimeout?.(() => btn.removeAttribute(`data-${prefix}pulse`), 320);
    };
    const onScroll = () => {
        const scrolled = (win.scrollY ?? doc.documentElement?.scrollTop ?? 0) > 12;
        doc.querySelectorAll("header.kui-navbar, header.kui-topbar, header.kui-top-bar, header.navbar, header.top-bar").forEach((el) => {
            if (scrolled) {
                el.setAttribute(`data-${prefix}scrolled`, "true");
            }
            else {
                el.removeAttribute(`data-${prefix}scrolled`);
            }
        });
    };
    doc.addEventListener("pointermove", onPointerMove, { passive: true });
    doc.addEventListener("pointerout", onPointerOut, { passive: true });
    doc.addEventListener("pointerdown", onPointerDown, { passive: true });
    win.addEventListener?.("scroll", onScroll, { passive: true });
    onScroll();
    // Telemetry counter animation
    if (!reduced && typeof win.IntersectionObserver === "function") {
        const counters = doc.querySelectorAll(`[data-${prefix}count]`);
        if (counters.length > 0) {
            const obs = new win.IntersectionObserver((entries) => {
                entries.forEach((entry) => {
                    if (!entry.isIntersecting)
                        return;
                    const el = entry.target;
                    const targetVal = Number(el.getAttribute(`data-${prefix}count`) || 0);
                    if (!Number.isFinite(targetVal) || targetVal <= 0)
                        return;
                    obs.unobserve(el);
                    const suffix = el.getAttribute(`data-${prefix}count-suffix`) || "";
                    const start = win.performance?.now?.() ?? Date.now();
                    const duration = 680;
                    const step = (now) => {
                        const elapsed = (now || Date.now()) - start;
                        const eased = easeOutCubic(elapsed / duration);
                        el.textContent = `${Math.round(targetVal * eased)}${suffix}`;
                        if (elapsed < duration)
                            win.requestAnimationFrame?.(step);
                    };
                    win.requestAnimationFrame?.(step);
                });
            }, { threshold: 0.2 });
            counters.forEach((c) => obs.observe(c));
        }
    }
    const disposePreloader = initPreloader(doc, { prefix, reduced });
    return () => {
        disposePreloader();
        if (rafId)
            win.cancelAnimationFrame?.(rafId);
        doc.removeEventListener("pointermove", onPointerMove);
        doc.removeEventListener("pointerout", onPointerOut);
        doc.removeEventListener("pointerdown", onPointerDown);
        win.removeEventListener?.("scroll", onScroll);
    };
}
/**
 * Initializes futuristic HUD preloaders matching [data-<prefix>preloader],
 * [data-preloader], .<prefix>preloader, or .preloader.
 */
export function initPreloader(doc = globalThis.document, opts = {}) {
    if (!doc || typeof doc.querySelector !== "function") {
        return () => { };
    }
    const prefix = opts.prefix ?? "kui-";
    const win = doc.defaultView ?? globalThis;
    const reduced = opts.reduced ??
        (typeof win?.matchMedia === "function" &&
            win.matchMedia("(prefers-reduced-motion: reduce)").matches);
    const el = doc.querySelector(`[data-${prefix}preloader], [data-preloader], .${prefix}preloader, .preloader`);
    if (!el)
        return () => { };
    const onceMode = el.getAttribute(`data-${prefix}preloader-once`) ??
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
                return () => { };
            }
            win.sessionStorage?.setItem(storageKey, "1");
        }
        catch {
            // Ignore storage access errors in private contexts.
        }
    }
    const fillEl = el.querySelector(`.${prefix}preloader-bar-fill, .preloader-bar-fill`);
    const pctEl = el.querySelector(`[data-${prefix}preloader-pct], [data-preloader-pct], .${prefix}preloader-pct, .preloader-pct`);
    const statusEl = el.querySelector(`[data-${prefix}preloader-status], [data-preloader-status], .${prefix}preloader-status, .preloader-status`);
    const minMsAttr = Number(el.getAttribute(`data-${prefix}preloader-min-ms`) ??
        el.getAttribute("data-preloader-min-ms") ??
        380);
    const timeoutAttr = Number(el.getAttribute(`data-${prefix}preloader-timeout`) ??
        el.getAttribute("data-preloader-timeout") ??
        3500);
    const minMs = reduced ? 0 : Number.isFinite(minMsAttr) && minMsAttr >= 0 ? minMsAttr : 380;
    const maxWait = Number.isFinite(timeoutAttr) && timeoutAttr > 0 ? timeoutAttr : 3500;
    const startedAt = Date.now();
    let pct = 18;
    let finished = false;
    let timers = [];
    const render = (nextPct, label) => {
        pct = Math.max(0, Math.min(100, Math.round(nextPct)));
        fillEl?.style?.setProperty("--preloader-progress", `${pct}%`);
        if (pctEl)
            pctEl.textContent = `${pct}%`;
        if (statusEl && label)
            statusEl.textContent = label;
    };
    render(18, statusEl?.textContent || "INITIALIZING");
    const tick = win.setInterval?.(() => {
        if (finished)
            return;
        if (pct < 84) {
            const next = pct + Math.max(2, (88 - pct) * 0.18);
            render(next, next >= 55 ? "SYNCING MODULES" : "INITIALIZING");
        }
    }, 110);
    const dismiss = () => {
        if (finished)
            return;
        finished = true;
        if (tick !== undefined)
            win.clearInterval?.(tick);
        render(100, "SYSTEM READY");
        el.classList.add("is-leaving");
        const exitDelay = reduced ? 60 : 380;
        const hideTimer = win.setTimeout?.(() => {
            hideNow();
        }, exitDelay);
        if (typeof hideTimer === "number")
            timers.push(hideTimer);
    };
    const scheduleDismiss = () => {
        if (finished)
            return;
        const elapsed = Date.now() - startedAt;
        const wait = Math.max(0, minMs - elapsed);
        if (wait === 0) {
            dismiss();
            return;
        }
        const t = win.setTimeout?.(dismiss, wait);
        if (typeof t === "number")
            timers.push(t);
    };
    const failsafe = win.setTimeout?.(dismiss, maxWait);
    if (typeof failsafe === "number")
        timers.push(failsafe);
    const onLoad = () => scheduleDismiss();
    if (doc.readyState === "complete") {
        scheduleDismiss();
    }
    else {
        win.addEventListener?.("load", onLoad, { once: true });
    }
    return () => {
        finished = true;
        if (tick !== undefined)
            win.clearInterval?.(tick);
        timers.forEach((t) => win.clearTimeout?.(t));
        timers = [];
        win.removeEventListener?.("load", onLoad);
    };
}
//# sourceMappingURL=effects.js.map