import { fileURLToPath, URL } from 'node:url';

import tailwind from '@tailwindcss/postcss';
import react from '@vitejs/plugin-react';
import { defineConfig, type Plugin } from 'vite';

import { scopeCss, selectorsOutsideScope } from './scopeCss.mts';

/*
 * Builds CLIMS as a module of the MoH Integrated Health Portal, laid out as the
 * partners portal's frontend is: this package (frontend/package.json) is
 * @moh-sso/clims, and dist/ holds its entries (index.js, single-spa.js and
 * routes.js, from src/), their chunks, one scoped stylesheet and the type
 * declarations (tsconfig.lib.json). The CLIMS image also serves dist/ from
 * /portal/, so a manifest entryUrl keeps working. It reuses the app's own
 * screens; only the Next.js APIs they call are swapped for React Router
 * equivalents (src/microfrontend/shims/). The Next.js build is not affected.
 *
 *   npm run build:lib   # dist/
 *   npm publish         # what .github/workflows/publish-clims-portal-npm.yml does
 */

const here = (path: string) => fileURLToPath(new URL(path, import.meta.url));

/** The scope class on every element CLIMS renders into (see src/single-spa.tsx). */
const SCOPE = '.clims-module';

/*
 * Libraries the portal shell provides (its bundle, or its import map when the
 * module is loaded by URL). Left out of the bundle, so the page has one React;
 * they are the package's peer dependencies, and their versions must match the
 * portal's. @moh-sso/microfrontend gives the lifecycle (src/single-spa.tsx).
 */
const portalShared = [
  'react',
  'react-dom',
  'react-redux',
  'react-router-dom',
  '@reduxjs/toolkit',
  '@moh-sso/microfrontend',
];
const isPortalShared = (id: string) =>
  portalShared.some((name) => id === name || id.startsWith(`${name}/`));

/*
 * Leaves the shared libraries to the portal. Every import of one, ESM or
 * CommonJS, goes through a small bundled wrapper that re-exports the portal's
 * copy: a bundled CommonJS dependency (use-sync-external-store, under recharts)
 * calls `require('react')`, which cannot reach an external ES module directly.
 */
function portalSharedLibraries(): Plugin {
  const prefix = '\0portal-shared:';
  return {
    name: 'clims-portal-shared',
    enforce: 'pre',
    resolveId(id, importer) {
      if (!isPortalShared(id)) return null;
      if (importer?.startsWith(prefix)) return { id, external: true };
      return prefix + id;
    },
    load(id) {
      if (!id.startsWith(prefix)) return null;
      const name = JSON.stringify(id.slice(prefix.length));
      return `export * from ${name};\nimport * as library from ${name};\nexport default library.default ?? library;\n`;
    },
  };
}

/** Fails the build if any emitted stylesheet has a rule outside the scope, as the portal's guard would. */
function cssGuard(): Plugin {
  return {
    name: 'clims-css-guard',
    generateBundle(_options, bundle) {
      for (const file of Object.values(bundle)) {
        if (file.type !== 'asset' || !file.fileName.endsWith('.css')) continue;
        const source =
          typeof file.source === 'string' ? file.source : new TextDecoder().decode(file.source);
        const outside = selectorsOutsideScope(source, SCOPE);
        if (outside.length > 0) {
          this.error(
            `${file.fileName} has rules outside ${SCOPE}, which would restyle the portal:\n  ${outside.slice(0, 8).join('\n  ')}`,
          );
        }
      }
    },
  };
}

/*
 * Links the stylesheet when an entry loads, wherever the package is hosted or
 * bundled, as the partners portal's build does (vite.lib.config.ts there).
 */
function cssInjectedByJs(): Plugin {
  return {
    name: 'clims-css-injected-by-js',
    enforce: 'post',
    generateBundle: {
      order: 'post',
      handler(_options, bundle) {
        const cssFiles = Object.values(bundle)
          .filter((file) => file.type === 'asset' && file.fileName.endsWith('.css'))
          .map((file) => file.fileName);
        if (cssFiles.length === 0) return;
        const hrefs = cssFiles
          .map((file) => `new URL(${JSON.stringify(`./${file}`)}, import.meta.url).href`)
          .join(', ');
        const injection = `
const __climsCssFiles = [${hrefs}];
const __climsInjectCss = () => {
  if (typeof document === "undefined") return;
  for (const href of __climsCssFiles) {
    if (document.querySelector('link[data-clims-module="' + href + '"]')) continue;
    const link = document.createElement("link");
    link.rel = "stylesheet";
    link.href = href;
    link.setAttribute("data-clims-module", href);
    document.head.appendChild(link);
  }
};
queueMicrotask(__climsInjectCss);
`;
        for (const file of Object.values(bundle)) {
          if (file.type === 'chunk' && file.isEntry) file.code = `${injection}\n${file.code}`;
        }
      },
    },
  };
}

export default defineConfig(({ mode }) => ({
  root: here('.'),
  // Next.js's public/ is not part of the package.
  publicDir: false,
  base: './',
  plugins: [portalSharedLibraries(), react(), cssGuard(), cssInjectedByJs()],
  resolve: {
    alias: [
      { find: /^next\/link$/, replacement: here('src/microfrontend/shims/next-link.tsx') },
      {
        find: /^next\/navigation$/,
        replacement: here('src/microfrontend/shims/next-navigation.ts'),
      },
      { find: /^next\/image$/, replacement: here('src/microfrontend/shims/next-image.tsx') },
      { find: /^next\/dynamic$/, replacement: here('src/microfrontend/shims/next-dynamic.tsx') },
      {
        find: /^@\/navigation\/replaceAddress$/,
        replacement: here('src/microfrontend/shims/replaceAddress.ts'),
      },
      { find: /^@\//, replacement: here('src/') },
    ],
  },
  css: {
    postcss: { plugins: [tailwind({ base: here('.') }), scopeCss({ scope: SCOPE })] },
  },
  // Library builds leave process.env.NODE_ENV in place; browsers have no `process`.
  define: {
    'process.env.NODE_ENV': JSON.stringify(mode === 'development' ? 'development' : 'production'),
  },
  build: {
    outDir: here('dist'),
    emptyOutDir: true,
    target: 'es2022',
    sourcemap: true,
    // One stylesheet for every entry, linked by cssInjectedByJs.
    cssCodeSplit: false,
    lib: {
      entry: {
        index: here('src/index.ts'),
        'single-spa': here('src/single-spa.tsx'),
        routes: here('src/routes.ts'),
      },
      formats: ['es'],
      fileName: (_format, name) => `${name}.js`,
      cssFileName: 'style',
    },
    rollupOptions: {
      // .js rather than .mjs, which some static hosts serve with the wrong content type.
      output: { chunkFileNames: '[name]-[hash].js' },
      onwarn(warning, warn) {
        // The app's 'use client' directives mean nothing outside Next.js.
        if (warning.code === 'MODULE_LEVEL_DIRECTIVE') return;
        warn(warning);
      },
    },
  },
  // The portal imports the module from another origin.
  preview: { cors: true, port: 4317, strictPort: true },
}));
