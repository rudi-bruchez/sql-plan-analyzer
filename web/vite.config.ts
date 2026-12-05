import { defineConfig } from 'vitest/config';
import { svelte } from '@sveltejs/vite-plugin-svelte';

// The build goes to the folder the Go server embeds (spec 11.4). That folder
// is outside the Vite root, so emptyOutDir must be set or stale chunks stay.
// assetsInlineLimit 0 keeps every asset a file: the CSP blocks data: images.
export default defineConfig({
  plugins: [svelte()],
  build: {
    outDir: '../internal/server/dist',
    emptyOutDir: true,
    assetsInlineLimit: 0,
    rollupOptions: {
      input: { index: 'index.html', text: 'text.html' },
    },
  },
  test: {
    environment: 'happy-dom',
  },
});
