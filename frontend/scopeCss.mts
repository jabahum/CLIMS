import postcss, { type AtRule, type Container, type Plugin } from 'postcss';

/*
 * Confines the portal build's CSS to CLIMS's own containers. The module shares
 * the page with the portal, and its stylesheet stays loaded after the person
 * leaves CLIMS, so a rule that reached the portal's markup would restyle every
 * page. Two changes, applied to every stylesheet the build emits:
 *
 * 1. Every selector starts with the scope class. `html`, `body` and `:root`
 *    become the scope itself, and so does the `.dark` theme class, which the
 *    module puts on its containers rather than on <html>.
 * 2. Cascade layers are unwrapped. Tailwind puts its reset and utilities in
 *    @layer, and any unlayered rule beats a layered one whatever its
 *    specificity, so the portal's own unlayered reset (Carbon's `div`, `p`,
 *    `button` rules) would override CLIMS's utilities. Unlayered and scoped,
 *    CLIMS's rules outrank element selectors and keep their source order.
 *
 * The portal's CSS guard (@moh-sso/framework's cssGuard with `scope`) checks
 * the same thing; `selectorsOutsideScope` below is that check for this build.
 */

// Not followed by a name character or an escape: `.dark\:bg-x` is a Tailwind variant, not the theme class.
const PAGE_ELEMENT = /^(?:html|body|:root|:host)(?![\w\\-])/;
const THEME_CLASS = /^\.dark(?![\w\\-])/;

/** Whether `selector` already starts with the scope class (and not a longer class such as `.clims-module-root`). */
function startsWithScope(selector: string, scope: string): boolean {
  return selector.startsWith(scope) && !/[\w\\-]/.test(selector.charAt(scope.length));
}

/** One selector, rewritten to apply only inside `scope`. */
export function scopeSelector(selector: string, scope: string): string {
  const trimmed = selector.trim();
  if (trimmed === '' || startsWithScope(trimmed, scope)) return trimmed;
  const page = PAGE_ELEMENT.exec(trimmed);
  // `html.dark` → `.clims-module.dark`, `body` → `.clims-module`, `:root` → `.clims-module`.
  if (page) return `${scope}${trimmed.slice(page[0].length)}`;
  // The theme class sits on the scope element itself.
  if (THEME_CLASS.test(trimmed)) return `${scope}${trimmed}`;
  return `${scope} ${trimmed}`;
}

function insideKeyframes(node: { parent?: Container | undefined }): boolean {
  for (let parent = node.parent; parent; parent = parent.parent as Container | undefined) {
    if (parent.type === 'atrule' && /keyframes$/i.test((parent as AtRule).name)) return true;
  }
  return false;
}

export function scopeCss({ scope }: { scope: string }): Plugin {
  return {
    postcssPlugin: 'clims-scope-css',
    // After every other plugin (Tailwind) has produced the final rules.
    OnceExit(root) {
      root.walkAtRules('layer', (layer) => {
        if (layer.nodes && layer.nodes.length > 0) layer.replaceWith(layer.nodes);
        else layer.remove();
      });
      root.walkRules((rule) => {
        if (insideKeyframes(rule)) return;
        rule.selectors = rule.selectors.map((selector) => scopeSelector(selector, scope));
      });
    },
  };
}
scopeCss.postcss = true as const;

/** Selectors in `css` that do not start with `scope`: what the portal's guard would reject. */
export function selectorsOutsideScope(css: string, scope: string): string[] {
  const outside: string[] = [];
  postcss.parse(css).walkRules((rule) => {
    if (insideKeyframes(rule)) return;
    for (const selector of rule.selectors) {
      if (!startsWithScope(selector.trim(), scope)) outside.push(selector.trim());
    }
  });
  return outside;
}
