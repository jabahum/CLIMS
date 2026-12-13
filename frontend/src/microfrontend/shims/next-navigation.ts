import { useMemo } from 'react';
import {
  useLocation,
  useNavigate,
  useParams as useRouterParams,
  useSearchParams as useRouterSearchParams,
  type Params,
} from 'react-router-dom';

/*
 * `next/navigation` for the portal build, backed by React Router. The app's
 * screens call these hooks exactly as under Next.js; paths stay app paths
 * (`/moh/orders`) because the router is rooted at the portal's basename.
 */

interface NavigateOptions {
  scroll?: boolean;
}

export interface AppRouterInstance {
  push(href: string, options?: NavigateOptions): void;
  replace(href: string, options?: NavigateOptions): void;
  back(): void;
  forward(): void;
  refresh(): void;
  prefetch(href: string): void;
}

export function useRouter(): AppRouterInstance {
  const navigate = useNavigate();
  // Stable for the life of the router, as Next.js's is: effects list it as a dependency.
  return useMemo(
    () => ({
      push: (href, options) => {
        void navigate(href, { preventScrollReset: options?.scroll === false });
      },
      replace: (href, options) => {
        void navigate(href, { replace: true, preventScrollReset: options?.scroll === false });
      },
      back: () => {
        void navigate(-1);
      },
      forward: () => {
        void navigate(1);
      },
      // Data comes from React Query, which refetches on its own; there is no server render to redo.
      refresh: () => undefined,
      prefetch: () => undefined,
    }),
    [navigate],
  );
}

/** The app path, without the portal's basename. */
export function usePathname(): string {
  return useLocation().pathname;
}

export function useSearchParams(): URLSearchParams {
  return useRouterSearchParams()[0];
}

// Generic like Next.js's own, so `useParams<{ id: string }>()` compiles against either.
// eslint-disable-next-line @typescript-eslint/no-unnecessary-type-parameters
export function useParams<T extends Params = Params>(): T {
  return useRouterParams() as T;
}

export function redirect(href: string): never {
  throw new Error(`redirect("${href}") is server-only and is not used in the portal build.`);
}

export function notFound(): never {
  throw new Error('notFound() is server-only and is not used in the portal build.');
}
