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

All settings live in one variable, `APP_CONFIG` (a JSON object), in `backend/.env`, the backend's own env file (the web and mobile apps have theirs):

```powershell
Copy-Item .env.example .env
go run ./cmd/keygen
```

- Paste the values `keygen` prints into the matching `APP_CONFIG` fields.
- Check that `db.dsn` matches your database.

With `app.env` `"local"`, sign-in codes are shown on screen, payments use a test checkout, and chats get a fake reply. Fill these fields to turn on the real services (all fields: [RUNNING.md](RUNNING.md#app_config-fields)). AI providers are not configured here: set each provider's base URL and API key in the admin console (**Catalog → Providers**); they are stored in the database, the key encrypted with `providers.keys_key`.

| Real service | Fields |
|---|---|
| Email | `mail.resend_api_key`, `mail.from` |
| SMS | `sms.smsnetbd_api_key` |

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
