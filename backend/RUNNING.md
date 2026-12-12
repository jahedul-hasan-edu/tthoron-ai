# Running the backend (Core MVP)


Go API (Gin + pgx/GORM) for the Core MVP slice: OTP sign-in, catalog (Bronze · Silver · Gold),
credit wallet (holds → settle → ledger), BDT top-ups (৳5 minimum) and subscriptions via a test
gateway, streaming chat (SSE) with health guardrails, and usage summaries.

## Quick start (Windows, no Docker)

```powershell
cd backend
go run ./cmd/keygen            # paste the values into APP_CONFIG in backend/.env (see fields below)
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

## `APP_CONFIG` fields

All settings live in **one** variable, `APP_CONFIG`, a JSON object in `backend/.env` (copy
`backend/.env.example`). The API, admin API, `cmd/migrate` and `cmd/admin` read it; run them from
`backend/`. The web app (`web/.env`) and the mobile app (`android/.env`) have their own files, each
also one `APP_CONFIG` variable, so the three are configured and deployed independently. Unknown
fields are refused at startup. A plain process variable with the field's old UPPER_CASE name (`DB_DSN`, `HTTP_ADDR`, …; the `env`
tag in `internal/config/config.go`) wins over `APP_CONFIG`; docker compose uses that for
per-container overrides.

| Field | Required | Notes |
|-----|----------|-------|
| `app.env` | yes | `local` enables dev OTP codes in responses and the fake payment gateway |
| `app.http_addr`, `admin.addr` | no | API listener (`:1000`) and admin API listener (`:9090`). Never expose the admin one publicly |
| `app.public_url`, `app.web_url`, `app.web_origins` | no | API public URL (Caddy's HTTPS domain on Lightsail), checkout return URL, CORS allowlist (array) |
| `app.trusted_proxies` | prod, behind a proxy | Array of IPs/CIDRs of your load balancer. Only they may set `X-Forwarded-For`; empty means the TCP peer address is the client IP (rate limits, admin allowlist and IP pinning rely on it) |
| `db.dsn` | yes | Any PostgreSQL ≥ 14 URL |
| `db.pooler_mode` | no | `none` \| `session` \| `transaction`. Empty = inferred: port 6543 → `transaction`, else `none` |
| `db.migrator_dsn` | no | Migrations connection; defaults to `db.dsn` |
| `db.max_conns` | no | Pool size, default 6 |
| `state.redis_url` | no | Optional. Empty → ephemeral state lives in Postgres (migration 0006) |
| `state.store` | no | `postgres` (default) \| `memory` (local/dev only, single instance) when `redis_url` is empty |
| `auth.jwt_ed25519_seed`, `auth.otp_pepper` | yes | From `go run ./cmd/keygen`. `auth.jwt_kid` defaults to `k1` |
| `admin.jwt_ed25519_seed`, `admin.totp_key` | yes | From `go run ./cmd/keygen`. Separate admin key ring; `totp_key` encrypts authenticator secrets, so rotating it forces every admin to re-enrol |
| `providers.keys_key` | no | From `go run ./cmd/keygen`. AES-256 key that encrypts provider API keys entered in the admin console (stored as ciphertext in `app.providers.api_key_enc`, never returned by the API). Empty = saving a key is refused, so no provider can be used (local runs fall back to the fake provider). Rotating it makes stored keys unreadable: re-enter them |
| `admin.allowed_cidrs` | prod | Array of networks allowed to reach the admin API (VPN / office). Required outside local/dev |
| `admin.console_origins` | no | Origins allowed to call the admin API from a browser (CORS). Empty = `app.web_origins` |
| `admin.dual_credits_mc`, `admin.dual_daily_credits_mc`, `admin.dual_refund_poisha` | no | Dual-control thresholds: 1,000 credits per adjustment, 5,000 credits per admin per 24 h, ৳1,000 per refund |
| `mail.resend_api_key`, `mail.from` | prod | Sign-in codes by email via Resend. Optional in local (codes also come back as `dev_code`); set both to send real email |
| `sms.smsnetbd_api_key`, `sms.sender_id` | no | SMS codes via sms.net.bd. Empty → SMS off outside local. Set in local → real SMS are sent too |
| `sms.phone_daily_limit` | no | Max SMS + WhatsApp codes per 24 h, all users. Default 1000 |
| `whatsapp.token`, `whatsapp.phone_number_id`, `whatsapp.otp_template`, `whatsapp.otp_lang` | no | WhatsApp codes via the Cloud API (approved authentication template). The first three, or none |

## Admin console

The web app serves an operator console at `/admin` backed by `/admin/v1` on `admin.addr`. There is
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
- **Providers**: any OpenAI-compatible API, managed only here (the `app.providers` table), never
  in env. Set its base URL and paste its API key; the key is encrypted with `providers.keys_key`
  before it is stored and is never shown again. Without a base URL and key its models fall back to
  the fake provider in local and are unavailable elsewhere. Add the provider to a plan's
  `upstreams` so that plan's users can reach it.
- **System prompts**: "General" goes to every chat; the conversation's category prompt is added
  after it. Disabling a category hides it in the apps and stops its prompt.

Changes reach the API within 30 seconds (catalog cache).

Roles: `support`, `finance`, `trust_safety`, `catalog`, `superadmin`. Price, plan, top-up pack and
role changes, credit adjustments over 1,000 credits and refunds over ৳1,000 wait in **Approvals**
until a different admin approves them. Kill switches, suspensions, flags and settings apply at
once. Everything is written to the append-only `audit_logs` table.

## Moving the database (Supabase or any cloud Postgres)

Only `db.dsn` (and optionally `db.migrator_dsn`) changes. Nothing in the code is host-specific:
all SQL is schema-qualified (`app.*`), the only extensions are `citext` and `pg_trgm` (available
on Supabase, RDS, Cloud SQL, Azure, Neon), and the Supabase hardening migration is a no-op elsewhere.

| Host | API (`db.dsn`) | Migrations (`db.migrator_dsn`) |
|------|----------------|--------------------------------|
| Supabase | Direct `db.<ref>.supabase.co:5432` (IPv6) **or** session pooler `aws-0-<region>.pooler.supabase.com:5432` | Same as API (port 5432) |
| Supabase, serverless/many instances | Transaction pooler `…pooler.supabase.com:6543` (auto `transaction` mode: no prepared statements) | Still use port **5432** |
| RDS / Cloud SQL / Azure / Neon / self-hosted | Direct URL with `sslmode=require` | Same |

Why: the API is a long-lived server with a small pool (6 conns), so a direct or **session**
connection (5432) is best — it keeps the pgx statement cache. Use **6543** (transaction mode) only
when many instances would exhaust `max_connections`. Behind a pooler, `statement_timeout` /
`lock_timeout` are not sent in the startup packet; set them with `ALTER ROLE … SET`.

> Dev database (since 2026-12-12): Supabase project `ymtbgigwotgnawkcdkbf` (ap-southeast-2) through
> the session pooler `aws-0-ap-southeast-2.pooler.supabase.com:5432`, user `postgres.<ref>`,
> `db.pooler_mode` `"session"`. The direct `db.<ref>.supabase.co` host is IPv6-only, so it is unreachable
> from networks without IPv6. Pooled connections drop the API's `statement_timeout` / `lock_timeout` /
> `idle_in_transaction_session_timeout`; set them with `ALTER ROLE` on a dedicated app role, not on
> `postgres` (which migrations and the Supabase dashboard also use).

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
