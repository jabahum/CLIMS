# CLIMS as a portal module

The CLIMS frontend also builds as a module of the MoH Integrated Health Portal,
laid out as the partners portal's frontend is: `frontend/package.json` is the
npm package `@moh-sso/clims`, `vite.lib.config.mts` builds it into `dist/`, and
the portal shell mounts it at `/apps/extensions/clims`, inside its own page. It
reuses the app's screens unchanged; only the Next.js APIs they call are swapped
for React Router ones (`src/microfrontend/shims/`). The Next.js build is not
affected.

```sh
npm run build:lib   # dist/: the entries, their chunks, style.css and type declarations
npm run pack:lib    # the same, then npm pack
npm run dev:lib     # rebuilds on change and serves dist/ on http://localhost:4317
```

| File (under `frontend/`)              | Role                                                   |
| ------------------------------------- | ------------------------------------------------------ |
| `src/single-spa.tsx`                  | The single-spa lifecycle                               |
| `src/root.component.tsx`              | `AppRoot`, what the shell renders                      |
| `src/index.ts`                        | The package's main entry                               |
| `src/routes.ts`                       | `climsRoute`, where the shell mounts CLIMS             |
| `src/config/runtime.ts`               | The settings the shell passes                          |
| `src/microfrontend/`                  | Sign-in, the router, the side panel, the Next.js shims |
| `src/styles/microfrontend.css`        | The module's stylesheet                                |
| `vite.lib.config.mts`, `scopeCss.mts` | The build, and the scoping of every CSS rule           |
| `tsconfig.lib.json`                   | The type declarations                                  |

The package reaches the portal in either of two ways:

- **npm.** Published by `.github/workflows/publish-clims-portal-npm.yml` (npm
  Trusted Publishing) at the version in `frontend/package.json`. The shell
  installs it and imports `@moh-sso/clims/single-spa`.
- **URL.** The production image runs `build:lib` and serves `dist/` from
  `/portal/` with CORS, so a manifest can point at
  `https://<clims-host>/portal/single-spa.js`. The portal's import map must then
  provide `@moh-sso/microfrontend` as well as React.

| Import                      | Gives                                                  |
| --------------------------- | ------------------------------------------------------ |
| `@moh-sso/clims`            | `AppRoot`, `climsRoute`, `readSettings`                |
| `@moh-sso/clims/single-spa` | `bootstrap`, `mount`, `unmount` (and the same exports) |
| `@moh-sso/clims/routes`     | `climsRoute`: `/apps/extensions/clims`                 |
| `@moh-sso/clims/style.css`  | The stylesheet; the entries link it themselves         |

Onboarding (Keycloak client, API settings, the portal manifest) is in
[infra/sso/README.md](../../../infra/sso/README.md#clims-inside-the-portal).

## How it fits in the portal

- **Lifecycle.** `src/single-spa.tsx` makes `bootstrap`, `mount` and `unmount`
  with `createReactMicrofrontendLifecycle` from `@moh-sso/microfrontend`, as the
  partners portal does, rendering `AppRoot` (`src/root.component.tsx`). CLIMS
  renders into two containers with the `clims-module` class: one in the element
  the shell gives it, one at the end of `<body>` for dialogs, menus and
  tooltips. Unmount removes both.
- **Routes.** `src/microfrontend/routes.tsx` routes every `page.tsx` under
  `src/app/(app)`, so a page added to the app is in the module too. Links and
  navigation carry the portal's basename.
- **Sign-in.** `src/microfrontend/PortalSignIn.tsx` gets a Keycloak token
  silently with the public `clims-portal` client (`keycloak.ts`) and exchanges
  it at `POST /api/v1/auth/sso/portal-module` for an ordinary CLIMS session,
  kept in memory only. Signing out of CLIMS here shows "You signed out of CLIMS"
  until the person opens it again (`signOut.ts`).
- **Styles.** `scopeCss.mts` scopes every rule of the app's stylesheet to
  `.clims-module` and unwraps `@layer`; the build fails if any rule would reach
  the portal. The theme (light or dark) is set on CLIMS's containers only.
- **Shared libraries.** React, React DOM, React Redux, React Router, Redux
  Toolkit and `@moh-sso/microfrontend` come from the portal
  (`vite.lib.config.mts`) and are the package's peer dependencies, so the page
  has one React. Their versions must match the portal's.

## Settings (the manifest's `launch.config`)

A setting missing from `launch.config` is read from `window.__APP_CONFIG__`
under its `CLIMS_` name (`CLIMS_API_URL`, `CLIMS_KEYCLOAK_URL`,
`CLIMS_KEYCLOAK_REALM`, `CLIMS_KEYCLOAK_CLIENT_ID`, `CLIMS_KEYCLOAK_SCOPE`,
`CLIMS_MAP_TILES`, `CLIMS_MAP_ATTRIBUTION`), for a host page that is not the
portal shell.

| Key                                                | Required                          | Use                                                                                              |
| -------------------------------------------------- | --------------------------------- | ------------------------------------------------------------------------------------------------ |
| `apiBaseUrl`                                       | Yes                               | The CLIMS API, absolute (`https://<clims-host>/api/v1`): the module runs on the portal's origin. |
| `keycloakUrl`, `keycloakRealm`, `keycloakClientId` | Yes                               | The portal's Keycloak and the `clims-portal` client.                                             |
| `keycloakScope`                                    | When the API sets `PORTAL_ORIGIN` | Extra scopes, such as `identity:read`.                                                           |
| `mapTiles`, `mapAttribution`                       | No                                | As `NEXT_PUBLIC_MAP_TILES` and `NEXT_PUBLIC_MAP_ATTRIBUTION`.                                    |
