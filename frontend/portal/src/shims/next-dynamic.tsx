import { lazy, Suspense, type ComponentType, type ReactNode } from 'react';

/*
 * `next/dynamic` for the portal build: React.lazy with the loading component as
 * the fallback. Everything renders in the browser, so `ssr` has nothing to do.
 */
interface DynamicOptions {
  ssr?: boolean;
  loading?: () => ReactNode;
}

type Loader<P> = () => Promise<ComponentType<P> | { default: ComponentType<P> }>;

export default function dynamic<P extends object>(
  loader: Loader<P>,
  options: DynamicOptions = {},
): ComponentType<P> {
  const Lazy = lazy(async () => {
    const loaded = await loader();
    return 'default' in loaded ? loaded : { default: loaded };
  });
  const Loading = options.loading;
  function Dynamic(props: P) {
    return (
      <Suspense fallback={Loading ? <Loading /> : null}>
        <Lazy {...props} />
      </Suspense>
    );
  }
  return Dynamic;
}
