import { selectSession, selectSignedOut } from '@/features/auth/authSlice';
import type { AppStore } from '@/store/store';

/*
 * Whether the person signed out of CLIMS on this page and has not signed in
 * since. The store's own `signedOut` flag is cleared as soon as the sign-in
 * route renders (RedirectIfSignedIn acknowledges it), so a second render of
 * that route, from StrictMode or the router, would no longer see it and would
 * sign straight back in through the portal. This remembers it until a new
 * session starts; a reload starts with it off, like a fresh visit.
 */
let signedOutHere = false;

export function portalSignedOut(): boolean {
  return signedOutHere;
}

/** Follows the store: on at a sign-out, off when a session starts. Returns the unsubscribe. */
export function trackPortalSignOut(store: AppStore): () => void {
  const update = () => {
    const state = store.getState();
    if (selectSession(state)) signedOutHere = false;
    else if (selectSignedOut(state)) signedOutHere = true;
  };
  update();
  return store.subscribe(update);
}

/** For tests. */
export function resetPortalSignOut(): void {
  signedOutHere = false;
}
