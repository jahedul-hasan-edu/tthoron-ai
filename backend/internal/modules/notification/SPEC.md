# notification — Implementation Spec
> Folder: `backend/internal/modules/notification/` · Parent: 01 §4.18, §11.2 (FCM row), 02 §20 · Backlog: BE-207 (push), BE-101 (security alerts, Phase 1) · Status: Draft v0.1

## 1. Purpose & boundaries
**Owns:**
- Notification types and their delivery policy: criticality, quiet hours, dedupe, and daily caps.
- `EnqueueTx` (a transactional outbox to the `notify.push` job).
- The FCM send worker and dead-token pruning.
- The in-app inbox table `notifications` (addition), which is the fallback when push fails or is disabled.
- Inbox read endpoints (addition, Phase 2).

**Does NOT own:**
- Device push tokens (`user`, via ports).
- The FCM HTTP v1 transport (`platform/messaging/push`).
- Deciding **when** an event happens. Producers (auth, payment, image, document, credit, subscription, user) call `EnqueueTx`.

## 2. Files to create
```
notification/
├── module.go
├── domain/
│   ├── entities.go   # Notification, Type, Criticality, Delivery status, LocKeys
│   ├── policy.go     # per-type policy table, quiet-hours math (Asia/Dhaka), caps
│   ├── ports.go      # InboxRepo, TargetSource, TokenPruner, PushSender
│   └── errors.go
├── app/
│   ├── service.go        # EnqueueTx (canonical), Inbox, MarkRead
│   └── usecase_deliver.go# notify.push job body
├── infra/ models_gorm.go · repo_gorm.go · jobs.go · metrics.go
└── transport/ dto.go · handler.go · routes.go   (Phase 2 inbox routes)
```

## 3. Domain model
```go
type Type string
const (
    JobDone         Type = "job_done"          // image or document ready
    PaymentResult   Type = "payment_result"
    LowCredits      Type = "low_credits"
    RenewalReminder Type = "renewal_reminder"
    SecurityAlert   Type = "security_alert"    // new_device | refresh_reuse | session_revoked_all
    ExportReady     Type = "export_ready"      // ADDITION (01 §4.2 export link)
)
type Notification struct {
    ID uuid.UUID; UserID uuid.UUID; WorkspaceID *uuid.UUID; Type Type
    Data map[string]string   // IDs and enums ONLY (e.g. image_id, intent_id, status, kind) — never content
    DedupeKey string          // optional; e.g. "low_credits:{ws}:{yyyy-mm-dd}", "renewal:{sub}:{stage}"
    CreatedAt time.Time
}
```

**Policy table** (`policy.go`):

| Type | Critical (ignores quiet hours) | Android channel | Daily cap counts? | Loc keys (title / body) | Deep link |
|------|:-:|----------|:-:|----------|-----------|
| `security_alert` | ✓ | `security` | no | `notif_security_title` / `notif_security_{kind}_body` | `/settings/security` |
| `payment_result` | ✓ | `billing` | no | `notif_payment_title` / `notif_payment_{status}_body` | `/wallet` |
| `job_done` | ✓ (user is waiting) | `jobs` | no | `notif_job_title` / `notif_job_{kind}_body` | `/t/{conversation_id}` or `/images/{image_id}` |
| `export_ready` | ✓ | `jobs` | no | `notif_export_title` / `notif_export_body` | `/settings/privacy` |
| `low_credits` | – | `billing` | yes | `notif_low_credits_title` / `notif_low_credits_body` (arg: percent) | `/wallet` |
| `renewal_reminder` | – | `billing` | yes | `notif_renewal_title` / `notif_renewal_{stage}_body` (arg: days) | `/plans` |

- **Quiet hours:** 23:00–08:00 Asia/Dhaka for non-critical types. Delivery is rescheduled to the next 08:00 plus random jitter of 0–20 min.
- **Daily cap:** ≤ `NOTIF_DAILY_CAP_NONCRITICAL` (default 3) non-critical pushes per user per Dhaka day. Notifications over the cap go to the inbox only.
- **Dedupe:** a non-empty `DedupeKey` is unique within 48 h. The duplicate becomes a no-op.

## 4. Ports & contracts
```go
// Facade (backend/SPEC §5 canonical + additions)
func (s *Service) EnqueueTx(ctx context.Context, n Notification) error                         // canonical; inside db.WithTx
func (s *Service) Inbox(ctx context.Context, p principal.Principal, cursor string, limit int) ([]Notification, string, error) // Phase 2
func (s *Service) MarkRead(ctx context.Context, p principal.Principal, ids []uuid.UUID, all bool) error                      // Phase 2

// Consumer ports (adapters in internal/app over user.Service; primitives only)
type TargetSource interface{ Targets(ctx context.Context, userID uuid.UUID) ([]Target, error) } // user.Service.PushTokens
type Target struct{ DeviceID uuid.UUID; Token, Locale string }
type TokenPruner interface{ ClearPushToken(ctx context.Context, deviceID uuid.UUID) error }   // user.Service.ClearPushToken
type PushSender interface{ Send(ctx context.Context, m PushMessage) (PushResult, error) }        // platform/messaging/push (FCM HTTP v1)
type PushMessage struct{ Token, Channel, CollapseKey, TitleLocKey, BodyLocKey string; BodyLocArgs []string; Data map[string]string; TTL time.Duration; HighPriority bool }
type PushResult struct{ Unregistered bool; Retryable bool }
```

## 5. Use-cases
**EnqueueTx(n)** (the caller's tx):
1. Validate:
   - `Type` is known.
   - `Data` keys match `^[a-z_]{1,32}$`, values ≤ 128 chars, ≤ 10 entries.
   - A **content guard** rejects any value longer than 128 chars or matching the free-text heuristics (spaces > 3). This blocks accidental prompt leakage.
2. `INSERT notifications … ON CONFLICT (dedupe_key) WHERE dedupe_key IS NOT NULL AND created_at > now()-'48h' DO NOTHING`.
   - Implemented as a unique partial index on `dedupe_key` plus a 48 h prune job, because a partial index can't contain `now()`.
3. If inserted, `enq.InsertTx(NotifyPushArgs{NotificationID}, &InsertOpts{ScheduledAt: policy.DeliverAt(type, now)})`.

**Deliver** (`notify.push` job):
1. Load the notification. If it is already `delivered` or `inbox_only`, no-op (idempotent).
2. Non-critical: `INCR notif:cap:{user}:{yyyymmdd}` (TTL 36 h). Over the cap → `status=inbox_only`, done.
3. `TargetSource.Targets`. None → `inbox_only`.
4. For each target (≤ 5 devices), build the `PushMessage`:
   - Android `notification` with `title_loc_key`/`body_loc_key`/`body_loc_args`. Strings come from the **app's** `strings.xml` (en/bn), so the server never renders localized text and never sends content.
   - `data` = `{type, notification_id, …Data, deep_link}`.
   - `collapse_key` = type + main ID.
   - TTL: 24 h for critical, 6 h otherwise.
5. Results:
   - `Unregistered` → `TokenPruner.ClearPushToken`.
   - `Retryable` (429/5xx) → job retry with backoff (max 5).
6. Mark `delivered` if at least one device succeeded, else `failed`. The inbox row stays visible either way.

**Inbox (Phase 2):** keyset list of the last 90 days. `MarkRead` takes ids or `all=true`.

## 6. Transport
Phase 1 has no routes. **Phase 2 additions** to 01 §6.2:

| Method | Path | Auth | RateClass | Idempotency |
|--------|------|------|-----------|-------------|
| GET | `/v1/notifications?cursor&limit` | AuthRequired | read | IdemNone |
| POST | `/v1/notifications/read` | AuthRequired | write | IdemNone |

`NotificationDTO{id, type, data, created_at, read_at}`. The app renders text from `type` plus its own localized strings.

## 7. Persistence
**Addition:**
```sql
CREATE TABLE app.notifications (id uuid PRIMARY KEY, user_id uuid NOT NULL, workspace_id uuid, type text NOT NULL,
  data jsonb NOT NULL DEFAULT '{}', dedupe_key text, status text NOT NULL DEFAULT 'queued'
  CHECK (status IN ('queued','delivered','inbox_only','failed')), created_at timestamptz NOT NULL, read_at timestamptz, delivered_at timestamptz);
CREATE INDEX ON app.notifications (user_id, id DESC);
CREATE UNIQUE INDEX ON app.notifications (dedupe_key) WHERE dedupe_key IS NOT NULL;
```

Rows are written **only** through `EnqueueTx`, inside the producer's tx. The delivery status update is a single-row UPDATE outside any long tx.

## 8. Jobs
| Kind | Queue | Schedule | Retry | Idempotency |
|------|-------|----------|-------|-------------|
| `notify.push` | default | On demand; `ScheduledAt` for quiet hours | 5, exponential (30 s → 15 min) | Status check before send. `collapse_key` limits duplicate display. |
| `notifications.prune` *(addition)* | maintenance | Daily | — | Delete rows older than 90 d. Clear `dedupe_key` on rows older than 48 h. |

## 9. Concurrency & performance
- `EnqueueTx` adds 2 inserts to the producer's tx (< 1 ms) and makes no network calls.
- FCM sends run in River `default` workers. Each delivery sends to ≤ 5 devices **sequentially**, with an 8 s timeout per send (01 §11.2: FCM 10 s).
- A **global FCM limiter** of `NOTIF_FCM_RPS` uses the in-process token bucket, shared across workers.
- No fan-out to all users. Broadcast and marketing pushes are out of scope.

## 10. Security & abuse
- **IDs only** in payloads, enforced by the content guard. FCM payloads pass through Google; prompt or response content must never be included (02 §20).
- Deep links use only verified App Link paths. The app validates them again (APP-SEC-09).
- Caps and dedupe prevent notification spam (e.g., repeated low-credit triggers).
- Security alerts bypass caps and quiet hours by design.

## 11. Config
| Key | Default |
|-----|---------|
| `NOTIF_QUIET_START` / `NOTIF_QUIET_END` / `NOTIF_TZ` | `23:00` / `08:00` / `Asia/Dhaka` |
| `NOTIF_DAILY_CAP_NONCRITICAL` | `3` |
| `NOTIF_FCM_RPS` | `200` |
| `NOTIF_INBOX_RETENTION` | `2160h` (90 d) |
| `NOTIF_MAX_DEVICES_PER_USER` | `5` |

## 12. Observability
- **Metrics:**
  - `notif_enqueued_total{type}`
  - `notif_delivered_total{type,result=delivered|inbox_only|failed}`
  - `notif_push_seconds`
  - `notif_tokens_pruned_total`
  - `notif_quiet_deferred_total{type}`
  - `notif_cap_suppressed_total{type}`
- Span `notification.deliver`, with `type` and device count (no IDs).

## 13. Tests & acceptance checklist
- [ ] `EnqueueTx` outside a tx → error. Inside, it rolls back with the producer's tx (no job, no row).
- [ ] Content guard rejects `Data{"text": "a long prompt …"}`.
- [ ] Same `DedupeKey` twice within 48 h → one row, one job.
- [ ] `low_credits` enqueued at 23:30 Dhaka → scheduled ≥ 08:00 next day. `security_alert` at 23:30 → immediate.
- [ ] 4th non-critical in a Dhaka day → `inbox_only` and no FCM call.
- [ ] FCM `UNREGISTERED` → device token cleared. FCM 503 → retried with backoff, then delivered.
- [ ] Payload contains loc keys and IDs only (snapshot test of the FCM JSON), with `collapse_key` set.
- [ ] *(Phase 2)* Inbox keyset pagination and `MarkRead(all)` scoped to the principal; a foreign ID is ignored.
