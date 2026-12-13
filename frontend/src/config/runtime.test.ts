import { afterEach, describe, expect, it } from 'vitest';

import { DEFAULT_BASENAME, readSettings } from './runtime';

describe('readSettings', () => {
  it('reads the manifest’s launch.config', () => {
    expect(
      readSettings({
        basename: '/apps/extensions/clims/',
        config: {
          apiBaseUrl: ' https://clims.health.go.ug/api/v1 ',
          keycloakUrl: 'https://sso.health.go.ug',
          keycloakRealm: 'moh',
          keycloakClientId: 'clims-portal',
        },
      }),
    ).toEqual({
      basename: '/apps/extensions/clims',
      apiBaseUrl: 'https://clims.health.go.ug/api/v1',
      mapTiles: undefined,
      mapAttribution: undefined,
      keycloak: { url: 'https://sso.health.go.ug', realm: 'moh', clientId: 'clims-portal' },
    });
  });

  it('passes extra Keycloak scopes through', () => {
    expect(
      readSettings({
        config: {
          keycloakUrl: 'https://sso.health.go.ug',
          keycloakRealm: 'moh',
          keycloakClientId: 'clims-portal',
          keycloakScope: 'identity:read',
        },
      }).keycloak,
    ).toEqual({
      url: 'https://sso.health.go.ug',
      realm: 'moh',
      clientId: 'clims-portal',
      scope: 'identity:read',
    });
  });

  it('has no Keycloak settings unless all three are given', () => {
    const settings = readSettings({ config: { keycloakUrl: 'https://sso.health.go.ug' } });
    expect(settings.keycloak).toBeNull();
    expect(settings.basename).toBe(DEFAULT_BASENAME);
  });

  describe('window.__APP_CONFIG__', () => {
    afterEach(() => {
      delete (window as { __APP_CONFIG__?: unknown }).__APP_CONFIG__;
    });

    it('fills in what launch.config leaves out', () => {
      (window as { __APP_CONFIG__?: unknown }).__APP_CONFIG__ = {
        CLIMS_API_URL: 'https://clims.example/api/v1',
        CLIMS_KEYCLOAK_URL: 'https://sso.example',
        CLIMS_KEYCLOAK_REALM: 'moh',
        CLIMS_KEYCLOAK_CLIENT_ID: 'clims-portal',
      };
      const settings = readSettings({ config: { keycloakRealm: 'from-manifest' } });
      expect(settings.apiBaseUrl).toBe('https://clims.example/api/v1');
      expect(settings.keycloak).toEqual({
        url: 'https://sso.example',
        realm: 'from-manifest',
        clientId: 'clims-portal',
      });
    });

    it('ignores a value that is not a string', () => {
      (window as { __APP_CONFIG__?: unknown }).__APP_CONFIG__ = { CLIMS_API_URL: 42 };
      expect(readSettings({}).apiBaseUrl).toBeUndefined();
    });
  });
});
