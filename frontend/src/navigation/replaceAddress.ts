/**
 * Rewrites the address bar without a navigation, for state kept in the query
 * (a map's filters and selection). Next.js follows History API calls, so
 * `usePathname` and `useSearchParams` stay in step. `href` is an app path such
 * as `/moh/hotspot-map?colour=status`.
 *
 * The portal build (portal/) replaces this module: there the app lives under
 * the portal's own path, so the router writes the address instead.
 */
export function replaceAddress(href: string): void {
  window.history.replaceState(null, '', href);
}
