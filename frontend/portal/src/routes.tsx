/// <reference types="vite/client" />
import { useEffect, type ComponentType, type ReactNode } from 'react';
import { Navigate, Outlet, useNavigate, useRouteError, type RouteObject } from 'react-router-dom';

import { ErrorBoundary } from '@/components/ErrorBoundary';
import { PageLoader } from '@/components/states/PageLoader';
import { useSignOut } from '@/features/auth/hooks';
import { RedirectIfSignedIn } from '@/navigation/guards';
import { HOME_PATH, ONBOARDING_PATH, SIGN_IN_PATH, SSO_COMPLETE_PATH } from '@/navigation/paths';

import { PortalSignIn } from './PortalSignIn';
import type { PortalIdentity } from './keycloak';
import { SIGN_OUT_PATH } from './runtime';

/*
 * The portal build's routes, made from the same files Next.js routes to: every
 * `page.tsx` under src/app/(app), inside that group's layout (the guard and the
 * app shell), as src/test/AppUnderTest.tsx does for the tests. A page added to
 * the app is therefore in the portal build too, with no change here.
 *
 * Left out: the root layout (the <html> document), the catch-all page (its
 * not-found screen is the `*` route below), and the public pages. Inside the
 * portal the person is already signed in, so sign-in is the silent portal
 * sign-in, and invitation links (onboarding) open on CLIMS's own site.
 */

interface PageModule {
  default: ComponentType;
}
interface LayoutModule {
  default: ComponentType<{ children: ReactNode }>;
}

const pageModules = import.meta.glob<PageModule>([
  '../../src/app/(app)/**/page.tsx',
  '!../../src/app/(app)/**/\\[...notFound\\]/page.tsx',
]);
const appLayout = import.meta.glob<LayoutModule>('../../src/app/(app)/layout.tsx', {
  eager: true,
});
const appNotFound = import.meta.glob<PageModule>('../../src/app/(app)/not-found.tsx', {
  eager: true,
});

const only = <T,>(modules: Record<string, T>): T => {
  const [module] = Object.values(modules);
  if (!module) throw new Error('A file the portal routes depend on is missing from src/app.');
  return module;
};

const AppLayout = only(appLayout).default;
const NotFound = only(appNotFound).default;

/** `../../src/app/(app)/moh/orders/[id]/page.tsx` → `moh/orders/:id`. */
export function routePath(file: string): string {
  return file
    .replace(/^.*\/src\/app\//, '')
    .replace(/\/?page\.tsx$/, '')
    .split('/')
    .filter((segment) => segment !== '' && !segment.startsWith('('))
    .map((segment) => segment.replace(/^\[(.+)\]$/, ':$1'))
    .join('/');
}

/** Hands a route's error to the app's own boundary, so it looks like any other failed screen. */
function RouteError() {
  const error = useRouteError();
  return (
    <ErrorBoundary>
      <Rethrow error={error} />
    </ErrorBoundary>
  );
}

function Rethrow({ error }: { error: unknown }): never {
  throw error instanceof Error ? error : new Error(String(error));
}

function SignedInLayout() {
  return (
    <AppLayout>
      <Outlet />
    </AppLayout>
  );
}

/**
 * "Sign out of CLIMS" in the portal's side panel: ends the CLIMS session only,
 * then shows the sign-in page, which says so and offers to open CLIMS again.
 */
function PortalSignOut() {
  const signOut = useSignOut();
  const navigate = useNavigate();
  useEffect(() => {
    signOut();
    void navigate(SIGN_IN_PATH, { replace: true });
  }, [signOut, navigate]);
  return <PageLoader />;
}

export function portalRoutes(identity: PortalIdentity | null): RouteObject[] {
  const pages: RouteObject[] = Object.entries(pageModules).map(([file, load]) => ({
    path: routePath(file),
    lazy: async () => ({ Component: (await load()).default }),
  }));

  return [
    {
      errorElement: <RouteError />,
      // While the first screen's code loads.
      hydrateFallbackElement: <PageLoader />,
      children: [
        {
          path: SIGN_IN_PATH,
          element: (
            <RedirectIfSignedIn>
              <PortalSignIn identity={identity} />
            </RedirectIfSignedIn>
          ),
        },
        { path: SIGN_OUT_PATH, element: <PortalSignOut /> },
        // The API's own sign-in flow ends on CLIMS's site, never here.
        { path: SSO_COMPLETE_PATH, element: <Navigate to={SIGN_IN_PATH} replace /> },
        { path: ONBOARDING_PATH, element: <Navigate to={HOME_PATH} replace /> },
        { index: true, element: <Navigate to={HOME_PATH} replace /> },
        {
          element: <SignedInLayout />,
          children: [...pages, { path: '*', element: <NotFound /> }],
        },
      ],
    },
  ];
}
