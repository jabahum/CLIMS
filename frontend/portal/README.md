# CLIMS as a portal module

This folder builds CLIMS as a hosted module of the MoH Integrated Health Portal:
the portal shell loads `single-spa.js` and mounts CLIMS at
`/apps/extensions/clims`, inside its own page. It reuses the app's screens
unchanged; only the Next.js APIs they call are swapped for React Router ones
(`src/shims/`). The Next.js build is not affected.

```sh
npm run build:portal   # dist-portal/: single-spa.js, its chunks and style.css
npm run dev:portal     # rebuilds on change and serves it on http://localhost:4317
```

The production image runs `build:portal` and serves the output from
`/portal/` with CORS, so the portal imports `https://<clims-host>/portal/single-spa.js`.
Onboarding (Keycloak client, API settings, the portal manifest) is in
[infra/sso/README.md](../../infra/sso/README.md#clims-inside-the-portal).

## How it fits in the portal

- **Lifecycle.** `src/single-spa.tsx` exports `bootstrap`, `mount` and `unmount`.
  CLIMS renders into two containers with the `clims-module` class: one in the
  element the shell gives it, one at the end of `<body>` for dialogs, menus and
  tooltips. Unmount removes both.
- **Routes.** `src/routes.tsx` routes every `page.tsx` under `src/app/(app)`, so
  a page added to the app is in the module too. Links and navigation carry the
  portal's basename.
- **Sign-in.** `src/PortalSignIn.tsx` gets a Keycloak token silently with the
  public `clims-portal` client (`src/keycloak.ts`) and exchanges it at
  `POST /api/v1/auth/sso/portal-module` for an ordinary CLIMS session, kept in
  memory only. Signing out of CLIMS here shows "You signed out of CLIMS" until
  the person opens it again (`src/signOut.ts`).
- **Styles.** `scopeCss.mts` scopes every rule of the app's stylesheet to
  `.clims-module` and unwraps `@layer`; the build fails if any rule would reach
  the portal. The theme (light or dark) is set on CLIMS's containers only.
- **Shared libraries.** React, React DOM, React Redux, React Router and Redux
  Toolkit come from the portal's import map (`vite.config.mts`), so the page has
  one React. Their versions must match the portal's.

## Settings (the manifest's `launch.config`)

| Key                                                | Required                          | Use                                                                                              |
| -------------------------------------------------- | --------------------------------- | ------------------------------------------------------------------------------------------------ |
| `apiBaseUrl`                                       | Yes                               | The CLIMS API, absolute (`https://<clims-host>/api/v1`): the module runs on the portal's origin. |
| `keycloakUrl`, `keycloakRealm`, `keycloakClientId` | Yes                               | The portal's Keycloak and the `clims-portal` client.                                             |
| `keycloakScope`                                    | When the API sets `PORTAL_ORIGIN` | Extra scopes, such as `identity:read`.                                                           |
| `mapTiles`, `mapAttribution`                       | No                                | As `NEXT_PUBLIC_MAP_TILES` and `NEXT_PUBLIC_MAP_ATTRIBUTION`.                                    |
