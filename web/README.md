# Tthoron AI — web client (React + Vite)

Browser client for the Tthoron API: OTP sign-in, streaming chat with model picker and cost
estimate, wallet (top-ups from ৳5), Bronze · Silver · Gold plans, usage, settings.

```powershell
npm install
npm run dev        # http://localhost:5173 (proxies /v1 and /pay to the API on :8080)
npm run build
```

- Dev: the Vite proxy forwards `/v1` and `/pay` to `API_PROXY_TARGET` (default `http://localhost:8080`).
- Production: set `VITE_API_URL=https://api.example.com` at build time and add the web origin to
  the API's `WEB_ORIGINS`.
- Tokens are kept in `localStorage` for this MVP; moving the refresh token to an HttpOnly cookie
  is a follow-up before a public launch.
