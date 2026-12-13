// The module's scoped stylesheet; imported here, not by the public entries, so their type declarations do not name it.
import '@/styles/microfrontend.css';

import type { QueryClient } from '@tanstack/react-query';
import type { createBrowserRouter } from 'react-router-dom';
import { RouterProvider } from 'react-router-dom';
import { toast } from 'sonner';

import { ErrorBoundary } from '@/components/ErrorBoundary';
import { HostChromeProvider, type HostChrome } from '@/components/layout/hostChrome';
import { applyTheme, loadTheme } from '@/components/theme/theme';
import { themeRoots } from '@/components/theme/themeRoot';
import { OverlayContainerProvider } from '@/components/ui/overlay-container';
import { ConfigError, parseConfig, type AppConfig } from '@/config/env';
import {
  selectCurrentUser,
  selectSession,
  selectToken,
  sessionEnded,
} from '@/features/auth/authSlice';
import { createSessionRefresher } from '@/features/auth/refresh';
import { createSessionStore } from '@/features/auth/session';
import { createHttpClient, type HttpClient } from '@/lib/api';
import { createQueryClient } from '@/lib/query/queryClient';
import { getBrowserStorage } from '@/lib/storage/browserStorage';
import { createMemoryStorage, type StorageLike } from '@/lib/storage/jsonStorage';
import { AppProviders } from '@/providers/AppProviders';
import { createAppStore, type AppStore } from '@/store/store';

import type { ModuleSettings } from '@/config/runtime';
import { trackPortalSignOut } from './signOut';

export interface PortalApp {
  config: AppConfig;
  /** UI preferences (theme, sidebar), in the portal origin's localStorage. Never the session. */
  preferences: StorageLike;
  store: AppStore;
  queryClient: QueryClient;
  http: HttpClient;
}

/*
 * The portal build's composition root, the counterpart of src/providers/AppRoot.
 * The differences are deliberate:
 *
 * - The session lives in memory only. The portal page belongs to another
 *   origin's app, so CLIMS keeps no token in its storage; a reload signs in
 *   again silently through the portal (PortalSignIn).
 * - An expired session is not announced: the guard sends the person to the
 *   module's sign-in, which starts a new one without asking.
 */
function createPortalApp(settings: ModuleSettings): PortalApp {
  const config = parseConfig({
    NEXT_PUBLIC_API_BASE_URL: settings.apiBaseUrl,
    NEXT_PUBLIC_MAP_TILES: settings.mapTiles,
    NEXT_PUBLIC_MAP_ATTRIBUTION: settings.mapAttribution,
  });
  if (!/^https?:\/\//.test(config.apiBaseUrl)) {
    // A path would resolve against the portal, not CLIMS.
    throw new ConfigError(
      'apiBaseUrl in the CLIMS manifest must be the full address of the CLIMS API, such as https://clims.health.go.ug/api/v1.',
    );
  }
  const preferences = getBrowserStorage();
  const sessionStore = createSessionStore(createMemoryStorage());
  const store = createAppStore({ sessionStore });
  trackPortalSignOut(store);

  const queryClient = createQueryClient({
    onMutationError: (error) => {
      if (error.kind !== 'unauthorized') toast.error(error.message);
    },
  });

  let cachedFor = selectCurrentUser(store.getState())?.id ?? null;
  let sessionGeneration = 0;
  store.subscribe(() => {
    const userId = selectCurrentUser(store.getState())?.id ?? null;
    if (userId === cachedFor) return;
    sessionGeneration += 1;
    if (cachedFor !== null) queryClient.clear();
    cachedFor = userId;
  });

  const http: HttpClient = createHttpClient({
    baseUrl: config.apiBaseUrl,
    getToken: () => selectToken(store.getState()),
    getSessionGeneration: () => sessionGeneration,
    refresh: createSessionRefresher(
      store,
      () => http,
      () => sessionStore.load(),
    ),
    onUnauthorized: (rejectedToken) => {
      const session = selectSession(store.getState());
      if (!session) return;
      if (rejectedToken !== null && rejectedToken !== session.token) return;
      store.dispatch(sessionEnded());
      queryClient.clear();
    },
  });

  return { config, preferences, store, queryClient, http };
}

type PortalAppResult = { app: PortalApp; error: null } | { app: null; error: ConfigError };

/*
 * One app per page load and API, kept across unmount and mount: leaving CLIMS
 * for another portal page and coming back keeps the session and the cache, as
 * a tab of CLIMS's own site would.
 */
let created: { key: string; result: PortalAppResult } | undefined;

export function getPortalApp(settings: ModuleSettings): PortalAppResult {
  const key = settings.apiBaseUrl ?? '';
  if (created?.key === key) return created.result;
  let result: PortalAppResult;
  try {
    result = { app: createPortalApp(settings), error: null };
  } catch (error) {
    if (!(error instanceof ConfigError)) throw error;
    console.error(error);
    result = { app: null, error };
  }
  created = { key, result };
  return result;
}

/**
 * Puts the theme on the module's containers before the first render: the
 * portal's (always light) when the portal draws the frame, otherwise the one
 * remembered from CLIMS's own theme switch.
 */
export function applyModuleTheme(preferences: StorageLike, framedByPortal: boolean): void {
  const theme = framedByPortal ? 'light' : loadTheme(preferences);
  for (const root of themeRoots()) applyTheme(root, theme);
}

interface PortalRootProps {
  result: PortalAppResult;
  router: ReturnType<typeof createBrowserRouter>;
  overlays: HTMLElement;
  /** Set when the portal lists CLIMS's pages in its side panel. */
  hostChrome: HostChrome | null;
}

export function PortalRoot({ result, router, overlays, hostChrome }: PortalRootProps) {
  if (result.error) {
    return (
      <p role="alert" className="max-w-2xl p-8 font-sans">
        The CLIMS module is not configured correctly and cannot start. {result.error.message}
      </p>
    );
  }
  const { app } = result;
  return (
    <ErrorBoundary>
      <OverlayContainerProvider container={overlays}>
        <AppProviders
          config={app.config}
          store={app.store}
          queryClient={app.queryClient}
          http={app.http}
          storage={app.preferences}
        >
          <HostChromeProvider value={hostChrome}>
            <RouterProvider router={router} />
          </HostChromeProvider>
        </AppProviders>
      </OverlayContainerProvider>
    </ErrorBoundary>
  );
}
