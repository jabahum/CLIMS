import { useEffect, useLayoutEffect, useRef, useState } from 'react';
import { createPortal } from 'react-dom';
import { createBrowserRouter } from 'react-router-dom';

import type { HostChrome } from '@/components/layout/hostChrome';
import { setThemeRoots } from '@/components/theme/themeRoot';
import { selectSession } from '@/features/auth/authSlice';

import { readSettings, type PortalProps } from './config/runtime';
import { toHostNavigation } from './microfrontend/hostNavigation';
import { portalIdentity } from './microfrontend/keycloak';
import { applyModuleTheme, getPortalApp, PortalRoot } from './microfrontend/PortalApp';
import { setPortalRouter } from './microfrontend/router';
import { portalRoutes } from './microfrontend/routes';

/*
 * What the portal shell renders, through the lifecycle helper of
 * @moh-sso/microfrontend (src/single-spa.tsx), as the partners portal does.
 *
 * Everything CLIMS renders sits in two containers of its own, both with the
 * `clims-module` class its stylesheet is scoped to: one inside the element the
 * shell gives the module, one at the end of <body> for dialogs, menus and
 * tooltips. Both are made before the first render, so the theme goes on them
 * and never on the portal's <html>; the app renders into the first through a
 * React portal.
 */

export type ClimsMountProps = PortalProps;

const SCOPE_CLASS = 'clims-module';

interface Module {
  host: HTMLElement;
  overlays: HTMLElement;
  router: ReturnType<typeof createBrowserRouter>;
  result: ReturnType<typeof getPortalApp>;
  hostChrome: HostChrome | null;
  navigation: NonNullable<PortalProps['navigation']> | null;
}

function startModule(props: PortalProps): Module {
  const settings = readSettings(props);

  const host = document.createElement('div');
  host.className = `${SCOPE_CLASS} clims-module-root`;
  const overlays = document.createElement('div');
  overlays.className = `${SCOPE_CLASS} clims-module-overlays`;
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

  const identity = settings.keycloak ? portalIdentity(settings.keycloak) : null;
  const router = createBrowserRouter(portalRoutes(identity), { basename: settings.basename });
  setPortalRouter(router);

  return { host, overlays, router, result, hostChrome, navigation };
}

export function AppRoot(props: ClimsMountProps) {
  const [module] = useState(() => startModule(props));
  const anchor = useRef<HTMLDivElement>(null);

  useLayoutEffect(() => {
    anchor.current?.append(module.host);
    document.body.append(module.overlays);
    return () => {
      module.host.remove();
      module.overlays.remove();
    };
  }, [module]);

  // Signed out of CLIMS: the panel goes back to the manifest's entry.
  useEffect(() => {
    const { navigation, result } = module;
    const app = result.app;
    if (!navigation || !app) return undefined;
    return app.store.subscribe(() => {
      if (!selectSession(app.store.getState())) navigation.clear();
    });
  }, [module]);

  useEffect(
    () => () => {
      module.router.dispose();
      setPortalRouter(null);
      setThemeRoots(null);
    },
    [module],
  );

  return (
    <div ref={anchor} className="clims-module-anchor">
      {createPortal(
        <PortalRoot
          result={module.result}
          router={module.router}
          overlays={module.overlays}
          hostChrome={module.hostChrome}
        />,
        module.host,
      )}
    </div>
  );
}
