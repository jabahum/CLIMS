import { portalRouter } from '../router';

/**
 * `@/navigation/replaceAddress` for the portal build. The app lives under the
 * portal's path, so the router writes the address (it adds the basename and
 * keeps its hooks in step) instead of the History API.
 */
export function replaceAddress(href: string): void {
  void portalRouter()?.navigate(href, { replace: true, preventScrollReset: true });
}
