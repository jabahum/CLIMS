import postcss from 'postcss';
import { describe, expect, it } from 'vitest';

import { scopeCss, scopeSelector, selectorsOutsideScope } from './scopeCss.mts';

const SCOPE = '.clims-module';

async function run(css: string): Promise<string> {
  return (await postcss([scopeCss({ scope: SCOPE })]).process(css, { from: undefined })).css;
}

describe('scopeSelector', () => {
  it.each([
    ['.flex', '.clims-module .flex'],
    ['*', '.clims-module *'],
    ['::selection', '.clims-module ::selection'],
    ['h1', '.clims-module h1'],
    [':root', '.clims-module'],
    ['html', '.clims-module'],
    ['body', '.clims-module'],
    ['html.dark', '.clims-module.dark'],
    ['.dark', '.clims-module.dark'],
    ['.dark .hotspot-map', '.clims-module.dark .hotspot-map'],
    // A Tailwind variant whose name starts with "dark", not the theme class.
    ['.dark\\:bg-input:is(.dark *)', '.clims-module .dark\\:bg-input:is(.dark *)'],
    ['.darkroom', '.clims-module .darkroom'],
    ['.bodywork', '.clims-module .bodywork'],
    ['.clims-module.clims-module-overlays', '.clims-module.clims-module-overlays'],
    ['.clims-module-root', '.clims-module .clims-module-root'],
    ["[data-slot='sidebar-container']", ".clims-module [data-slot='sidebar-container']"],
  ])('%s → %s', (selector, scoped) => {
    expect(scopeSelector(selector, SCOPE)).toBe(scoped);
  });
});

describe('scopeCss', () => {
  it('unwraps cascade layers so the portal’s unlayered reset cannot override them', async () => {
    const css = await run(
      '@layer theme, base, utilities; @layer base { body { color: red } } @layer utilities { .p-4 { padding: 1rem } }',
    );
    expect(css).not.toContain('@layer');
    expect(css).toContain('.clims-module { color: red }');
    expect(css).toContain('.clims-module .p-4 { padding: 1rem }');
  });

  it('scopes rules inside at-rules but leaves keyframes alone', async () => {
    const css = await run(
      '@media print { body { margin: 0 } } @keyframes spin { from { opacity: 0 } to { opacity: 1 } }',
    );
    expect(css).toContain('@media print { .clims-module { margin: 0 } }');
    expect(css).toContain('from { opacity: 0 }');
  });

  it('scopes each selector of a list', async () => {
    expect(await run('*, ::before, html, :host { box-sizing: border-box }')).toContain(
      '.clims-module *, .clims-module ::before, .clims-module, .clims-module { box-sizing: border-box }',
    );
  });
});

describe('selectorsOutsideScope', () => {
  it('finds what the portal’s CSS guard would reject', () => {
    expect(
      selectorsOutsideScope(
        '.clims-module .a{} body{} .cds--btn{} @keyframes k{from{}} .clims-module-x{}',
        SCOPE,
      ),
    ).toEqual(['body', '.cds--btn', '.clims-module-x']);
  });
});
