import { afterEach, describe, expect, it } from 'vitest';

import {
  sessionEnded,
  sessionSignedOut,
  sessionStarted,
  signOutAcknowledged,
} from '@/features/auth/authSlice';
import type { Session } from '@/features/auth/session';
import { createSessionStore } from '@/features/auth/session';
import { createMemoryStorage } from '@/lib/storage/jsonStorage';
import { createAppStore } from '@/store/store';

import { portalSignedOut, resetPortalSignOut, trackPortalSignOut } from './signOut';

const session = {
  token: 'token',
  refresh_token: 'refresh',
  user: { id: 'u1', roleNames: [], permissions: [] },
} as unknown as Session;

function store() {
  return createAppStore({ sessionStore: createSessionStore(createMemoryStorage()) });
}

describe('portal sign-out', () => {
  afterEach(() => {
    resetPortalSignOut();
  });

  it('stays signed out after the sign-in route acknowledges it, until a new session', () => {
    const app = store();
    trackPortalSignOut(app);
    app.dispatch(sessionStarted(session));
    expect(portalSignedOut()).toBe(false);

    app.dispatch(sessionSignedOut());
    expect(portalSignedOut()).toBe(true);
    // RedirectIfSignedIn clears the store's flag on its first render.
    app.dispatch(signOutAcknowledged());
    expect(portalSignedOut()).toBe(true);

    app.dispatch(sessionStarted(session));
    expect(portalSignedOut()).toBe(false);
  });

  it('does not treat an expired session as a sign-out', () => {
    const app = store();
    trackPortalSignOut(app);
    app.dispatch(sessionStarted(session));
    app.dispatch(sessionEnded());
    expect(portalSignedOut()).toBe(false);
  });
});
