import { describe, expect, it } from 'vitest';

import { navigationFor, webAccessFor } from '@/navigation/access';
import { workspaces } from '@/navigation/workspaces';

import { toHostNavigation } from './hostNavigation';

const base = '/apps/extensions/clims';

describe('toHostNavigation', () => {
  it('turns each section into a group of pages under the module route, then the account group', () => {
    const moh = workspaces.find((workspace) => workspace.id === 'moh');
    if (!moh) throw new Error('expected the MOH workspace');
    const items = toHostNavigation([moh], base);
    expect(items.map((item) => item.label)).toEqual([
      ...moh.sections.map((section) => section.label),
      moh.label,
    ]);
    const paths = items.flatMap((item) => item.children ?? []).map((page) => page.path);
    expect(paths.every((path) => path?.startsWith(`${base}/`))).toBe(true);
    expect(items.at(-1)?.children?.map((page) => page.label)).toEqual([
      'Your profile',
      'Sign out of CLIMS',
    ]);
  });

  it('names the workspace in each group when the person has more than one', () => {
    const [first, second] = workspaces;
    if (!first || !second) throw new Error('expected two workspaces');
    const labels = toHostNavigation([first, second], base).map((item) => item.label);
    expect(labels[0]).toBe(`${first.label} · ${first.sections[0]?.label ?? ''}`);
    expect(labels.at(-1)).toBe(`${first.label} · ${second.label}`);
  });

  it('lists only what the person may open', () => {
    const access = webAccessFor(['admin']);
    const visible = navigationFor(workspaces, access, () => false);
    const ids = toHostNavigation(visible, base)
      .flatMap((item) => item.children ?? [])
      .map((page) => page.id);
    expect(new Set(ids).size).toBe(ids.length);
  });
});

describe('the portal panel keeps CLIMS sidebar grouping', () => {
  it.each(workspaces.map((workspace) => [workspace.id, workspace] as const))(
    '%s: same sections, same items, same order',
    (_id, workspace) => {
      const groups = toHostNavigation([workspace], base).slice(0, -1);
      expect(
        groups.map((group) => [group.label, group.children?.map((page) => page.label)]),
      ).toEqual(
        workspace.sections.map((section) => [
          section.label,
          section.items.map((item) => item.label),
        ]),
      );
      expect(groups.flatMap((group) => group.children ?? []).map((page) => page.path)).toEqual(
        workspace.sections.flatMap((section) =>
          section.items.map((item) => `${base}${item.pages[0].path}`),
        ),
      );
    },
  );
});
