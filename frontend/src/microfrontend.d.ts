/*
 * The parts of @moh-sso/microfrontend CLIMS uses. The portal shell provides the
 * package (it is a peer dependency and left out of the bundle), so it is not
 * installed here; the partners portal declares it the same way.
 */
declare module '@moh-sso/microfrontend' {
  import type { ComponentType } from 'react';

  export interface MicrofrontendRoute {
    appName: string;
    path?: string;
    paths?: string[];
    requiredPermissions?: string[];
  }

  export interface ReactLifecycleOptions {
    withRedux?: boolean;
    withModal?: boolean;
    withToast?: boolean;
    withHeaderPanel?: boolean;
  }

  export function createReactMicrofrontendLifecycle<P>(
    RootComponent: ComponentType<P>,
    options?: ReactLifecycleOptions,
  ): {
    bootstrap: (props?: unknown) => Promise<void>;
    mount: (props?: unknown) => Promise<void>;
    unmount: (props?: unknown) => Promise<void>;
  };
}
