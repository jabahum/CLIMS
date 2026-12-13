import { createReactMicrofrontendLifecycle } from '@moh-sso/microfrontend';

import { AppRoot } from './root.component';

/*
 * The entry the portal shell imports: `@moh-sso/clims/single-spa` from npm, or
 * the manifest's entryUrl. It exports bootstrap, mount and unmount by name,
 * made by the shared lifecycle helper as in the partners portal. CLIMS brings
 * its own dialogs, toasts and header, so only the helper's Redux provider (the
 * portal's auth state) is kept. The stylesheet is imported by
 * microfrontend/PortalApp.tsx and linked by the build (vite.lib.config.mts,
 * cssInjectedByJs).
 */
export const { bootstrap, mount, unmount } = createReactMicrofrontendLifecycle(AppRoot, {
  withModal: false,
  withToast: false,
  withHeaderPanel: false,
});

export { AppRoot, type ClimsMountProps } from './root.component';
export { climsRoute } from './routes';
