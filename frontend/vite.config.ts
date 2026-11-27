import { defineConfig } from 'vite';
import react from '@vitejs/plugin-react';

// В dev-режиме /api и /health проксируются на бэкенд (по умолчанию localhost:8080).
export default defineConfig({
  plugins: [react()],
  server: {
    port: 5173,
    allowedHosts: true,
    proxy: {
      '/api': process.env.VITE_BACKEND_URL || 'http://localhost:8080',
      '/health': process.env.VITE_BACKEND_URL || 'http://localhost:8080',
    },
  },
});
