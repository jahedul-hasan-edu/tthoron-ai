# Running the backend (Core MVP)


Go API (Gin + pgx/GORM) for the Core MVP slice: OTP sign-in, catalog (Bronze · Silver · Gold),
credit wallet (holds → settle → ledger), BDT top-ups (৳5 minimum) and subscriptions via a test
gateway, streaming chat (SSE) with health guardrails, and usage summaries.

## Quick start (Windows, no Docker)

```powershell
cd backend
go run ./cmd/keygen            # paste the four lines into .env (see .env keys below)
go run ./cmd/migrate up        # schema + seed (plans, models, prices, top-up packs)
go run ./cmd/api               # API on :1000, admin API on :9090
```

Local Postgres used in development is a portable PostgreSQL 17 in `backend/.tools/pgsql`
(gitignored), data in `backend/.pgdata` (gitignored), on port **5433**:

```powershell
.\.tools\pgsql\bin\pg_ctl.exe -D .\.pgdata -l .tools\pg.log -o "-p 5433 -c listen_addresses=localhost" start
.\.tools\pgsql\bin\pg_ctl.exe -D .\.pgdata stop
```

With a working Docker (Linux containers), `docker compose -f docker-compose.dev.yml up -d` gives
Postgres on 5433 and Redis on 6380 instead.

## `.env` keys

| Key | Required | Notes |
|-----|----------|-------|
| `APP_ENV` | yes | `local` enables dev OTP codes in responses and the fake payment gateway |
| `DB_DSN` | yes | Any PostgreSQL ≥ 14 URL |
| `DB_POOLER_MODE` | no | `none` \| `session` \| `transaction`. Inferred: port 6543 → `transaction`, else `none` |
| `DB_MIGRATOR_DSN` | no | Migrations connection; defaults to `DB_DSN` |
| `REDIS_URL` | no | Optional. Empty → ephemeral state lives in Postgres (migration 0006) |
| `STATE_STORE` | no | `postgres` (default) \| `memory` (local/dev only, single instance) when `REDIS_URL` is empty |
| `JWT_ED25519_SEED`, `OTP_PEPPER` | yes | From `go run ./cmd/keygen` |
| `ADMIN_JWT_ED25519_SEED`, `ADMIN_TOTP_KEY` | yes | From `go run ./cmd/keygen`. Separate admin key ring; `ADMIN_TOTP_KEY` encrypts authenticator secrets, so rotating it forces every admin to re-enrol |
| `ADMIN_ADDR` | no | Admin API listener, default `:9090`. Never expose it publicly |
| `ADMIN_ALLOWED_CIDRS` | prod | Comma-separated networks allowed to reach the admin API (VPN / office). Required outside local/dev |
| `ADMIN_CONSOLE_ORIGIN` | no | Origins allowed to call the admin API from a browser (CORS). Defaults to `WEB_ORIGINS` |
| `TRUSTED_PROXIES` | prod, behind a proxy | Comma-separated IPs/CIDRs of your load balancer. Only they may set `X-Forwarded-For`; empty means the TCP peer address is the client IP (rate limits, admin allowlist and IP pinning rely on it) |
| `ADMIN_DUAL_CREDITS_MC`, `ADMIN_DUAL_DAILY_CREDITS_MC`, `ADMIN_DUAL_REFUND_POISHA` | no | Dual-control thresholds: 1,000 credits per adjustment, 5,000 credits per admin per 24 h, ৳1,000 per refund |
| `RESEND_API_KEY`, `MAIL_FROM` | prod | Sign-in codes by email via Resend. Optional in local (codes also come back as `dev_code`); set both to send real email |
| `SMSNETBD_API_KEY`, `SMSNETBD_SENDER_ID` | no | SMS codes via sms.net.bd. Empty → SMS off outside local. Set in local → real SMS are sent too |
| `WHATSAPP_TOKEN`, `WHATSAPP_PHONE_NUMBER_ID`, `WHATSAPP_OTP_TEMPLATE`, `WHATSAPP_OTP_LANG` | no | WhatsApp codes via the Cloud API (approved authentication template). All three or none |
| `OTP_PHONE_DAILY_LIMIT` | no | Max SMS + WhatsApp codes per 24 h, all users. Default 1000 |
| `OPENROUTER_API_KEY`, `HF_TOKEN` | no | Empty → that upstream is served by the fake provider (`provider: "fake"`) |
| `WEB_ORIGINS`, `WEB_URL`, `PUBLIC_URL` | no | CORS allowlist, checkout return URL, API public URL |

## Admin console

The web app serves an operator console at `/admin` backed by `/admin/v1` on `ADMIN_ADDR`. There is
no self-signup; create the first admin from the command line:

```powershell
go run ./cmd/admin create --email you@example.com --roles superadmin --name "Your Name"
go run ./cmd/admin list
go run ./cmd/admin reset-totp --email you@example.com   # lost authenticator
```

Sign in at `http://localhost:1001/admin`: the email code (shown on screen in local), then scan the
QR code with an authenticator app. Add a second admin from the console's **Admins** page; that
needs another admin's approval, so for the very first pair create both with the CLI.

### Models, providers and system prompts (Catalog page)

- **Models**: model ID, name, provider, provider model ID, context window, max output, cost type
  (low/medium/high), temperature, top p, top k, reasoning effort, base URL, timeout, empty-reply
  retries, enabled/disabled, and which of text / image / video it serves. A new model starts
  disabled: publish its price (second admin approves), then enable it.
- **Defaults**: one default model per text / image / video. Web and mobile preselect it, and a chat
  sent without a model uses the text default.
- **Providers**: any OpenAI-compatible API. Set its base URL and the *name* of the env var holding
  its key; put the key in `backend/.env` (or the server's `.env`) and restart. Add the provider to a
  plan's `upstreams` so that plan's users can reach it.
- **System prompts**: "General" goes to every chat; the conversation's category prompt is added
  after it. Disabling a category hides it in the apps and stops its prompt.

Changes reach the API within 30 seconds (catalog cache).

Roles: `support`, `finance`, `trust_safety`, `catalog`, `superadmin`. Price, plan, top-up pack and
role changes, credit adjustments over 1,000 credits and refunds over ৳1,000 wait in **Approvals**
until a different admin approves them. Kill switches, suspensions, flags and settings apply at
once. Everything is written to the append-only `audit_logs` table.

## Moving the database (Supabase or any cloud Postgres)

Only `DB_DSN` (and optionally `DB_MIGRATOR_DSN`) changes. Nothing in the code is host-specific:
all SQL is schema-qualified (`app.*`), the only extensions are `citext` and `pg_trgm` (available
on Supabase, RDS, Cloud SQL, Azure, Neon), and the Supabase hardening migration is a no-op elsewhere.

| Host | API (`DB_DSN`) | Migrations (`DB_MIGRATOR_DSN`) |
|------|----------------|--------------------------------|
| Supabase | Direct `db.<ref>.supabase.co:5432` (IPv6) **or** session pooler `aws-0-<region>.pooler.supabase.com:5432` | Same as API (port 5432) |
| Supabase, serverless/many instances | Transaction pooler `…pooler.supabase.com:6543` (auto `transaction` mode: no prepared statements) | Still use port **5432** |
| RDS / Cloud SQL / Azure / Neon / self-hosted | Direct URL with `sslmode=require` | Same |

Why: the API is a long-lived server with a small pool (6 conns), so a direct or **session**
connection (5432) is best — it keeps the pgx statement cache. Use **6543** (transaction mode) only
when many instances would exhaust `max_connections`. Behind a pooler, `statement_timeout` /
`lock_timeout` are not sent in the startup packet; set them with `ALTER ROLE … SET`.

> The Supabase host given for dev (`db.omqrepfgtlqzddttazlf.supabase.co`) did not resolve in DNS
> on 2026-12-04 — the project is likely paused or the ref is wrong. Unpause it, then set
> `DB_DSN=postgresql://postgres:<password>@db.<ref>.supabase.co:5432/postgres?sslmode=require`
> and run `go run ./cmd/migrate up`.

## What is real vs. stubbed

| Area | Status |
|------|--------|
| Auth | Email/phone OTP, EdDSA JWT (15 min), rotating refresh with reuse detection. Dev delivery returns `dev_code`; SMS/email adapters, Google Sign-In, Play Integrity: later |
| Credits | Full hold → settle → ledger with consumption order, lazy expiry, daily allowance, hold sweeper |
| Payments | Idempotent intents, ৳5 minimum, exactly-once fulfilment, gateway fee captured. **Gateway is a local test checkout**; SSLCommerz/bKash/Nagad adapters: later |
| Chat | SSE per 01 §6.3, reattach (`Last-Event-ID`), cancel, idempotent sends, entitlement + D-11, concurrency slots, RPM limits |
| Safety | Keyword health/emergency guardrail; Llama Guard–class classifier: later |
| Admin | Console at `/admin`: users, wallets and credit adjustments, payments and refunds, subscriptions, catalog (models and their settings, text/image/video defaults, providers, category system prompts, prices, plans, packs, kill switches), finance (FX, infra, margin), usage, flags and settings, approvals, audit log, admins. Email OTP + TOTP sign-in stands in for OIDC SSO. Refunds reverse credits only; real gateway refund calls come with the gateway adapters |
| Not yet | Images, video, documents, agents, Weave, moderation queue, River jobs, Redis Streams fan-out (in-process hub today), OpenAPI codegen |

Code layout is simplified to one package per module (`internal/modules/<m>`) instead of the
`domain/app/infra/transport` split in backend/SPEC §3; the cross-module ports follow backend/SPEC §4–5.
