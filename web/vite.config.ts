import { defineConfig, loadEnv } from 'vite'
import react from '@vitejs/plugin-react'

// Settings come from ONE variable, APP_CONFIG (a JSON object), in web/.env — this app's own env file,
// separate from the backend's and the mobile app's. The dev server proxies the API so the browser
// talks to one origin (no CORS in dev). For a production build set api_url to the API base (e.g.
// https://api.tthoron.ai) and add the web origin to the backend's app.web_origins. A VITE_API_URL /
// VITE_ADMIN_API_URL variable (the web Dockerfile's build args) wins over APP_CONFIG.
type WebConfig = { api_proxy_target?: string; admin_proxy_target?: string; api_url?: string; admin_api_url?: string }

const KNOWN = new Set(['api_proxy_target', 'admin_proxy_target', 'api_url', 'admin_api_url'])

function webConfig(raw: string | undefined): WebConfig {
  if (!raw?.trim()) return {}
  let cfg: unknown
  try {
    cfg = JSON.parse(raw)
  } catch (e) {
    throw new Error(`APP_CONFIG in web/.env is not valid JSON: ${(e as Error).message}`)
  }
  if (typeof cfg !== 'object' || cfg === null || Array.isArray(cfg)) throw new Error('APP_CONFIG in web/.env must be a JSON object')
  const unknown = Object.keys(cfg).filter((k) => !KNOWN.has(k))
  if (unknown.length) throw new Error(`APP_CONFIG in web/.env has unknown settings: ${unknown.join(', ')}`)
  return cfg as WebConfig
}

export default defineConfig(({ mode }) => {
  const env = loadEnv(mode, '.', '')
  const web = webConfig(process.env.APP_CONFIG || env.APP_CONFIG)
  const api = web.api_proxy_target || 'http://localhost:1000'
  const admin = web.admin_proxy_target || 'http://localhost:9090'
  const apiURL = process.env.VITE_API_URL || web.api_url || ''
  const adminURL = process.env.VITE_ADMIN_API_URL || web.admin_api_url || apiURL
  return {
    plugins: [react()],
    define: {
      'import.meta.env.VITE_API_URL': JSON.stringify(apiURL),
      'import.meta.env.VITE_ADMIN_API_URL': JSON.stringify(adminURL),
    },
    server: {
      port: 1001,
      strictPort: true,
      proxy: {
        '/v1': { target: api, changeOrigin: true },
        '/pay': { target: api, changeOrigin: true },
        '/admin/v1': { target: admin, changeOrigin: true },
      },
    },
  }
})
