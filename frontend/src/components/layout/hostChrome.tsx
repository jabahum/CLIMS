'use client';

import { createContext, useContext } from 'react';

import type { Workspace } from '@/navigation/navigation';

/**
 * Set when CLIMS runs inside another application's frame, the Integrated Health
 * Portal, which draws the top bar and lists CLIMS's pages in its own side panel.
 * CLIMS then hides its top bar and sidebar and hands the frame its menu.
 */
export interface HostChrome {
  /**
   * The menu as the signed-in person sees it, whenever it changes: their
   * workspaces and the one the current page belongs to, as the sidebar shows them.
   */
  showMenu: (workspaces: readonly Workspace[], current: Workspace) => void;
}

const HostChromeContext = createContext<HostChrome | null>(null);

export const HostChromeProvider = HostChromeContext.Provider;

/** The frame CLIMS runs in, or null on CLIMS's own site. */
export function useHostChrome(): HostChrome | null {
  return useContext(HostChromeContext);
}
