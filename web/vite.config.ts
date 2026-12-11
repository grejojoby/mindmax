import { defineConfig } from 'vite';
import react from '@vitejs/plugin-react';

export default defineConfig({
  build: { rollupOptions: { input: { workspace: 'index.html', markdown: 'markdown.html' } } },
  plugins: [react()],
  server: {
    proxy: {
      '/readyz': 'http://127.0.0.1:9766',
      '/api': 'http://127.0.0.1:9766',
      '/assets/markdown-wasm.js': 'http://127.0.0.1:9766',
      '/assets/markdown-codec.wasm': 'http://127.0.0.1:9766',
    },
  },
});
