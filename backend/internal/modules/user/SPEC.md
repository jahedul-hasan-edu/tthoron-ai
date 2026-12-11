# user — Implementation Spec
> Folder: `backend/internal/modules/user/` · Parent: 01 §4.2, §6.2, §9.4 · Backlog: BE-103, BE-121 · Status: Draft v0.1

## 1. Purpose & boundaries
**Owns:**
- Tables `users` and `devices`.
- Profile read/update and preferences.
- Device upsert, push tokens, and device risk tier.
- The account-deletion lifecycle (request → 30-day window → purge) and the data-export job.
- The personal-workspace bootstrap call during signup (same tx).

**Does NOT own:**
- Identities and sessions (`auth`).
- Workspace rows (`workspace`, called through a port).
- Other modules' data. Export and purge go through the `ExportSource` and `Purger` ports, which each owning module implements.

## 2. Files to create
```
user/
├── module.go
├── domain/
│   ├── entities.go     # User, Device, Prefs, NewUser, DeviceUpsert, ProfilePatch, PushToken, DeletionState
│   ├── ports.go        # UserRepo, DeviceRepo, PersonalWorkspaceCreator, SessionRevoker, StepUpVerifier, ExportSource, Purger, ExportSink, Notifier
│   ├── policy.go       # PATCH allowlist + validators, risk-tier derivation, purge window
│   └── errors.go
├── app/
│   ├── service.go              # facade (below)
│   ├── usecase_profile.go      # GetMe, PatchMe
│   ├── usecase_devices.go      # UpsertDeviceTx, SetPushToken, ClearPushToken
│   ├── usecase_delete.go       # RequestDeletion, RestoreTx, Purge (job body)
│   └── usecase_export.go       # RequestExport, BuildExport (job body)
├── infra/
│   ├── models_gorm.go  ├── repo_gorm.go
│   ├── export_zip.go   # streaming zip → storage multipart upload
│   ├── jobs.go         # account.export, account.delete
│   └── metrics.go
└── transport/ dto.go · handler.go · routes.go
```

## 3. Domain model
```go
type User struct{ ID uuid.UUID; DisplayName string; Email *string; PhoneE164 *string; Locale string /* en|bn */
    Status string /* active|restricted|suspended|deleted|purged */; RiskTier string; Prefs Prefs
    DeletionRequestedAt, PurgeAfter *time.Time; CreatedAt time.Time }
type Prefs struct{ Theme string /* system|light|dark */; AutoFallback bool /* default true */; AnalyticsOptIn bool; HistoryRetentionDays int /* 0 = plan default */ }
type Device struct{ ID, UserID uuid.UUID; InstallID, Platform, AppVersion, Model string; PushToken *string
    Integrity json.RawMessage; IntegrityCheckedAt *time.Time; RiskTier string; LastSeenAt time.Time }
type NewUser struct{ DisplayName string; PhoneE164, Email *string; Locale string }
type DeviceUpsert struct{ UserID uuid.UUID; InstallID, Platform, AppVersion, Model string; Integrity json.RawMessage; RiskTier string }
type PushToken struct{ DeviceID uuid.UUID; Token, Locale string }
```

**Rules:**
- **Status machine:**
  - `active ⇄ restricted` (moderation).
  - `active → suspended → active` (admin).
  - `active → deleted → active` (restore within the window).
  - `deleted → purged` (job).
- Effective risk tier is `min(users.risk_tier override, devices.risk_tier)` with `limited < standard < trusted`. Auth puts it in the `rt` claim.
- **Tombstone:** a purged user row keeps `id`, `status='purged'`, `phone_hmac`, `created_at`. All other personal fields are NULL. `phone_hmac` blocks a second free grant for the same phone (BE-AB-01; legal confirm under D-03).

## 4. Ports & contracts
```go
// Facade
func (s *Service) CreateTx(ctx context.Context, in NewUser) (User, uuid.UUID /*personal workspaceID*/, error)
func (s *Service) Get(ctx context.Context, id uuid.UUID) (User, error)
func (s *Service) UpsertDeviceTx(ctx context.Context, in DeviceUpsert) (Device, error)
func (s *Service) RestoreTx(ctx context.Context, userID uuid.UUID) error
func (s *Service) PushTokens(ctx context.Context, userID uuid.UUID) ([]PushToken, error)   // notification adapter
func (s *Service) ClearPushToken(ctx context.Context, deviceID uuid.UUID) error             // dead-token pruning
func (s *Service) SetStatus(ctx context.Context, userID uuid.UUID, status, reason string, actor uuid.UUID) error // admin, moderation

// Consumer ports (primitive types only → no import of higher modules)
type PersonalWorkspaceCreator interface{ CreatePersonalTx(ctx context.Context, ownerID uuid.UUID, name string) (uuid.UUID, error) } // workspace/app
type SessionRevoker interface{ RevokeAllTx(ctx context.Context, userID uuid.UUID, reason string) error }                         // auth/app
type StepUpVerifier interface{ ConsumeStepUp(ctx context.Context, p principal.Principal, token, scope string) error }           // auth/app (adapter)
type SubscriptionCanceller interface{ CancelForDeletionTx(ctx context.Context, workspaceID uuid.UUID) error }                    // subscription (adapter)
type Notifier interface{ EnqueueTx(ctx context.Context, n notification.Notification) error }                                     // DAG addition user → notification
type ExportSource interface{ Name() string; Export(ctx context.Context, userID, workspaceID uuid.UUID, sink ExportSink) error }
type ExportSink interface{ Create(path string) (io.Writer, error) }    // one zip entry per call; streaming
type Purger interface{ Name() string; Purge(ctx context.Context, userID, workspaceID uuid.UUID) error } // must be idempotent, batch ≤1,000 rows/tx
```
`ExportSource` and `Purger` are implemented by chat, agent, file, image, document, credit (ledger export only), payment (invoices export only), and notification. They are registered in `internal/app`.

## 5. Use-cases
**CreateTx** (called by auth inside `WithTx`):
1. Insert `users`. `display_name` defaults to `""`. `phone_hmac = HMAC(pepper, phone)` when a phone is present.
2. `PersonalWorkspaceCreator.CreatePersonalTx(userID, name)`. It also opens the wallet.
3. Return the user and workspace ID.
4. Unique violation on `phone_e164` or `email` → `conflict.state`. Auth retries via the identity lookup.

**UpsertDeviceTx:**
- `INSERT … ON CONFLICT (user_id, install_id) DO UPDATE` refreshing `app_version, model, integrity, integrity_checked_at, risk_tier, last_seen_at`, then `RETURNING`.

**GetMe:**
- Returns the user with masked identifiers (`+880 1•••••••45`, `a•••@gmail.com`), `prefs`, `workspace_id`, and `deletion` state.

**PatchMe:**
- **Allowlist only.** Any other field → `validation.failed{field}`.
- `display_name`: trimmed, 1–60 runes, no control or zero-width characters.
- `locale ∈ {en, bn}`.
- `prefs.theme ∈ {system, light, dark}`, `prefs.auto_fallback` bool, `prefs.analytics_opt_in` bool.
- `prefs.history_retention_days ∈ {30, 90, 365, 0}`. Values above the plan default are rejected for Bronze.
- Email and phone changes are **not** in v1 PATCH. A Phase 2 endpoint will require step-up with scope `phone.change`.

**SetPushToken:**
- `PUT /devices/current/push-token {token}` (≤ 4 KB) for `principal.DeviceID`.
- Clears the same token from any other device row (unique token).

**RequestDeletion:**
1. `DELETE /me` with header `X-Step-Up-Token` → `StepUpVerifier.ConsumeStepUp(scope="account.delete")`.
2. Guard: an owner of a team workspace with other members → `conflict.state{reason:"team_owner"}` (Phase 3).
3. Tx:
   - `status='deleted'`, `deletion_requested_at=now`, `purge_after=now+USER_PURGE_WINDOW`.
   - `SessionRevoker.RevokeAllTx`.
   - `SubscriptionCanceller.CancelForDeletionTx` (cancel at period end, no auto-renew).
   - `enq.InsertTx(account.delete{user_id}, ScheduledAt=purge_after)` (consumer-side `Enqueuer`, backend/SPEC §5).
   - Audit.
4. Respond 202 `{purge_after}`.

**RestoreTx:**
- Called by `auth /auth/restore`. Only when `status='deleted' AND purge_after > now()`.
- Sets `status='active'` and clears the deletion fields. The scheduled job no-ops (it re-checks).

**Purge** (job):
1. Re-check `status='deleted' AND purge_after <= now()`. Otherwise no-op.
2. Run each registered `Purger`. Each is idempotent and batched.
3. Delete devices. Auth's purger deletes sessions and identities.
4. Tombstone the user row.
5. Audit `user.purged`.

**What is purged vs. kept:**

| Data | Action |
|------|--------|
| Conversations, messages, files and objects, images, agents, document chunks, devices, sessions, identities, notifications | **Purged** |
| `credit_ledger`, `payment_intents`, `invoices`, `usage_events`, `audit_logs` | **Kept** for accounting/legal, linked only to the pseudonymous tombstone ID |

**RequestExport → BuildExport:**
- Limited to 1 per 24 h (`conflict.state{reason:"export_recent"}`).
- The job streams a ZIP containing:
  - `profile.json`
  - one entry set per `ExportSource` (`conversations/*.md` + `.json`, `agents.json`, `files/…` within `USER_EXPORT_MAX_BYTES`, `ledger.csv`, `invoices.json`)
- It is written to private storage with a multipart upload and is **never fully held in memory**.
- A signed URL valid for 7 days goes out as `notification.Notification{Type: export_ready, Data{export_id}}`.

## 6. Transport
| Method | Path | Auth | RateClass | Idempotency | Timeout | Priority |
|--------|------|------|-----------|-------------|---------|----------|
| GET | `/v1/me` | AuthRequired | read | IdemNone | 0 | Normal |
| PATCH | `/v1/me` | AuthRequired | write | IdemNone | 0 | Normal |
| DELETE | `/v1/me` | AuthRequired | write | IdemPostgres | 0 | Normal |
| POST | `/v1/me/export` | AuthRequired | write | IdemRedis | 0 | Normal |
| PUT | `/v1/devices/current/push-token` | AuthRequired | write | IdemNone | 0 | Normal |

**DTOs:**
- `MeDTO{id, display_name, phone_masked, email_masked, locale, prefs, workspace_id, created_at, deletion:{requested_at, purge_after}|null}`
- `PatchMeDTO` uses pointer fields; only non-nil fields are applied.

## 7. Persistence
- `users`, `devices` (01 §5.2) plus these **additions** (migrations folder):
  - `users.prefs jsonb NOT NULL DEFAULT '{}'`
  - `users.deletion_requested_at timestamptz`
  - `users.purge_after timestamptz`
  - `users.phone_hmac bytea`
  - `devices.risk_tier text NOT NULL DEFAULT 'standard'`
- Indexes:
  - `users(purge_after) WHERE status='deleted'`
  - `users(phone_hmac)`
  - `devices(user_id) WHERE push_token IS NOT NULL`
  - unique `devices(push_token) WHERE push_token IS NOT NULL`
- `fillfactor=90` on `devices` (frequent `last_seen_at` HOT updates). `last_seen_at` is written at most once per 10 min per device; the in-process throttle is keyed by device ID.

## 8. Jobs
| Kind | Queue | Args | Retry | Idempotency |
|------|-------|------|-------|-------------|
| `account.export` | default | `{user_id, export_id}` | 3, backoff 5 min | One export per `export_id`. Re-run overwrites the object. |
| `account.delete` | default | `{user_id}` (scheduled at `purge_after`) | 10, backoff 30 min | Status re-check and idempotent purgers |

## 9. Concurrency & performance
- `GET /me` is one PK query plus a workspace lookup (cached in workspace). Budget p95 < 5 ms.
- Export runs in the `default` queue with **at most 2 concurrent exports per worker** (River per-kind limit). The zip writer streams with a 1 MB buffer pool.
- Purge deletes in batches (`DELETE … WHERE id IN (SELECT … LIMIT 1000)`) to avoid long locks.

## 10. Security & abuse
- PATCH uses an allowlist (API3). Responses mask identifiers.
- Deletion requires step-up (01 §4.1).
- The export link is signed, short-lived, and private, and is never sent in push content.
- `phone_hmac` on the tombstone supports BE-AB-01.
- Audit: `user.patch`, `user.delete_requested`, `user.restored`, `user.purged`, `user.export_requested`.

## 11. Config
| Key | Default |
|-----|---------|
| `USER_PURGE_WINDOW` | `720h` (30 d) |
| `USER_EXPORT_MAX_BYTES` | `2147483648` (2 GB; larger file originals are listed as links instead) |
| `USER_EXPORT_URL_TTL` | `168h` |
| `USER_EXPORT_MIN_INTERVAL` | `24h` |
| `USER_PHONE_HMAC_PEPPER_SECRET_REF` | — (same pepper family as auth, separate key) |

## 12. Observability
- **Metrics:**
  - `user_signup_total{method}`
  - `user_deletion_requested_total`, `user_deletion_restored_total`
  - `user_purge_seconds`, `user_purge_failures_total{purger}`
  - `user_export_seconds`, `user_export_bytes`
- **Spans:** `user.purge` with a child span per purger, `user.export` with a child span per source.

## 13. Tests & acceptance checklist
- [ ] `CreateTx` within an outer tx creates the user, workspace, and wallet. Rollback leaves nothing.
- [ ] PATCH with an unknown field → 400 `validation.failed`. `display_name` with a zero-width character → 400.
- [ ] Device upsert is idempotent for the same `(user_id, install_id)` and updates `risk_tier`.
- [ ] Push token moves to the new device when reused. Only one row holds it.
- [ ] DELETE without a step-up token → 401 `auth.step_up_required`. With a valid token → sessions revoked, job scheduled, `purge_after` = now + 30 d.
- [ ] Restore inside the window works. The job later no-ops.
- [ ] Purge with a fake purger that fails midway retries and completes. Kept tables still reference the tombstone ID.
- [ ] Export of 10k messages stays under 64 MB RSS. The zip validates and contains every registered source.
- [ ] A second export within 24 h → 409 `conflict.state`.

## Abuse hardening (from docs/specs/03-abuse-hardening.md)

- Export 1 per 24 h, bounded to ≤2 GB and ≤30 min; display_name ≤64 chars, NFC-normalized, no control chars; ≤20 renames/day. Canonical matrix row: 03 §3; bounds: 03 §7.

