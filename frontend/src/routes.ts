import type { MicrofrontendRoute } from '@moh-sso/microfrontend';

import { DEFAULT_BASENAME } from './config/runtime';

/** Where the portal shell mounts CLIMS: `@moh-sso/clims/routes`. */
export const climsRoute: MicrofrontendRoute = {
  appName: '@moh-sso/clims',
  path: DEFAULT_BASENAME,
  paths: [DEFAULT_BASENAME],
};
