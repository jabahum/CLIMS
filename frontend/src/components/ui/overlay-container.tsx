'use client';

import { createContext, use, type ReactNode } from 'react';

/*
 * Where dialogs, menus, popovers and tooltips are portalled. On its own site
 * that is <body> (the default when this is undefined). Embedded in the MoH
 * portal (see portal/), it is a container of the app's own, so overlays keep
 * the app's scoped styles and theme and never land in the portal's markup.
 */
const OverlayContainerContext = createContext<HTMLElement | undefined>(undefined);

interface OverlayContainerProviderProps {
  container: HTMLElement | undefined;
  children: ReactNode;
}

export function OverlayContainerProvider({ container, children }: OverlayContainerProviderProps) {
  return <OverlayContainerContext value={container}>{children}</OverlayContainerContext>;
}

/** The element overlays render into, or undefined for <body>. */
export function useOverlayContainer(): HTMLElement | undefined {
  return use(OverlayContainerContext);
}
