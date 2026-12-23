export interface NavbarScrollOptions {
  prefix: string;
}

/**
 * Tracks scroll offset to toggle [data-<prefix>scrolled="true"] on headers.
 */
export function initNavbarScroll(
  doc: Document,
  opts: NavbarScrollOptions,
): () => void {
  const { prefix } = opts;
  const win = doc.defaultView ?? globalThis;

  const onScroll = () => {
    const scrolled = (win.scrollY ?? doc.documentElement?.scrollTop ?? 0) > 12;
    doc.querySelectorAll(`header.${prefix}navbar, header.${prefix}topbar, header.${prefix}top-bar, header.navbar, header.top-bar`).forEach((el) => {
      if (scrolled) {
        el.setAttribute(`data-${prefix}scrolled`, "true");
      } else {
        el.removeAttribute(`data-${prefix}scrolled`);
      }
    });
  };

  win.addEventListener?.("scroll", onScroll, { passive: true });
  onScroll();

  return () => {
    win.removeEventListener?.("scroll", onScroll);
  };
}
