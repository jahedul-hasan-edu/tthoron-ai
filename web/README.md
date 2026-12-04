# Tthoron AI — web client (React + Vite)

Browser client for the Tthoron API: OTP sign-in, streaming chat with model picker and cost
estimate, wallet (top-ups from ৳5), Bronze · Silver · Gold plans, usage, settings, plus the
operator console at `/admin` (lazy-loaded; see `backend/RUNNING.md` → Admin console).

```powershell
npm install
npm run dev        # http://localhost:5173 (proxies /v1 and /pay to the API on :8080)
npm run build
```

- Dev: the Vite proxy forwards `/v1` and `/pay` to `API_PROXY_TARGET` (default `http://localhost:8080`)
  and `/admin/v1` to `ADMIN_PROXY_TARGET` (default `http://localhost:9090`).
- Production: set `VITE_API_URL=https://api.example.com` (and `VITE_ADMIN_API_URL` for the admin
  listener) at build time and add the web origin to the API's `WEB_ORIGINS`.
- The admin token lives in `sessionStorage` (one tab, gone when the tab closes), separate from the
  user session.
- Tokens are kept in `localStorage` for this MVP; moving the refresh token to an HttpOnly cookie
  is a follow-up before a public launch.
