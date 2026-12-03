import { defineConfig, loadEnv } from 'vite'
import react from '@vitejs/plugin-react'

// The dev server proxies the API so the browser talks to one origin (no CORS in dev).
// In production set VITE_API_URL to the API base (e.g. https://api.tthoron.ai) and
// add the web origin to the API's WEB_ORIGINS.
export default defineConfig(({ mode }) => {
  const env = loadEnv(mode, '.', '')
  const api = env.API_PROXY_TARGET || 'http://localhost:8080'
  const admin = env.ADMIN_PROXY_TARGET || 'http://localhost:9090'
  return {
  plugins: [react()],
  server: {
    port: 5173,
    strictPort: true,
    proxy: {
      '/v1': { target: api, changeOrigin: true },
      '/pay': { target: api, changeOrigin: true },
      '/admin/v1': { target: admin, changeOrigin: true },
    },
  },
  }
})
