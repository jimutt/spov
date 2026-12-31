// @decision(DL-055)
import { readFile, writeFile } from 'node:fs/promises';
import { defineConfig } from 'astro/config';
import svelte from '@astrojs/svelte';
import tailwindcss from '@tailwindcss/vite';

// In dev the API is a separate process on another port, so requests reach
// it through Vite's proxy. spov's BrowserGuard checks Host, Sec-Fetch-Site
// and Origin (internal/auth/guard.go): `changeOrigin` fixes Host, and the
// `configure` hook fixes Origin. Without BOTH the server answers 403
// before authentication ever runs, which looks like an auth bug.
const API = process.env.SPOV_API_URL ?? 'http://127.0.0.1:8099';
const toApi = {
  target: API,
  changeOrigin: true,
  configure(proxy) {
    proxy.on('proxyReq', (proxyReq) => {
      if (proxyReq.getHeader('origin')) proxyReq.setHeader('origin', API);
    });
  },
};

// The two pages drawn by a module of their own have that module in the
// head, where it may hold the first frame until the page is drawn. Astro
// has no way to say so, so it is done to the built files; a page without
// exactly one such module fails the build.
//
// @decision(DL-302)
const heldPages = ['index.html', 'session/index.html'];
const firstFrame = {
  name: 'spov:first-frame',
  hooks: {
    'astro:build:done': async ({ dir, logger }) => {
      for (const page of heldPages) {
        const file = new URL(page, dir);
        const html = await readFile(file, 'utf8');
        const modules = [...html.matchAll(/<script type="module" src="([^"]+)"><\/script>/g)];
        if (modules.length !== 1) throw new Error(`${page} has ${modules.length} modules of its own, not 1`);
        const [tag, src] = modules[0];
        await writeFile(
          file,
          html.replace(tag, '').replace('</head>', `<script type="module" blocking="render" src="${src}"></script></head>`),
        );
        logger.info(`${page} holds its first frame for ${src}`);
      }
    },
  },
};

export default defineConfig({
  output: 'static',
  integrations: [svelte(), firstFrame],
  vite: {
    plugins: [tailwindcss()],
    // Every path the server owns, so a dev browser follows the real
    // login redirect instead of hitting Astro's 404. Anchored regexes,
    // not bare strings: Vite matches a string key by prefix, which
    // would send /apiary and /devices to the API in dev while
    // Server.ownsPath keeps them for the web app in production.
    server: {
      proxy: {
        '^/api(/|$)': toApi,
        '^/login$': toApi,
        '^/logout$': toApi,
        '^/oauth(/|$)': toApi,
        '^/device(/|$)': toApi,
        '^/docs$': toApi,
        '^/openapi': toApi,
        '^/schemas(/|$)': toApi,
      },
    },
  },
});
