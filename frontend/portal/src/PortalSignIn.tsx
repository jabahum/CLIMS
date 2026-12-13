import { useMutation, useQueryClient } from '@tanstack/react-query';
import { CircleAlert, LogIn } from 'lucide-react';
import { useEffect, useRef } from 'react';

import { PageLoader } from '@/components/states/PageLoader';
import { Button } from '@/components/ui/button';
import {
  Empty,
  EmptyContent,
  EmptyDescription,
  EmptyHeader,
  EmptyMedia,
  EmptyTitle,
} from '@/components/ui/empty';
import { completePortalModuleSignIn } from '@/features/auth/api';
import { sessionStarted } from '@/features/auth/authSlice';
import { FieldAppOnlyError, refuseFieldAccount } from '@/features/auth/hooks';
import { ApiError, useHttp } from '@/lib/api';
import { useAppDispatch } from '@/store/hooks';

import { NotSignedInError, type PortalIdentity } from './keycloak';
import { portalSignedOut } from './signOut';

interface PortalSignInProps {
  /** Null when the manifest lacks the Keycloak settings: the module cannot sign anyone in. */
  identity: PortalIdentity | null;
}

/** What the person sees when sign-in did not go through, and whether trying again can help. */
function describeFailure(error: unknown): { message: string; retry: 'again' | 'login' | null } {
  if (error instanceof NotSignedInError) {
    return {
      message:
        'CLIMS could not confirm your portal sign-in on its own. Your browser may be blocking it; sign in to continue.',
      retry: 'login',
    };
  }
  if (error instanceof FieldAppOnlyError) return { message: error.message, retry: null };
  if (error instanceof ApiError) {
    const message = error.message.charAt(0).toUpperCase() + error.message.slice(1);
    // A refusal (no access, no linked account) does not change by retrying; an outage may.
    const refused = error.kind === 'forbidden';
    return {
      message: message.endsWith('.') ? message : `${message}.`,
      retry: refused ? null : 'again',
    };
  }
  return { message: 'CLIMS could not sign you in. Try again shortly.', retry: 'again' };
}

/**
 * The module's sign-in, at /sign-in under the portal's path. The portal has
 * already signed the person in, so this takes a Keycloak token silently and
 * exchanges it for a CLIMS session; it shows a screen only when that fails or
 * after the person signed out of CLIMS here. Rendered behind
 * `RedirectIfSignedIn`, which takes over once the session starts.
 */
export function PortalSignIn({ identity }: PortalSignInProps) {
  const http = useHttp();
  const dispatch = useAppDispatch();
  const queryClient = useQueryClient();
  // Not the store's flag, which RedirectIfSignedIn clears right after the first render.
  const signedOutHere = portalSignedOut();

  const { mutate, error, isPending, isIdle } = useMutation({
    mutationFn: async () => {
      if (!identity) throw new Error('The CLIMS module is missing its Keycloak settings.');
      const keycloakToken = await identity.token();
      return refuseFieldAccount(http, await completePortalModuleSignIn(http, keycloakToken));
    },
    onSuccess: (session) => {
      // Cached responses belong to whoever was signed in before.
      queryClient.clear();
      dispatch(sessionStarted(session));
    },
    onError: (error) => {
      // The screen says what to do; the detail is for whoever is debugging.
      console.error('CLIMS portal sign-in failed', error);
    },
    meta: { handlesOwnErrors: true },
  });

  const started = useRef(false);
  useEffect(() => {
    if (started.current || signedOutHere) return;
    started.current = true;
    mutate();
  }, [mutate, signedOutHere]);

  if (isPending || (isIdle && !signedOutHere)) return <PageLoader />;

  if (!error) {
    return (
      <Empty className="min-h-[60vh]">
        <EmptyHeader>
          <EmptyMedia variant="icon">
            <LogIn aria-hidden="true" />
          </EmptyMedia>
          <EmptyTitle>You signed out of CLIMS</EmptyTitle>
          <EmptyDescription>You are still signed in to the portal.</EmptyDescription>
        </EmptyHeader>
        <EmptyContent>
          <Button
            onClick={() => {
              mutate();
            }}
          >
            Open CLIMS again
          </Button>
        </EmptyContent>
      </Empty>
    );
  }

  const failure = identity
    ? describeFailure(error)
    : {
        message:
          'The CLIMS module is missing its Keycloak settings. Ask the portal administrator to check the CLIMS manifest.',
        retry: null,
      };
  return (
    <Empty className="min-h-[60vh]" role="alert">
      <EmptyHeader>
        <EmptyMedia variant="icon" className="bg-destructive/10 text-destructive">
          <CircleAlert aria-hidden="true" />
        </EmptyMedia>
        <EmptyTitle>CLIMS could not sign you in</EmptyTitle>
        <EmptyDescription>{failure.message}</EmptyDescription>
      </EmptyHeader>
      {failure.retry && (
        <EmptyContent>
          <Button
            onClick={() => {
              if (failure.retry === 'login') void identity?.login();
              else mutate();
            }}
          >
            {failure.retry === 'login' ? 'Sign in' : 'Try again'}
          </Button>
        </EmptyContent>
      )}
    </Empty>
  );
}
