/// <reference types="vitest/config" />
import { writeFileSync } from 'node:fs';
import { resolve } from 'node:path';
import { defineConfig } from 'vite';

// The Go server is the backend in development too: run `playline serve --no-soloist` (or a full
// one) on port 8890 and `npm run dev` here.
const backend = process.env.PLAYLINE_DEV_BACKEND ?? 'http://localhost:8890';

export default defineConfig({
  build: {
    outDir: 'dist',
    emptyOutDir: true,
    // Samsung Tizen 5.5+ / LG webOS 5+ browsers: transpile modern syntax, keep plain ES modules.
    target: ['chrome69', 'firefox78', 'safari13'],
    cssTarget: ['chrome69', 'safari13'],
    modulePreload: { polyfill: false },
    assetsInlineLimit: 0,
    reportCompressedSize: false,
    rollupOptions: {
      input: { index: resolve('index.html'), admin: resolve('admin.html'), jam: resolve('jam.html') },
    },
  },
  plugins: [
    {
      // go:embed needs at least one file in web/dist, even before the first build
      name: 'keep-gitkeep',
      closeBundle() {
        writeFileSync(resolve('dist/.gitkeep'), '');
      },
    },
  ],
  server: {
    proxy: Object.fromEntries(['/api', '/live', '/stream.mp3', '/page'].map((p) => [p, { target: backend, changeOrigin: false }])),
  },
  test: {
    environment: 'jsdom',
    include: ['src/**/*.test.ts'],
  },
});
