/*
 * The elements that carry the theme class and the design tokens. On its own
 * site the app owns the page, so that is <html>. Embedded in another page (the
 * MoH portal, see portal/), the app owns only its own containers: the host sets
 * them once, before the app renders, and the portal's <html> is never touched.
 */
let roots: readonly HTMLElement[] | null = null;

/** Where the theme goes: <html>, unless a host page has set its own containers. */
export function themeRoots(): readonly HTMLElement[] {
  return roots ?? [document.documentElement];
}

/** The element whose computed style holds the design tokens. */
export function primaryThemeRoot(): HTMLElement {
  return themeRoots()[0] ?? document.documentElement;
}

/** Called once by a host page that embeds the app. `null` goes back to <html>. */
export function setThemeRoots(elements: readonly HTMLElement[] | null): void {
  roots = elements && elements.length > 0 ? [...elements] : null;
}
