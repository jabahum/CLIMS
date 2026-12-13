import { describe, expect, it } from 'vitest';

import { workspaces } from '@/navigation/workspaces';

import { toHostNavigation } from './hostNavigation';

const base = '/apps/extensions/clims';

function workspace(id: string) {
  const found = workspaces.find((candidate) => candidate.id === id);
  if (!found) throw new Error(`expected the ${id} workspace`);
  return found;
}

describe('toHostNavigation', () => {
  it('shows the current workspace only, then its account group', () => {
    const moh = workspace('moh');
    const items = toHostNavigation(workspaces, moh, base);
    expect(items.map((item) => item.label)).toEqual([
      ...moh.sections.map((section) => section.label),
      moh.label,
    ]);
    const paths = items.flatMap((item) => item.children ?? []).map((page) => page.path);
    expect(paths.every((path) => path?.startsWith(`${base}/`))).toBe(true);
  });

  it('offers the other workspaces where the sidebar has its switcher', () => {
    const moh = workspace('moh');
    const dcfp = { ...workspace('dcfp'), readOnly: true };
    const account = toHostNavigation([moh, dcfp], moh, base).at(-1);
    expect(account?.children?.map((page) => [page.label, page.path])).toEqual([
      ['Your profile', `${base}/profile`],
      [`Switch to ${dcfp.label} (view only)`, `${base}${dcfp.basePath}`],
      ['Sign out of CLIMS', `${base}/sign-out`],
    ]);
  });

  it('offers no switch to a person with one workspace', () => {
    const moh = workspace('moh');
    const account = toHostNavigation([moh], moh, base).at(-1);
    expect(account?.children?.map((page) => page.label)).toEqual([
      'Your profile',
      'Sign out of CLIMS',
    ]);
  });
});

describe('the portal panel keeps CLIMS sidebar grouping', () => {
  it.each(workspaces.map((each) => [each.id, each] as const))(
    '%s: same sections, same items, same order',
    (_id, each) => {
      const groups = toHostNavigation(workspaces, each, base).slice(0, -1);
      expect(
        groups.map((group) => [group.label, group.children?.map((page) => page.label)]),
      ).toEqual(
        each.sections.map((section) => [section.label, section.items.map((item) => item.label)]),
      );
      expect(groups.flatMap((group) => group.children ?? []).map((page) => page.path)).toEqual(
        each.sections.flatMap((section) =>
          section.items.map((item) => `${base}${item.pages[0].path}`),
        ),
      );
    },
  );
});
