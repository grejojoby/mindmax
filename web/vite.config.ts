import { defineConfig } from 'vite';
import react from '@vitejs/plugin-react';

export default defineConfig({
  plugins: [react()],
  server: {
    proxy: {
      '/readyz': 'http://127.0.0.1:9766',
      '/api': 'http://127.0.0.1:9766',
    },
  },
});
