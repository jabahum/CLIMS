import type { createBrowserRouter } from 'react-router-dom';

type Router = ReturnType<typeof createBrowserRouter>;

/*
 * The mounted module's router, for the one caller outside React that needs it
 * (shims/replaceAddress.ts). Set while mounted, cleared on unmount.
 */
let current: Router | null = null;

export function portalRouter(): Router | null {
  return current;
}

export function setPortalRouter(router: Router | null): void {
  current = router;
}
