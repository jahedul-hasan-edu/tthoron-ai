# admin — Implementation Spec
> Folder: `backend/internal/modules/admin/` · Parent: 01 §4.20, §9.2 (API5), §10 (BE-AB-15), 00 §6.6 · Backlog: BE-122 · Status: Draft v0.1

## 1. Purpose & boundaries
**Owns:**
- The admin API `/admin/v1` on a **separate listener** (`ADMIN_ADDR`).
- Admin identity: OIDC SSO plus mandatory MFA, and admin sessions. **Interim (implemented):** until an IdP exists, admins sign in with an email OTP (reusing `auth.CheckOTP`, which never creates a user) followed by a TOTP code from an authenticator app. The first sign-in enrols the authenticator; the secret is stored AES-256-GCM encrypted with `ADMIN_TOTP_KEY`, and each code is single-use per time step. Admin JWTs use their own Ed25519 key (`ADMIN_JWT_ED25519_SEED`) and `aud=tthoron-admin`, so user tokens are rejected. Sessions end after 30 min idle or 8 h.
- Provider API keys: an admin may enter a provider's key in the console. It is **write-only**: the HTTP handler seals it with AES-256-GCM (`providers.keys_key` in `APP_CONFIG`, associated data `provider:<id>`) before the action is submitted, so plaintext never reaches the action payload, the approvals table or the audit log; the audit row records only that a key was set. Only the ciphertext is stored (`app.providers.api_key_enc`), no read endpoint selects it, and the console shows only whether a key is stored. The gateway opens it in memory per request. Providers are managed only in the database (base URL and key; migration 0011 dropped the old `api_key_env` fallback): a provider without both is unavailable (the fake provider answers in local).
- RBAC (roles → permissions).
- The **dual-control approvals** engine.
- The audit-log store and search. It implements the `internal/pkg/audit.Writer` port used by every module.
- Tables: `admin_users`, `admin_sessions`, `admin_approvals` (additions), and `audit_logs` (01).

**Does NOT own:** the business effects themselves. Admin **orchestrates other modules' facades** through consumer ports: credits, refunds, catalog, flags, moderation, entitlements, users, sessions. It holds no business logic of its own beyond authorization, approvals, and audit.

**Admin web console:** in scope. It is served by the web app at `/admin` (`web/src/admin/`, a lazily loaded chunk users never download) and calls only `/admin/v1`; in development Vite proxies `/admin/v1` to `ADMIN_ADDR`. Navigation hides sections the admin's roles can't use; every mutation asks for a reason and reports "Sent for approval" when dual control applies.

**Implementation note (MVP):** the module is one package (`rbac.go`, `auth.go`, `audit.go`, `approvals.go`, `actions.go`, `queries.go`, `http.go`) rather than the `domain/app/infra` split below, matching the rest of the Core MVP. Every mutation is a named action in `actions.go` with its permission and dual-control policy, executed through one `submit` path. Bootstrap the first admin with `go run ./cmd/admin create --email … --roles superadmin`; there is no self-signup. Moderation, strikes and entitlement overrides are not built yet (their modules don't exist); risk tier is editable.

## 2. Files to create
```
admin/
├── module.go                    # New(Deps); RegisterAdmin(*httpx.Router /* admin listener */); Jobs()
├── domain/
│   ├── entities.go              # AdminUser, AdminSession, Role, Permission, Approval, ApprovalAction, AuditEntry/Query
│   ├── rbac.go                  # role → permissions (source of truth, reviewed in PRs)
│   ├── approvals.go             # policy: which actions need dual control (thresholds), state machine
│   ├── ports.go                 # repos + consumer ports to other modules (below)
│   └── errors.go
├── app/
│   ├── service.go
│   ├── usecase_session.go       # OIDC exchange + MFA, logout
│   ├── usecase_users.go         # search, detail, suspend/restore, revoke sessions
│   ├── usecase_credits.go       # adjust (± mc)
│   ├── usecase_refunds.go
│   ├── usecase_catalog.go       # model status/sort/fallbacks, price versions, plans
│   ├── usecase_killswitch.go
│   ├── usecase_trust.go         # reports queue, strikes, moderation events, entitlement overrides
│   ├── usecase_flags.go         # flags + remote settings
│   ├── usecase_approvals.go     # request / approve / reject / execute
│   └── usecase_audit.go         # search
├── infra/
│   ├── models_gorm.go · repo_gorm.go
│   ├── audit_gorm.go            # implements pkg/audit.Writer (WriteTx / Write) — used by ALL modules
│   ├── oidc.go                  # IdP discovery + JWKS cache; ID-token verification
│   ├── totp.go                  # app-level TOTP fallback (RFC 6238), secret envelope-encrypted
│   ├── jobs.go                  # approvals.expire, admin_sessions.prune
│   └── metrics.go
└── transport/
    ├── middleware.go            # IP allowlist → admin auth → permission → audit-read
    ├── dto.go · handlers_*.go · routes.go
```

## 3. Domain model
```go
type AdminUser struct{ ID uuid.UUID; Email string; DisplayName string; Roles []Role; Status string /* active|disabled */; TOTPEnc []byte; LastLoginAt *time.Time }
type Role string        // support|finance|trust_safety|catalog|superadmin
type Permission string  // see rbac.go
type Approval struct{ ID uuid.UUID; Action string; Payload json.RawMessage; PayloadHash []byte; Reason string
    RequestedBy uuid.UUID; RequestedAt time.Time; Status string /* pending|approved|rejected|expired|executed|failed */
    DecidedBy *uuid.UUID; DecidedAt, ExecutedAt *time.Time; ExpiresAt time.Time; Error *string }
```

**RBAC** (`rbac.go`; `superadmin` = every permission):

| Permission | support | finance | trust_safety | catalog |
|------------|:-:|:-:|:-:|:-:|
| `users:read` | ✓ | ✓ | ✓ | – |
| `users:sessions_revoke` | ✓ | – | ✓ | – |
| `users:suspend` | – | – | ✓ | – |
| `credits:adjust` | ✓ (≤ threshold) | ✓ | – | – |
| `payments:read` | ✓ | ✓ | – | – |
| `refunds:create` | – | ✓ | – | – |
| `catalog:read` / `catalog:write` | – | ✓ / – | – | ✓ / ✓ |
| `pricing:write` | – | – | – | ✓ |
| `killswitch:write` | – | – | – | ✓ |
| `abuse:read` / `abuse:resolve` | ✓ / – | – | ✓ / ✓ | – |
| `strikes:write`, `entitlements:write` | – | – | ✓ | – |
| `approvals:decide` | – | ✓ | ✓ | ✓ |
| `flags:write`, `admins:manage` | – | – | – | – |
| `audit:read` | ✓ (own actions) | ✓ | ✓ | ✓ |

An approver also needs the **underlying permission** of the action being approved.

**Dual control policy** (`approvals.go`):

| Action | Dual control when |
|--------|-------------------|
| `credits.adjust` | `abs(amount_mc) > ADMIN_DUAL_CREDITS_MC` **or** the requester's 24 h total > `ADMIN_DUAL_DAILY_CREDITS_MC` |
| `refunds.create` | `amount_poisha > ADMIN_DUAL_REFUND_POISHA` |
| `pricing.publish` (new `model_prices` version), `plans.update` | **Always** (00 §6.6) |
| `admins.manage` (grant or revoke roles) | **Always** |
| `killswitch.set`, `users.suspend`, `flags.set`, `settings.set` (incl. maintenance) | Never. Single control, because these are emergency levers. Audited. |

**Approval state machine:**
- `pending → approved → executed | failed`
- `pending → rejected`
- `pending → expired` (after 24 h)
- `failed → executed` (retry)

## 4. Ports & contracts
```go
// internal/pkg/audit (ADDITION to pkg; interface + types live in pkg, implementation here)
type Entry struct{ ActorType string /* user|admin|system */; ActorID uuid.UUID; Action, TargetType, TargetID string; IP netip.Addr; Meta map[string]any }
type Writer interface{ WriteTx(ctx context.Context, e Entry) error; Write(ctx context.Context, e Entry) error }

// Consumer ports (admin → any domain; implementations wired in internal/app)
type Users interface{ Get(ctx context.Context, id uuid.UUID) (user.User, error); SetStatus(ctx context.Context, id uuid.UUID, status, reason string, actor uuid.UUID) error }
type UserSearch interface{ Find(ctx context.Context, q UserQuery) ([]user.User, error) }                    // exact: id | phone E.164 | email
type Sessions interface{ RevokeAllTx(ctx context.Context, userID uuid.UUID, reason string) error }          // auth
type Credits interface{ Wallet(ctx context.Context, ws uuid.UUID) (credit.WalletView, error)
    AdjustTx(ctx context.Context, r credit.AdjustRequest) error }                                           // ADDITION to credit facade (signed mc, reason, actor, idempotency key)
type Payments interface{ Refund(ctx context.Context, r payment.RefundRequest) (payment.Refund, error)      // ADDITION to payment facade; idempotent by key
    Intent(ctx context.Context, id uuid.UUID) (payment.Intent, error) }
type Catalog interface{ SetModelStatus(ctx context.Context, id, status string) error                       // ADDITIONS to catalog facade
    UpdateModel(ctx context.Context, id string, patch catalog.ModelPatch) error
    PublishPrice(ctx context.Context, p catalog.NewPrice) (uuid.UUID, error)
    SetProviderStatus(ctx context.Context, id, status string) error
    UpdatePlan(ctx context.Context, id string, patch catalog.PlanPatch) error }
type Trust interface{ Reports(ctx context.Context, q moderation.ReportQuery) ([]moderation.Report, string, error)
    ResolveReport(ctx context.Context, id uuid.UUID, action string, actor uuid.UUID) error
    AdjustStrikes(ctx context.Context, userID uuid.UUID, delta int, reason string, actor uuid.UUID) error }   // moderation facade additions
type Entitlements interface{ SetOverride(ctx context.Context, o entitlement.Override, actor uuid.UUID) error; RemoveOverride(ctx context.Context, id, actor uuid.UUID) error }
type Config interface{ SetFlag(ctx context.Context, key string, r remoteconfig.FlagRules, actor uuid.UUID) error
    SetSetting(ctx context.Context, key string, v json.RawMessage, actor uuid.UUID) error }
type OIDCVerifier interface{ Verify(ctx context.Context, rawIDToken string) (OIDCClaims, error) }           // iss, aud, sub, email, hd, amr, acr
```

## 5. Use-cases
**Session exchange** `POST /admin/v1/session {id_token, totp?}`:
1. `OIDCVerifier.Verify`: `iss == ADMIN_OIDC_ISSUER`, `aud == ADMIN_OIDC_CLIENT_ID`, `email_verified`, `hd ∈ ADMIN_ALLOWED_DOMAINS`.
2. Look up `admin_users` by email (`status=active`). Unknown → `auth.invalid`. There is no self-provisioning.
3. **MFA:**
   - `ADMIN_MFA_MODE=idp_claim` requires `amr` ∋ `mfa`/`otp`/`hwk`, or `acr ≥` the configured level.
   - `totp` mode requires a valid TOTP (±1 step) and replay-guards the counter in Redis `admin:totp:{admin}:{counter}` (TTL 90 s).
4. Insert an `admin_sessions` row. Issue an admin JWT (EdDSA, **separate key ring** `ADMIN_JWT_KEYS_SECRET_REF`, `aud=tthoron-admin`) with an idle TTL of 30 min (sliding, via `last_seen_at`) and an absolute TTL of 8 h.
5. Audit `admin.login`.

**Admin auth middleware** (per request):
1. IP ∈ `ADMIN_ALLOWED_CIDRS`.
2. Bearer verified.
3. Session not revoked. One PK read, cached 30 s.
4. `RouteSpec.Permission` ∈ the admin's roles.

**Mutation pattern** (every write use-case):
```
needs := approvals.Needs(action, payload, requesterDailyTotal)
if needs → tx{ INSERT admin_approvals(pending, payload_hash=sha256(canonical payload), expires_at=now+24h); audit.WriteTx("approval.requested") } → 202 {approval_id}
else     → execute(action, payload, idemKey="admin:"+requestID) ; audit.WriteTx("<action>") → 200
```

**Approve** `POST /admin/v1/approvals/{id}/approve`:
1. Tx: `SELECT … FOR UPDATE`. Require `status='pending'`, `expires_at > now()`, `requested_by <> $me` (also a DB `CHECK`), and that the approver holds both the action's permission and `approvals:decide`. Set `approved`. Audit.
2. **After commit**, execute with idempotency key `approval:{id}`:
   - `credits.adjust` → `Credits.AdjustTx` inside its own `WithTx` with audit.
   - `refunds.create` → `Payments.Refund`. A gateway network call, so outside any tx.
   - `pricing.publish` → `Catalog.PublishPrice`.
3. On success → `executed`. On error → `failed` with an error string. `POST /approvals/{id}/execute` retries `failed` approvals; it is idempotent through the key.
4. **Reject:** sets `status=rejected` with a reason (any approver except the requester).

**Users:**
- *Search:* exact match only (UUID, E.164, email). Results are masked by default. `?reveal=true` needs `users:read` and writes `audit("users.pii_reveal")`.
- *Detail:* aggregates user, devices, sessions (families), wallet view, subscription, strikes, last 20 moderation events. **No message content.**
- *Suspend/restore:* `Users.SetStatus` plus `Sessions.RevokeAllTx` on suspend, plus `Invalidator.Publish("entitlement","user:{id}")`.

**Kill switch** `PUT /admin/v1/kill-switches/{scope}/{id} {status}`:
- `scope ∈ provider|model`. Calls catalog (propagates < 2 s, 01 §4.4).
- `scope=feature` → `Config.SetFlag(feature.<id>, {kill:true|false})`.

**Audit search:**
- Requires `from`/`to` with a range ≤ 31 days (partition pruning).
- Filters: `actor_id`, `action` prefix, `target_type` + `target_id`.
- Keyset pagination on `(created_at, id) DESC`.
- `support` sees only its own actions unless it also holds a broader role.

**Every** admin request, reads included, produces an audit row:
- Mutations write it in-tx via `WriteTx`.
- Reads use `Write` after the handler: `action = "<permission>.read"`, `target`, and the query shape. Raw search values are hashed.

## 6. Transport
Listener `ADMIN_ADDR`, router prefix `/admin/v1`, Auth = `AuthAdmin`. CORS allows only `ADMIN_CONSOLE_ORIGIN`. Rate limits: `read` 300/min and `write` 60/min, both per admin.

| Method | Path | Permission | Idem | Notes |
|--------|------|------------|------|-------|
| POST | `/session` | — (AuthNone + IP allowlist) | – | OIDC exchange + MFA |
| POST | `/session/logout` | — | – | |
| GET | `/users` · `/users/{id}` | users:read | – | `?q=` exact |
| POST | `/users/{id}/suspend` · `/users/{id}/restore` | users:suspend | – | `{reason, until?}` |
| POST | `/users/{id}/sessions/revoke-all` | users:sessions_revoke | – | |
| POST | `/users/{id}/strikes` | strikes:write | – | `{delta, reason}` |
| GET | `/workspaces/{id}/wallet` · `/workspaces/{id}/ledger` | users:read | – | |
| POST | `/credits/adjustments` | credits:adjust | IdemPostgres | `{workspace_id, amount_mc, reason, ticket}` → 200 or 202 |
| GET | `/payments/intents` · `/payments/intents/{id}` | payments:read | – | `?status&gateway&from&to` |
| POST | `/refunds` | refunds:create | IdemPostgres | `{intent_id, amount_poisha, reason}` |
| GET / PATCH | `/catalog/models` · `/catalog/models/{id}` | catalog:read / catalog:write | – | status, sort, fallbacks |
| POST | `/catalog/models/{id}/prices` | pricing:write | IdemPostgres | Always approval |
| PATCH | `/catalog/plans/{id}` | pricing:write | IdemPostgres | Always approval |
| PUT | `/kill-switches/{scope}/{id}` | killswitch:write | – | `{status: enabled\|degraded\|disabled}` |
| GET | `/abuse/reports` · POST `/abuse/reports/{id}/resolve` | abuse:read / abuse:resolve | – | |
| GET | `/moderation/events` | abuse:read | – | `?user_id` |
| POST / DELETE | `/entitlements/overrides` · `/entitlements/overrides/{id}` | entitlements:write | – | |
| GET / PUT | `/flags` · `/flags/{key}` | flags:write | – | |
| PUT | `/settings/{key}` | flags:write | – | maintenance, min version, gateways, pins |
| GET | `/approvals` · POST `/approvals/{id}/approve\|reject\|execute` | approvals:decide | – | |
| GET | `/audit` | audit:read | – | `from`, `to` required |
| GET / POST / PATCH | `/admins` · `/admins/{id}` | admins:manage | – | Role grants are always dual control |

## 7. Persistence
**Additions:**
```sql
CREATE TABLE app.admin_users (id uuid PRIMARY KEY, email citext UNIQUE NOT NULL, display_name text, roles text[] NOT NULL,
  status text NOT NULL CHECK (status IN ('active','disabled')), totp_enc bytea, last_login_at timestamptz, created_at timestamptz NOT NULL);
CREATE TABLE app.admin_sessions (id uuid PRIMARY KEY, admin_user_id uuid NOT NULL REFERENCES app.admin_users,
  created_at timestamptz NOT NULL, last_seen_at timestamptz NOT NULL, expires_at timestamptz NOT NULL, revoked_at timestamptz, ip inet, user_agent text);
CREATE TABLE app.admin_approvals (id uuid PRIMARY KEY, action text NOT NULL, payload jsonb NOT NULL, payload_hash bytea NOT NULL,
  reason text NOT NULL, requested_by uuid NOT NULL, requested_at timestamptz NOT NULL, status text NOT NULL,
  decided_by uuid, decided_at timestamptz, executed_at timestamptz, expires_at timestamptz NOT NULL, error text,
  CHECK (decided_by IS NULL OR decided_by <> requested_by));
CREATE INDEX ON app.admin_approvals (status, requested_at DESC) WHERE status IN ('pending','failed');
```

- `audit_logs` (01, monthly partitions). Per-partition indexes (migrations addition):
  - `(actor_id, created_at DESC)`
  - `(target_type, target_id, created_at DESC)`
  - `(action, created_at DESC)`
- **Append-only:** the `app_api` and `app_worker` roles have `INSERT, SELECT` only. No `UPDATE`/`DELETE` (migrations grants).
- *P2:* hash-chain columns `prev_hash`/`hash` for tamper evidence.
- Daily credits total for the threshold check:
  ```sql
  SELECT coalesce(sum(abs((payload->>'amount_mc')::bigint)),0)
  FROM app.admin_approvals ... UNION ALL audit 'credits.adjust' rows of last 24h
  ```
  This is computed from `audit_logs` `meta.amount_mc` for the requester.

## 8. Jobs
| Kind | Queue | Schedule | Behavior |
|------|-------|----------|----------|
| `approvals.expire` *(addition)* | maintenance | every 15 min | `pending AND expires_at < now()` → `expired` + audit |
| `admin_sessions.prune` *(addition)* | maintenance | daily | Delete expired or revoked sessions older than 30 d |

## 9. Concurrency & performance
- Low volume. Correctness beats speed. Every admin query has `statement_timeout` 10 s (role `app_admin`) and keyset pagination.
- User search uses exact-match indexes only. No `ILIKE` scans on `users`.
- The admin listener has its own ingress limiter (100 in-flight), so it never shares the public listener's pools.
- Approval execution that calls gateways runs outside DB txs (01 §8.4).

## 10. Security & abuse
- **BE-AB-15 controls:**
  - Network isolation (separate listener, VPN or zero-trust, IP allowlist).
  - SSO + MFA.
  - RBAC with an explicit permission on every RouteSpec. A route without a permission fails at boot.
  - Dual control: `requested_by ≠ decided_by` enforced in both app and DB.
  - Immutable audit log.
  - Quarterly access review: export from `/admins` plus the audit trail.
- **PII:** masked by default. Reveal is audited. No message or prompt content is exposed through admin.
- Admin JWTs use a separate key ring and audience from user tokens, so tokens cannot be confused.

## 11. Config
| Key | Default |
|-----|---------|
| `ADMIN_ADDR` | `:9090` (01 §15) |
| `ADMIN_ALLOWED_CIDRS` | — (required in prod) |
| `ADMIN_CONSOLE_ORIGIN` | — |
| `ADMIN_OIDC_ISSUER`, `ADMIN_OIDC_CLIENT_ID`, `ADMIN_ALLOWED_DOMAINS` | — |
| `ADMIN_MFA_MODE` | `idp_claim` (`totp` fallback) |
| `ADMIN_JWT_KEYS_SECRET_REF`, `ADMIN_SESSION_IDLE_TTL`, `ADMIN_SESSION_ABS_TTL` | —, `30m`, `8h` |
| `ADMIN_DUAL_CREDITS_MC` / `ADMIN_DUAL_DAILY_CREDITS_MC` | `1000000` (1,000 credits) / `5000000` |
| `ADMIN_DUAL_REFUND_POISHA` | `100000` (৳1,000) |
| `ADMIN_APPROVAL_TTL` | `24h` |

> **Resolved:** `ADMIN_ADDR` (`:9090`) serves the admin API only. The ops endpoints (`/healthz`, `/readyz`, `/metrics`, `/debug/pprof`) live on `OPS_ADDR` (`:9091`), mounted by `platform/httpx` (01 §15).

## 12. Observability
- **Metrics:**
  - `admin_requests_total{permission,result}`
  - `admin_login_total{result,mfa_mode}`
  - `admin_approvals_total{action,status}`
  - `admin_approvals_pending` (gauge)
  - `admin_credit_adjust_mc_total{direction}`
  - `audit_write_errors_total{module}`
- **Alerts:**
  - Any `audit_write_errors_total` increase.
  - More than 3 failed admin logins in 10 min from one admin.
  - Pending approvals older than 12 h.

## 13. Tests & acceptance checklist
- [ ] Request from an IP outside `ADMIN_ALLOWED_CIDRS` → connection refused or 403 before auth runs.
- [ ] OIDC token from a wrong `hd`, without MFA `amr`, or for an unknown admin → `auth.invalid`. TOTP replay in the same step → rejected.
- [ ] User JWT presented to the admin API → 401 (audience/key-ring separation).
- [ ] Every admin RouteSpec has a Permission (boot test). The RBAC table test covers every role × route allow/deny.
- [ ] Credit adjust under the threshold executes immediately with ledger and audit in one tx. Over the threshold → 202 and pending.
- [ ] Self-approval → `conflict.state`. The DB CHECK also rejects a direct SQL attempt.
- [ ] Approval execution failure (fake gateway down) → `failed`. Retry executes exactly once (idempotency key).
- [ ] `pricing.publish` always needs approval, even for superadmin.
- [ ] Kill switch for a model → catalog status changes and `/v1/models` reflects it in < 2 s.
- [ ] Every request in the suite produced exactly one audit row. `UPDATE app.audit_logs` as `app_api` → permission denied.
- [ ] Audit search without `from`/`to`, or with a range > 31 d → `validation.failed`.
- [ ] Approvals pending > 24 h → `expired` by the job.

## Abuse hardening (from docs/specs/03-abuse-hardening.md)

- admin rate class 120/min, bulk/export 5/min, export ≤10k rows, sessions 8 h with IP pinning, alert when sensitive actions exceed 20 per admin per hour. Canonical matrix row: 03 §3; bounds: 03 §7.

