# Deploy: one Lightsail instance + Supabase (no Redis)

```
internet ──443──▶ Caddy (TLS, SSE pass-through) ──▶ api :1000 ──▶ Supabase Postgres
your PC ──ssh -L 9090──▶ 127.0.0.1:9090 ──▶ api admin :9090 (never public)
```

Ephemeral state (rate limits, OTP challenges, session denylist, concurrency slots) is stored in
Postgres (`migrations/0006_ephemeral_state.sql`, `internal/platform/redisx/postgres.go`), so
`REDIS_URL` stays empty. Chat streaming, resume and cancel work as in local, because there is
exactly one API instance. **Do not scale this to two instances**: the chat stream hub is in memory.
Move to Fargate/Kubernetes per `deploy/SPEC.md` for that.

## 1. Supabase
1. Create the project in the region closest to your Lightsail region.
2. Copy two connection strings into `APP_CONFIG` in `backend/.env` (see `backend/.env.example`): the
   **session pooler** (`db.dsn`, with `db.pooler_mode` `"session"`) and the **direct** connection
   (`db.migrator_dsn`).
3. Settings → API → Data API: make sure the exposed schemas do **not** include `app`.

## 1b. Resend (sign-in emails)
1. Sign up at resend.com → **Domains → Add domain**: use a subdomain such as `mail.yourdomain.com`.
2. Add the DNS records Resend shows (SPF/MX and DKIM; DMARC recommended) at your DNS host, then
   wait for **Verified**.
3. **API Keys → Create**: permission *Sending access*, restricted to that domain. Put it in
   `mail.resend_api_key`, and set `mail.from` to `Tthoron AI <login@mail.yourdomain.com>`.
4. Free plan is about 3,000 emails/month and 100/day; check resend.com/pricing. Past that, switch
   to the paid plan or Amazon SES (a new `mailer.Mailer` adapter).

## 1c. SMS (sms.net.bd) and WhatsApp
Each phone channel is on only when configured; `GET /v1/auth/otp/channels` returns the channels
that work (`["email","sms","whatsapp"]`), so the apps can show only those tabs.

- **SMS:** put the key in `sms.smsnetbd_api_key`. Recharge first: until the first recharge, sms.net.bd
  only delivers to your own registered number (error 421). The API logs the balance at startup
  and warns below ৳50.
- **WhatsApp:** Meta Business → WhatsApp → create an **Authentication** template (copy-code
  button) and get it approved. Set `whatsapp.token` (a System User permanent token),
  `whatsapp.phone_number_id` and `whatsapp.otp_template`.

If a channel fails, users get a plain message naming the other channels, and the response lists
them in `alternatives`. Provider details (balance, bad key, template) go to the logs only:
`docker compose logs api | grep otp`.

## 2. Lightsail instance
1. Lightsail → Create instance → Linux, **Ubuntu 24.04**, plan **2 GB RAM** (Go builds on the box;
   1 GB works only with the swap file below). Same region as Supabase.
2. Networking: attach a **static IP**. Firewall (IPv4 and IPv6): allow **22, 80, 443** only.
   Restrict 22 to your IP if you can.
3. DNS: add an `A` record `api.yourdomain.com → <static IP>`.
4. SSH in (Lightsail browser SSH or `ssh -i key.pem ubuntu@<static IP>`), then:

```bash
sudo fallocate -l 2G /swapfile && sudo chmod 600 /swapfile && sudo mkswap /swapfile && sudo swapon /swapfile
echo '/swapfile none swap sw 0 0' | sudo tee -a /etc/fstab
curl -fsSL https://get.docker.com | sudo sh
sudo usermod -aG docker ubuntu && exit   # log in again so the group applies
```

## 3. First deploy
```bash
git clone <your repo url> tthoron && cd tthoron/backend
cp .env.example .env && nano .env      # fill APP_CONFIG: app.env "prod", app.public_url https://api.yourdomain.com
                                       # (Caddy's HTTPS domain), db.*, mail.*, fresh keys from `go run ./cmd/keygen`
cd deploy/lightsail
docker compose build
docker compose run --rm migrate        # applies migrations to Supabase
docker compose up -d
curl https://api.yourdomain.com/healthz
docker compose logs -f api
```

First admin (the admin CLI uses `db.dsn`, so run it from your PC with the Supabase DSN in `APP_CONFIG` of your local `backend/.env`):
```powershell
go run ./cmd/admin create --email you@example.com --roles superadmin --name "Your Name"
```

## 4. Updates
```bash
cd ~/tthoron && git pull && cd backend/deploy/lightsail
docker compose build && docker compose run --rm migrate && docker compose up -d
```
Expect a few seconds of downtime while the container restarts; open SSE streams are cut and
clients reconnect.

## 5. Admin console
```powershell
ssh -i key.pem -L 9090:127.0.0.1:9090 ubuntu@<static IP>
```
Then point the local web console at `http://localhost:9090` and set `ADMIN_CONSOLE_ORIGIN` to the
console's origin.

## Notes
- Back up: Supabase handles database backups (daily on paid plans). Enable Lightsail automatic
  snapshots for the instance if you like; it holds no data apart from Caddy's certificates.
- Logs rotate at 5 × 20 MB per container.
- Expired ephemeral rows are swept every 5 minutes by the API.
