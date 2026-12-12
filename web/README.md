# Web (React + Vite): user app and admin console

## Setup

Requires Node.js 20+ and the backend running (see `../backend/README.md`).

```powershell
npm install
```

## Configure

`web/.env` (gitignored) is this app's own env file, separate from the backend's and the mobile app's. It holds one variable, `APP_CONFIG`, a JSON object:

```powershell
Copy-Item .env.example .env
```

```
APP_CONFIG='{ "api_proxy_target": "http://localhost:1000", "admin_proxy_target": "http://localhost:9090", "api_url": "", "admin_api_url": "" }'
```

The proxy targets shown are the defaults, so the file is optional in local.

For a production build, set `api_url` (and `admin_api_url` if you host the console); the Docker build takes `VITE_API_URL` / `VITE_ADMIN_API_URL` build args instead, which win. Also add the web app's address to the backend's `app.web_origins`.

## Run

```powershell
npm run dev
```

- App: `http://localhost:1001`
- Admin console: `http://localhost:1001/admin`. Sign in with your admin email, then your authenticator app.

Production build: `npm run build` (output in `dist/`).
