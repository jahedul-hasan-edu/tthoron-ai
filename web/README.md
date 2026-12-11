# Web (React + Vite): user app and admin console

## Setup

Requires Node.js 20+ and the backend running (see `../backend/README.md`).

```powershell
npm install
```

## Configure

`.env.local` (gitignored) points the dev server at the backend:

```
API_PROXY_TARGET=http://localhost:1000
ADMIN_PROXY_TARGET=http://localhost:9090
```

These are the defaults, so the file is optional in local.

For a production build, set `VITE_API_URL` (and `VITE_ADMIN_API_URL` if you host the console). Also add the web app's address to the backend's `WEB_ORIGINS`.

## Run

```powershell
npm run dev
```

- App: `http://localhost:1001`
- Admin console: `http://localhost:1001/admin`. Sign in with your admin email, then your authenticator app.

Production build: `npm run build` (output in `dist/`).
