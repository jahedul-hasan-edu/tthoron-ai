# subscription — Implementation Spec

> Folder: `backend/internal/modules/subscription/` · Parent: 01 §4.12; 00 §5, §7 · Backlog: BE-115 · Status: Draft v0.1

## 1. Purpose & boundaries

**Owns:**
- The subscription lifecycle per workspace and prepaid periods.
- Upgrade, downgrade, cancel, and resume, including proration quotes.
- Renewal charging (for gateways with recurring support), reminders, grace, and expiry.
- Plan-credit grants at period start and the **free daily allowance**.

**Implements:**
- `payment.Fulfiller`, `payment.Quoter`, and `payment.Reverser` for purpose `subscription`.
- `credit.AllowanceProvider`.

**Does NOT own:** plan definitions and prices (catalog), money movement (payment), credit arithmetic (credit), or entitlement computation (entitlement reads `Current`).

**Bronze tier:** Bronze has **no row**. `Current()` synthesizes `{plan: "bronze", status: "active"}` when no `active|past_due` row exists.

## 2. Files to create

```
subscription/
├── module.go
├── domain/
│   ├── entities.go        # Subscription, Period, Change, View, Quote snapshot kinds
│   ├── statemachine.go    # transitions (pure)
│   ├── proration.go       # pure proration math (money + credits)
│   ├── ports.go           # Repository, RecurringCharger (→ payment), Notifier, Invalidator use
│   └── errors.go
├── app/
│   ├── service.go         # Current, Change, Cancel, Resume, EnsureDailyAllowance (Ensure)
│   ├── fulfiller.go       # payment.Fulfiller/Quoter/Reverser for "subscription"
│   ├── allowance.go       # credit.AllowanceProvider
│   └── rollover.go        # period rollover (job + lazy)
├── infra/ (repo_gorm.go, models_gorm.go, jobs.go, metrics.go)
└── transport/ (handler.go, dto.go, routes.go)
```

## 3. Domain model

```go
type Status string // active | past_due | expired
type Subscription struct{ ID, WorkspaceID uuid.UUID; PlanID string; Status Status
    CurrentPeriodStart, CurrentPeriodEnd time.Time; CancelAtPeriodEnd bool; ScheduledPlanID *string
    GraceUntil *time.Time; Gateway string; AgreementRef []byte /* envelope-encrypted */; RenewalAttempts int; Version int }
type Period struct{ ID, SubscriptionID uuid.UUID; PlanID string; StartsAt, EndsAt time.Time
    Status string /* scheduled | active | completed */; IntentID uuid.UUID; GrantKey string }
type View struct{ PlanID string; Status Status; PeriodStart, PeriodEnd *time.Time; CancelAtPeriodEnd bool
    ScheduledPlanID *string; GraceUntil *time.Time; Renewal string /* auto | manual | none */; Gateway string }
```

**State transitions:**

| From | Event | To | Side effects (all in one tx) |
|------|-------|----|------------------------------|
| none / `expired` | `FulfilTx(sub_new)` | `active` | Period `[paid_at, paid_at+30d)` active. Plan grant. `GraceUntil=nil`. |
| `active` | `FulfilTx(sub_renew)` before period end | `active` | Insert **scheduled** period `[current_end, +30d)`. **No grant yet.** |
| `active` | period end reached, scheduled period exists | `active` | Rollover: activate the period, plan grant expiring at the new end, `ScheduledPlanID` applied |
| `active` | period end reached, none scheduled, `!CancelAtPeriodEnd` | `past_due` | `GraceUntil = end + 3d`. Plan credits expire naturally with their grant; top-ups remain. The tier is kept during grace. |
| `active` | period end reached, `CancelAtPeriodEnd` | `expired` | downgrade to Bronze |
| `past_due` | `FulfilTx(sub_new / sub_renew)` | `active` | New period starts **now**, not backdated. Plan grant. |
| `past_due` | `GraceUntil` passed | `expired` | Bronze entitlements |
| `active` | Cancel | `active` (`CancelAtPeriodEnd=true`) | Cancel the gateway agreement (after commit) |
| `active` (cancelling) | Resume | `active` (`CancelAtPeriodEnd=false`) | — |
| `active` | `FulfilTx(sub_upgrade)` | `active` (plan changes immediately) | Proration grant (`plan` source, expires at current end) |
| `active` | Downgrade request | `active` (`ScheduledPlanID` set) | The next renewal quote and charge use the scheduled plan |

Every change writes `subscription_changes` (audit) and **publishes entitlement invalidation after commit**: `Invalidator.Publish(ctx, "entitlement", "ws:"+workspaceID)` (topic and key format owned by the entitlement SPEC).

**Proration** (`proration.go`, pure, integer math):

```
f_ppm         = clamp( (period_end − now) × 1_000_000 / (period_end − period_start), 0, 1_000_000 )   // seconds
charge_poisha = ceil( (price_new − price_old) × f_ppm / 1_000_000 )
grant_mc      = floor( (credits_new − credits_old) × f_ppm / 1_000_000 )
if charge_poisha < SUB_MIN_PRORATION_POISHA → waive the charge (upgrade free), still grant grant_mc
```

The snapshot freezes `{from_plan, to_plan, f_ppm, period_end, price versions}`. At fulfilment:
- If `period_end` no longer matches (the quote straddled a rollover), the platform **honors the snapshot** (grants `grant_mc` expiring at the current period end) and logs `subscription_stale_quote_total`.
- Money received is never rejected.

## 4. Ports & contracts

**Canonical:**

```go
func (s *Service) Current(ctx context.Context, workspaceID uuid.UUID) (View, error)
```

`Current` performs a **lazy rollover** if `now ≥ CurrentPeriodEnd` and a scheduled period exists. The rollover is idempotent.

**Implements:**
- `payment.Fulfiller{Purpose()="subscription"}`.
- `payment.Quoter`. `refID` takes the forms `sub_new:<plan>`, `sub_renew:<plan>`, `sub_upgrade:<plan>`.
- `payment.Reverser`. It reverses unused plan credits of the paid period (via `credit.ReverseGrantTx`). With `mode=all_remaining` (chargeback) it also expires the subscription.
- `credit.AllowanceProvider`: `Ensure(ctx, p principal.Principal, workspaceID uuid.UUID) error`.

**Consumes** (consumer-side interfaces, wired in `internal/app`):

```go
type RecurringCharger interface{ ChargeRecurring(ctx context.Context, r payment.ChargeRequest) (payment.Intent, error) }
type AgreementCanceller interface{ CancelAgreement(ctx context.Context, gateway string, agreementRef []byte) error }
type Granter interface{ GrantTx(ctx context.Context, g credit.GrantRequest) error }   // credit.Service
type PlanSource interface{ Plan(ctx context.Context, id string) (catalog.Plan, error) } // catalog.Service
// plus notification.EnqueueTx, redis Invalidator, Enqueuer (InsertTx/Insert — methods of *queue.Client)
```

**Additions:**

```go
func (s *Service) Change(ctx context.Context, p principal.Principal, planID string) (ChangeResult, error) // {Action: pay|scheduled|noop; Quote *Quote}
func (s *Service) Cancel(ctx context.Context, p principal.Principal) (View, error)
func (s *Service) Resume(ctx context.Context, p principal.Principal) (View, error)
```

## 5. Use-cases

**FulfilTx(intent):**
1. Read `intent.Snapshot`.
2. `SELECT … FROM subscriptions WHERE workspace_id=$ws AND status IN ('active','past_due') FOR UPDATE`.
3. Apply the transition from §3.
4. For plan grants:
   ```go
   credit.GrantTx(GrantRequest{
       Source:         plan,
       AmountMC:       snapshot.CreditsMC,
       ExpiresAt:      period.EndsAt,
       RefID:          intent.ID,
       IdempotencyKey: "plan:" + sub.ID + ":" + period.StartsAt.Unix(),
   })
   ```
   Upgrades use the key `"upgrade:" + intent.ID`.
5. Insert `subscription_changes`.

Renewal paid during grace starts a new period now.

**Change(plan)** (`POST /billing/subscription/change`):

| Situation | Result |
|-----------|--------|
| Same plan | `noop` |
| Higher price | `pay` with a quote: `ref_id = sub_upgrade:<plan>`. Bronze → Silver/Gold is `sub_new:<plan>`. |
| Lower price | Set `ScheduledPlanID` and return `scheduled` |
| Lower to Bronze | `CancelAtPeriodEnd = true` |

The app then calls `POST /v1/payments/intents {purpose: subscription, ref_id, gateway}`.

**Cancel:**
1. Tx: `CancelAtPeriodEnd = true`. Change row.
2. After commit: if `AgreementRef` is set, run `AgreementCanceller` (best-effort, retried by job). The UI shows one-tap cancel with no dark patterns (00 §7).

**Resume:** clears `CancelAtPeriodEnd` when the period has not ended. It does **not** recreate the agreement. The user goes back to manual renewal unless re-authorized.

**Ensure (daily allowance)** runs before `credit.Reserve` locks the wallet:
1. **Fast path:** Redis `GET allow:<ws>:<yyyymmdd>` hit → return nil.
2. **Eligibility:** `Current(ws).PlanID == "bronze"`, `p.RiskTier != "limited"`, and the user's phone is verified (BE-AB-01). If ineligible, set the Redis key with value `0` (so the check doesn't repeat) and return nil.
3. Run `txm.WithTx(ctx /* detached */, credit.GrantTx(…))` with:
   ```go
   GrantRequest{
       Source:         daily,
       AmountMC:       plan.Entitlements.DailyCreditsMC,
       ExpiresAt:      next 00:00 Asia/Dhaka,
       IdempotencyKey: "daily:" + ws + ":" + date,
   }
   ```
4. `SET allow:<ws>:<date> 1 EXAT <midnight>`.

Redis down → skip the fast path. The DB grant is idempotent, so correctness holds.

**Lazy rollover:** `Current()` and the hourly job both call `rolloverTx(sub)`:
- `UPDATE subscription_periods SET status='active' WHERE id=$next AND status='scheduled'`. 0 rows means another caller already did it.
- Then grant and update the subscription period fields.

## 6. Transport

| Method | Path | Auth | RateClass | Idempotency | Timeout | Priority |
|--------|------|------|-----------|-------------|---------|----------|
| GET | `/v1/billing/subscription` | AuthRequired | read | IdemNone | 2 s | Normal |
| POST | `/v1/billing/subscription/change` | AuthRequired | pay | IdemPostgres | 5 s | Critical |
| POST | `/v1/billing/subscription/cancel` | AuthRequired | pay | IdemPostgres | 5 s | Critical |
| POST | `/v1/billing/subscription/resume` | AuthRequired | pay | IdemPostgres | 5 s | Critical |

```jsonc
// GET → {"plan_id":"gold","status":"active","period_start":"…","period_end":"…","cancel_at_period_end":false,
//        "scheduled_plan_id":null,"grace_until":null,"renewal":"manual","gateway":"bkash"}
// POST change {"plan_id":"gold"} → {"action":"pay","quote":{"ref_id":"sub_upgrade:pro","amount_poisha":66700,
//        "vat_poisha":8700,"credits_mc":8250000,"period_end":"…"}}
```

Team workspaces (Phase 3): mutating routes require the workspace role `owner|admin`. Otherwise 404.

## 7. Persistence

**Tables owned:** `subscriptions` (01 §5.2) plus these additions:

```sql
ALTER TABLE app.subscriptions ADD COLUMN grace_until timestamptz, ADD COLUMN scheduled_plan_id text,
  ADD COLUMN renewal_attempts int NOT NULL DEFAULT 0, ADD COLUMN version int NOT NULL DEFAULT 0,
  -- baseline DDL declares agreement_ref as bytea (envelope-encrypted), not text as abridged in 01 §5.2
  ADD CONSTRAINT subscriptions_status_chk CHECK (status IN ('active','past_due','expired'));
CREATE UNIQUE INDEX subscriptions_one_live ON app.subscriptions (workspace_id) WHERE status IN ('active','past_due');
CREATE INDEX ON app.subscriptions (status, current_period_end);
CREATE TABLE app.subscription_periods (id uuid PRIMARY KEY, subscription_id uuid NOT NULL, plan_id text NOT NULL,
  starts_at timestamptz NOT NULL, ends_at timestamptz NOT NULL, status text NOT NULL CHECK (status IN ('scheduled','active','completed')),
  intent_id uuid NOT NULL UNIQUE, created_at timestamptz NOT NULL);
CREATE INDEX ON app.subscription_periods (subscription_id, starts_at);
CREATE TABLE app.subscription_changes (id uuid PRIMARY KEY, subscription_id uuid, workspace_id uuid NOT NULL, kind text NOT NULL,
  from_plan text, to_plan text, intent_id uuid, actor_id uuid, meta jsonb, created_at timestamptz NOT NULL);
CREATE TABLE app.subscription_reminders (subscription_id uuid, period_end timestamptz, stage text, sent_at timestamptz,
  PRIMARY KEY (subscription_id, period_end, stage));
```

Lock order: subscription row → (credit: wallet → grants → ledger). Network calls (agreement charge or cancel, Redis) happen **outside** transactions.

## 8. Jobs

All jobs run on the hourly scan, except where noted. Each is idempotent.

| Kind | Behavior |
|------|----------|
| `subscription.renew` | **(a) Charge.** Select `active AND NOT cancel_at_period_end AND agreement_ref IS NOT NULL AND current_period_end <= now()+'24h' AND no scheduled period`. Call `RecurringCharger.ChargeRecurring(key "renew:<sub>:<period_end>")`. The payment path fulfils a `sub_renew`. On failure: `renewal_attempts++`, retried next hour, at most 3 times, then fall back to reminders. **(b) Roll over** subscriptions with `current_period_end <= now()` (same `rolloverTx` as the lazy path), or move them to `past_due` / `expired` per §3. |
| `subscription.remind` | Manual renewals at T-3d, T-1d, and T0. `INSERT … subscription_reminders ON CONFLICT DO NOTHING`. Only if a row was inserted: `notification.EnqueueTx(renewal_reminder)`. Respects quiet hours (notification module). |
| `subscription.expire` | `past_due AND grace_until < now()` → `expired`. Change row. Invalidate entitlements. |

## 9. Concurrency & performance

- `Current()` is on the entitlement path but is cached by entitlement (60 s plus invalidation). It is a single indexed lookup on `subscriptions_one_live`.
- `Ensure` adds **0 DB queries** on the fast path (one Redis GET, which can be merged into the guard pipeline later). It adds one short tx per workspace per day.
- Rollover races between the lazy path, the job, and a fulfilment are resolved by the conditional `scheduled → active` update and the unique grant key.

## 10. Security & abuse

- **BE-AB-01:** the daily allowance requires a verified phone and non-`limited` risk. One grant per workspace per Asia/Dhaka date, enforced by the idempotency key.
- Quotes are server-computed and frozen in the payment snapshot, so a client can't influence price or credits.
- `AgreementRef` is envelope-encrypted, never logged, and never returned by the API.
- Cancel and resume are idempotent and step-up-free (low risk). Chargeback reversal expires the subscription immediately.

## 11. Config

| Key | Default |
|-----|---------|
| `SUB_PERIOD_DAYS` | `30` |
| `SUB_GRACE_DAYS` | `3` |
| `SUB_RENEW_LEAD` | `24h` |
| `SUB_RENEW_MAX_ATTEMPTS` | `3` |
| `SUB_REMIND_STAGES` | `-72h,-24h,0h` |
| `SUB_MIN_PRORATION_POISHA` | `1000` (৳10) |
| `SUB_DAILY_TZ` | `Asia/Dhaka` |

## 12. Observability

| Type | Name |
|------|------|
| Gauge | `subscription_active_total{plan}` |
| Counter | `subscription_transitions_total{from,to}`, `subscription_renew_charge_total{result}`, `subscription_reminders_sent_total{stage}`, `subscription_stale_quote_total`, `daily_allowance_granted_total`, `daily_allowance_skipped_total{reason}` |
| Histogram | `subscription_rollover_lag_seconds` (period end → rollover) |

Spans: `subscription.fulfil`, `subscription.rollover`, `subscription.ensure_allowance`.

## 13. Tests & acceptance checklist

- [ ] State machine table test: every row in §3, and illegal transitions are rejected.
- [ ] Proration: start, middle, and last-second cases; waiver under the minimum; integer math has no float.
- [ ] Renew paid early creates a scheduled period. Rollover at the end grants **once**: lazy path + job + concurrent `Current()` calls give a single grant.
- [ ] `past_due` → payment → new period starts now. Grace elapsed → `expired`, and entitlements become Bronze within 2 s (invalidation).
- [ ] Downgrade scheduled: the next quote and renewal use the lower plan, and the current period is unaffected.
- [ ] Cancel then resume within the period restores renewal. Cancel calls the agreement cancel after commit.
- [ ] Stale upgrade quote across a rollover is honored and logged.
- [ ] Daily allowance: one grant per day per workspace under 50 concurrent first requests. Not granted for a `limited` risk tier or a paid plan. Expires at 00:00 Asia/Dhaka. Works with Redis down.
- [ ] Reminders are sent once per stage and respect quiet hours.
- [ ] Chargeback reverser expires the subscription and reverses the remaining plan credits.

## Abuse hardening (from docs/specs/03-abuse-hardening.md)

- ≤3 plan changes per period; credits granted by an upgrade are reversed on refund. Canonical matrix row: 03 §3; bounds: 03 §7.

