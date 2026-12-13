/*
 * What the portal shell passes to the module's lifecycle (bootstrap, mount,
 * unmount), after `MicrofrontendRuntimeProps` in @moh-sso/framework. Only the
 * parts CLIMS uses are typed; the rest is ignored.
 */
export interface PortalProps {
  /** The container the shell gives the module. Nothing is rendered outside it but overlays. */
  domElement?: HTMLElement;
  /** `/apps/extensions/clims`: every app path is under it. */
  basename?: string;
  /** The manifest's `launch.config`: public strings only. */
  config?: Record<string, string | undefined>;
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

/** Reads the shell's props, without trusting their shape. */
export function readSettings(props: PortalProps): ModuleSettings {
  const config = props.config ?? {};
  const text = (key: string): string | undefined => {
    const value = config[key];
    return typeof value === 'string' && value.trim() !== '' ? value.trim() : undefined;
  };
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
