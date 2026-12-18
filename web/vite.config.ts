/// <reference types="vitest" />
import { defineConfig } from 'vite'
import react from '@vitejs/plugin-react'

// `npm run dev` proxies the API to a running kow run; set KOW_DASHBOARD_URL to its base URL
// and log in once at that URL so the browser has the cookie.
const target = process.env.KOW_DASHBOARD_URL ?? 'http://127.0.0.1:7788'

export default defineConfig({
  plugins: [react()],
  base: '/',
  build: {
    outDir: '../internal/dashboard/ui/dist',
    emptyOutDir: true,
    chunkSizeWarningLimit: 2000,
  },
  server: {
    proxy: { '/api': { target, changeOrigin: false } },
  },
  test: {
    environment: 'happy-dom',
    include: ['src/**/*.test.{ts,tsx}'],
  },
})
