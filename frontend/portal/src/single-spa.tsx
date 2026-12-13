import './styles.css';

import { StrictMode } from 'react';
import { createRoot, type Root } from 'react-dom/client';
import { createBrowserRouter } from 'react-router-dom';

import type { HostChrome } from '@/components/layout/hostChrome';
import { setThemeRoots } from '@/components/theme/themeRoot';
import { selectSession } from '@/features/auth/authSlice';

import { portalIdentity } from './keycloak';
import { toHostNavigation } from './hostNavigation';
import { applyModuleTheme, getPortalApp, PortalRoot } from './PortalApp';
import { setPortalRouter } from './router';
import { portalRoutes } from './routes';
import { readSettings, type PortalProps } from './runtime';

/*
 * The entry the portal shell imports (the manifest's entryUrl). It must export
 * bootstrap, mount and unmount by name. Everything CLIMS renders sits in two
 * containers of its own, both with the `clims-module` class its stylesheet is
 * scoped to: one inside the shell's element, one at the end of <body> for
 * dialogs, menus and tooltips.
 */

const SCOPE_CLASS = 'clims-module';

interface Mounted {
  root: Root;
  host: HTMLElement;
  overlays: HTMLElement;
  router: ReturnType<typeof createBrowserRouter>;
  stopMenuSync: () => void;
}

let mounted: Mounted | null = null;

/** The stylesheet sits next to this file wherever the build is hosted. */
function ensureStylesheet(): void {
  const href = new URL(/* @vite-ignore */ 'style.css', import.meta.url).href;
  if (document.querySelector(`link[data-clims-module][href="${href}"]`)) return;
  const link = document.createElement('link');
  link.rel = 'stylesheet';
  link.href = href;
  link.dataset.climsModule = '';
  document.head.append(link);
}

export function bootstrap(): Promise<void> {
  ensureStylesheet();
  return Promise.resolve();
}

export function mount(props: PortalProps): Promise<void> {
  if (mounted) return Promise.resolve();
  const container = props.domElement;
  if (!container)
    return Promise.reject(new Error('The portal gave CLIMS no element to render into.'));
  const settings = readSettings(props);

  const host = document.createElement('div');
  host.className = `${SCOPE_CLASS} clims-module-root`;
  container.append(host);
  const overlays = document.createElement('div');
  overlays.className = `${SCOPE_CLASS} clims-module-overlays`;
  document.body.append(overlays);
  setThemeRoots([host, overlays]);

  const result = getPortalApp(settings);
  // The portal lists CLIMS's pages in its side panel when it can; older portals
  // pass no navigation, and CLIMS keeps its own top bar and sidebar.
  const navigation = typeof props.navigation?.set === 'function' ? props.navigation : null;
  const hostChrome: HostChrome | null = navigation
    ? {
        showMenu: (workspaces, current) => {
          navigation.set(toHostNavigation(workspaces, current, settings.basename));
        },
      }
    : null;
  if (result.app) applyModuleTheme(result.app.preferences, hostChrome !== null);
  // Signed out of CLIMS: the panel goes back to the manifest's entry.
  const app = result.app;
  const stopMenuSync =
    navigation && app
      ? app.store.subscribe(() => {
          if (!selectSession(app.store.getState())) navigation.clear();
        })
      : () => undefined;
  const identity = settings.keycloak ? portalIdentity(settings.keycloak) : null;
  const router = createBrowserRouter(portalRoutes(identity), { basename: settings.basename });
  setPortalRouter(router);

  const root = createRoot(host);
  root.render(
    <StrictMode>
      <PortalRoot result={result} router={router} overlays={overlays} hostChrome={hostChrome} />
    </StrictMode>,
  );
  mounted = { root, host, overlays, router, stopMenuSync };
  return Promise.resolve();
}

export function unmount(): Promise<void> {
  if (!mounted) return Promise.resolve();
  const { root, host, overlays, router, stopMenuSync } = mounted;
  mounted = null;
  stopMenuSync();
  root.unmount();
  router.dispose();
  setPortalRouter(null);
  setThemeRoots(null);
  host.remove();
  overlays.remove();
  return Promise.resolve();
}
