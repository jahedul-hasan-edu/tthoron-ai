# Backend (Go API)

## Setup

Requires Go 1.27+ and PostgreSQL 14+.

Start Postgres on port 5433, using one of these:

```powershell
# portable copy in this folder
.\.tools\pgsql\bin\pg_ctl.exe -D .\.pgdata -l .tools\pg.log -o "-p 5433 -c listen_addresses=localhost" start
# or Docker
docker compose -f docker-compose.dev.yml up -d
```

## Configure

```powershell
Copy-Item .env.example .env
go run ./cmd/keygen
```

- Paste the four lines `keygen` prints into `.env`.
- Check that `DB_DSN` matches your database.

With `APP_ENV=local`, sign-in codes are shown on screen, payments use a test checkout, and chats get a fake reply. Add these keys to `.env` to turn on the real services:

| Real service | Keys |
|---|---|
| AI answers | `OPENROUTER_API_KEY`, `HF_TOKEN` |
| Email | `RESEND_API_KEY`, `MAIL_FROM` |
| SMS | `SMSNETBD_API_KEY` |

Create the tables. Run it again after each pull:

```powershell
go run ./cmd/migrate up
```

Create an admin for the console:

```powershell
go run ./cmd/admin create --email you@example.com --roles superadmin --name "Your Name"
```

## Run

```powershell
go run ./cmd/api
```

- API: `http://localhost:1000` (`/healthz` returns `{"ok":true}`)
- Admin API: `http://localhost:9090`

Tests: `go test ./...`
