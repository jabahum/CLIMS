import { fileURLToPath, URL } from 'node:url';

import tailwind from '@tailwindcss/postcss';
import react from '@vitejs/plugin-react';
import { defineConfig, type Plugin } from 'vite';

import { scopeCss, selectorsOutsideScope } from './scopeCss.mts';

/*
 * Builds CLIMS as a hosted module of the MoH Integrated Health Portal: one
 * browser ES module (dist-portal/single-spa.js, the manifest's entryUrl), its
 * chunks and one scoped stylesheet. It reuses the app's own screens; only the
 * Next.js APIs they call are swapped for React Router equivalents (shims/).
 * The Next.js build is not affected by anything here.
 *
 *   npm run build:portal
 */

const here = (path: string) => fileURLToPath(new URL(path, import.meta.url));

/** The scope class on every element CLIMS renders into (see src/single-spa.tsx). */
const SCOPE = '.clims-module';

/*
 * Libraries the portal already provides through its import map. Left out of
 * the bundle, so the page has one React; the versions must match the portal's
 * (its /import-map.json lists them).
 */
const portalShared = ['react', 'react-dom', 'react-redux', 'react-router-dom', '@reduxjs/toolkit'];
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

export default defineConfig(({ mode }) => ({
  root: here('.'),
  base: './',
  plugins: [portalSharedLibraries(), react(), cssGuard()],
  resolve: {
    alias: [
      { find: /^next\/link$/, replacement: here('src/shims/next-link.tsx') },
      { find: /^next\/navigation$/, replacement: here('src/shims/next-navigation.ts') },
      { find: /^next\/image$/, replacement: here('src/shims/next-image.tsx') },
      { find: /^next\/dynamic$/, replacement: here('src/shims/next-dynamic.tsx') },
      {
        find: /^@\/navigation\/replaceAddress$/,
        replacement: here('src/shims/replaceAddress.ts'),
      },
      { find: /^@\//, replacement: here('../src/') },
    ],
  },
  css: {
    postcss: { plugins: [tailwind({ base: here('..') }), scopeCss({ scope: SCOPE })] },
  },
  // Library builds leave process.env.NODE_ENV in place; browsers have no `process`.
  define: {
    'process.env.NODE_ENV': JSON.stringify(mode === 'development' ? 'development' : 'production'),
  },
  build: {
    outDir: here('../dist-portal'),
    emptyOutDir: true,
    target: 'es2022',
    sourcemap: true,
    lib: {
      entry: here('src/single-spa.tsx'),
      formats: ['es'],
      fileName: () => 'single-spa.js',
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
