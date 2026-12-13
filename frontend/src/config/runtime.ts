/*
 * What the portal shell passes to the module's lifecycle (bootstrap, mount,
 * unmount), after `MicrofrontendRuntimeProps` in @moh-sso/microfrontend. The
 * lifecycle helper (single-spa.tsx) hands them to AppRoot minus `domElement`.
 * Only the parts CLIMS uses are typed; the rest is ignored.
 */
export interface PortalProps {
  /** `/apps/extensions/clims`: every app path is under it. */
  basename?: string;
  /** The manifest's `launch.config`: public strings only. */
  config?: Readonly<Record<string, string | undefined>>;
  /** The signed-in portal user. Display only: CLIMS signs in with its own token (keycloak.ts). */
  auth?: { isAuthenticated?: boolean };
  /**
   * The portal's side panel, where CLIMS lists its pages (hostNavigation.ts).
   * Portals released before it pass none; CLIMS then keeps its own sidebar.
   */
  navigation?: HostNavigation;
}

/** A page, or a labelled group of pages, in the portal's side panel. */
export interface HostNavigationItem {
  id: string;
  label: string;
  path?: string;
  children?: HostNavigationItem[];
}

export interface HostNavigation {
  set: (items: readonly HostNavigationItem[]) => void;
  clear: () => void;
}

/** Signs out of CLIMS from the portal's side panel. */
export const SIGN_OUT_PATH = '/sign-out';

/** The settings CLIMS reads from the manifest's `launch.config`. */
export interface ModuleSettings {
  basename: string;
  /** The CLIMS API, absolute: the module runs on the portal's origin. */
  apiBaseUrl: string | undefined;
  mapTiles: string | undefined;
  mapAttribution: string | undefined;
  keycloak: { url: string; realm: string; clientId: string; scope?: string } | null;
}

export const DEFAULT_BASENAME = '/apps/extensions/clims';

/*
 * Where a setting is read from, first found wins:
 *
 *   1. the manifest's `launch.config`, as the shell passes it (`props.config`);
 *   2. `window.__APP_CONFIG__`, for a host page that is not the portal shell,
 *      under the `CLIMS_` names below (as the partners portal reads its own).
 *
 * The shell's top-level `apiBaseUrl` prop is never read: it is the portal's own
 * API, not CLIMS's.
 */
const WINDOW_KEYS = {
  apiBaseUrl: 'CLIMS_API_URL',
  keycloakUrl: 'CLIMS_KEYCLOAK_URL',
  keycloakRealm: 'CLIMS_KEYCLOAK_REALM',
  keycloakClientId: 'CLIMS_KEYCLOAK_CLIENT_ID',
  keycloakScope: 'CLIMS_KEYCLOAK_SCOPE',
  mapTiles: 'CLIMS_MAP_TILES',
  mapAttribution: 'CLIMS_MAP_ATTRIBUTION',
} as const;

type SettingKey = keyof typeof WINDOW_KEYS;

function windowConfig(): Record<string, unknown> {
  if (typeof window === 'undefined') return {};
  const config = (window as { __APP_CONFIG__?: unknown }).__APP_CONFIG__;
  return config && typeof config === 'object' ? (config as Record<string, unknown>) : {};
}

const trimmed = (value: unknown): string | undefined =>
  typeof value === 'string' && value.trim() !== '' ? value.trim() : undefined;

/** Reads the shell's props, without trusting their shape. */
export function readSettings(props: PortalProps): ModuleSettings {
  const config = props.config ?? {};
  const fromWindow = windowConfig();
  const text = (key: SettingKey): string | undefined =>
    trimmed(config[key]) ?? trimmed(fromWindow[WINDOW_KEYS[key]]);
  const url = text('keycloakUrl');
  const realm = text('keycloakRealm');
  const clientId = text('keycloakClientId');
  // Extra scopes, such as identity:read when CLIMS also asks the portal about access (PORTAL_ORIGIN).
  const scope = text('keycloakScope');
  const basename = typeof props.basename === 'string' && props.basename ? props.basename : null;
  return {
    basename: (basename ?? DEFAULT_BASENAME).replace(/\/+$/, ''),
    apiBaseUrl: text('apiBaseUrl'),
    mapTiles: text('mapTiles'),
    mapAttribution: text('mapAttribution'),
    keycloak:
      url && realm && clientId ? { url, realm, clientId, ...(scope ? { scope } : {}) } : null,
  };
}
