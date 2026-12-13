import type { Workspace } from '@/navigation/navigation';
import { PROFILE_PATH } from '@/navigation/paths';

import { SIGN_OUT_PATH, type HostNavigationItem } from '@/config/runtime';

/**
 * CLIMS's menu as the portal's side panel shows it, grouped as CLIMS's own
 * sidebar is: the current workspace's sections, each a group of the pages the
 * person may open, then a group named after the workspace in place of the
 * sidebar's foot, with their profile, the way to their other workspaces and
 * signing out of CLIMS.
 */
export function toHostNavigation(
  workspaces: readonly Workspace[],
  current: Workspace,
  basename: string,
): HostNavigationItem[] {
  const groups = current.sections.map((section): HostNavigationItem => ({
    id: `${current.id}:${section.label}`,
    label: section.label,
    children: section.items.map((item) => ({
      id: `${current.id}:${item.id}`,
      label: item.label,
      path: `${basename}${item.pages[0].path}`,
    })),
  }));
  const others = workspaces
    .filter((workspace) => workspace.id !== current.id)
    .map((workspace): HostNavigationItem => ({
      id: `switch:${workspace.id}`,
      label: `Switch to ${workspace.label}${workspace.readOnly ? ' (view only)' : ''}`,
      path: `${basename}${workspace.basePath}`,
    }));
  const account: HostNavigationItem = {
    id: 'account',
    label: current.label,
    children: [
      { id: 'account:profile', label: 'Your profile', path: `${basename}${PROFILE_PATH}` },
      ...others,
      { id: 'account:sign-out', label: 'Sign out of CLIMS', path: `${basename}${SIGN_OUT_PATH}` },
    ],
  };
  return [...groups, account];
}
