import type { Workspace } from '@/navigation/navigation';
import { PROFILE_PATH } from '@/navigation/paths';

import { SIGN_OUT_PATH, type HostNavigationItem } from './runtime';

/**
 * CLIMS's menu as the portal's side panel shows it: each section of the
 * person's workspaces becomes a group of pages, and a last group named after
 * the workspaces holds their profile and signing out of CLIMS. A person with
 * more than one workspace sees the workspace in each group's name.
 */
export function toHostNavigation(
  workspaces: readonly Workspace[],
  basename: string,
): HostNavigationItem[] {
  const many = workspaces.length > 1;
  const groups = workspaces.flatMap((workspace) =>
    workspace.sections.map((section): HostNavigationItem => ({
      id: `${workspace.id}:${section.label}`,
      label: many ? `${workspace.label} · ${section.label}` : section.label,
      children: section.items.map((item) => ({
        id: `${workspace.id}:${item.id}`,
        label: item.label,
        path: `${basename}${item.pages[0].path}`,
      })),
    })),
  );
  const account: HostNavigationItem = {
    id: 'account',
    label: workspaces.map((workspace) => workspace.label).join(' · ') || 'CLIMS',
    children: [
      { id: 'account:profile', label: 'Your profile', path: `${basename}${PROFILE_PATH}` },
      { id: 'account:sign-out', label: 'Sign out of CLIMS', path: `${basename}${SIGN_OUT_PATH}` },
    ],
  };
  return [...groups, account];
}
