import Keycloak from 'keycloak-js';

/*
 * The module's own Keycloak sign-in. The portal gives modules no token, but the
 * person already has a Keycloak session from signing in to the portal, so a
 * silent check-sso with the module's public client (PKCE) returns an access
 * token without a prompt. The portal serves /silent-check-sso.html for this.
 * The token stays in memory and goes only to CLIMS's portal-module endpoint.
 */
export interface KeycloakSettings {
  url: string;
  realm: string;
  clientId: string;
  /** Optional scopes to request besides `openid`, space-separated. */
  scope?: string;
}

export interface PortalIdentity {
  /** A current Keycloak access token for the module's client. */
  token(): Promise<string>;
  /** Signs in with a redirect, when the silent check finds no session (third-party cookies blocked). */
  login(): Promise<void>;
}

/** No Keycloak session for the module: the person must sign in with a visible step. */
export class NotSignedInError extends Error {
  constructor() {
    super('Your portal sign-in could not be confirmed for CLIMS.');
    this.name = 'NotSignedInError';
  }
}

let started: Promise<Keycloak> | null = null;

/** One Keycloak client per page: keycloak-js may be initialised only once. */
function start(settings: KeycloakSettings): Promise<Keycloak> {
  started ??= (async () => {
    const { scope, ...client } = settings;
    const keycloak = new Keycloak(client);
    await keycloak.init({
      onLoad: 'check-sso',
      ...(scope ? { scope } : {}),
      pkceMethod: 'S256',
      silentCheckSsoRedirectUri: `${window.location.origin}/silent-check-sso.html`,
      checkLoginIframe: false,
    });
    return keycloak;
  })().catch((error: unknown) => {
    started = null;
    throw error;
  });
  return started;
}

export function portalIdentity(settings: KeycloakSettings): PortalIdentity {
  return {
    async token() {
      const keycloak = await start(settings);
      if (!keycloak.authenticated) throw new NotSignedInError();
      await keycloak.updateToken(30);
      if (!keycloak.token) throw new NotSignedInError();
      return keycloak.token;
    },
    async login() {
      const keycloak = await start(settings);
      await keycloak.login({
        redirectUri: window.location.href,
        ...(settings.scope ? { scope: settings.scope } : {}),
      });
    },
  };
}
