# credit — Implementation Spec

> Folder: `backend/internal/modules/credit/` · Parent: 01 §4.14, §5.5, §8.4; 00 §6 · Backlog: BE-113, BE-302 · Status: Draft v0.1

## 1. Purpose & boundaries

**Owns:** credit wallets (one per workspace), grants (credit buckets with expiry), holds (reserve → capture/release), the append-only ledger, and the wallet and ledger read APIs. It also implements `payment.Fulfiller` for purpose `topup`.

**Does NOT own:**
- Prices and rates (catalog). Callers pass `PriceID` and computed amounts.
- When a hold is needed and for how much (generation, image, document).
- Plan grants and the daily allowance policy (subscription calls `GrantTx` and implements `AllowanceProvider`).
- Money and refunds to gateways (payment).

**Prime directive:** a wallet never goes negative, and every movement of credits is a ledger entry with a unique idempotency key.

## 2. Files to create

```
credit/
├── module.go                   # New(Deps) *Module; Register(*httpx.Router); Jobs() []queue.JobDef
├── domain/
│   ├── entities.go             # Wallet, Grant, Hold, LedgerEntry, WalletView, Bucket
│   ├── requests.go             # ReserveRequest, SettleRequest, Settlement, GrantRequest, ReverseRequest, AdjustRequest
│   ├── ports.go                # Repository, AllowanceProvider (implemented by subscription)
│   ├── errors.go               # ErrInsufficientCredits → apperr credits.insufficient
│   └── policy.go               # SourceRank, consumption ordering, pure split algorithm (no I/O)
├── app/
│   ├── service.go              # facade: Reserve, SettleTx, Release, GrantTx, Wallet (+ additions §4)
│   ├── usecase_reserve.go
│   ├── usecase_settle.go
│   ├── usecase_grant.go        # GrantTx, ReverseGrantTx, AdjustTx
│   ├── fulfiller_topup.go      # payment.Fulfiller + payment.Quoter + payment.Reverser for "topup"
│   └── usecase_query.go        # Wallet, Ledger (read models)
├── infra/
│   ├── models_gorm.go          # GORM structs ↔ domain mapping
│   ├── repo_gorm.go            # all SQL via db.Conn(ctx, r.db).Raw/Exec (explicit SQL; documented exception)
│   ├── queries/*.sql           # reserve.sql, settle.sql, release.sql, grant.sql, sweep.sql, expire.sql, reconcile.sql
│   ├── jobs.go                 # holds.sweep, credits.expire, ledger.reconcile workers
│   └── metrics.go
└── transport/
    ├── handler.go              # GET /credits/wallet, GET /credits/ledger
    ├── dto.go
    └── routes.go
```

## 3. Domain model

```go
type GrantSource string // daily | plan | promo | referral | adjust | refund | topup
type HoldStatus  string // active | captured | released | expired
type LedgerKind  string // grant | debit | expire | reversal | adjust   (releases move held only → no ledger row)

type Wallet struct{ ID, WorkspaceID uuid.UUID; BalanceMC, HeldMC credits.MC; UpdatedAt time.Time }
type Grant  struct{ ID, WalletID uuid.UUID; Source GrantSource; AmountMC, RemainingMC credits.MC
                    ExpiresAt *time.Time; RefID string; IdempotencyKey string; CreatedAt time.Time }
type Hold   struct{ ID, WalletID, GenerationID, PriceID uuid.UUID; AmountMC, CapturedMC credits.MC
                    Status HoldStatus; ExpiresAt time.Time; SettledAt *time.Time }
type LedgerEntry struct{ ID, WalletID uuid.UUID; Kind LedgerKind; AmountMC /*signed*/, BalanceAfterMC credits.MC
                    RefType string; RefID uuid.UUID; IdempotencyKey string; ActorID *uuid.UUID; Meta json.RawMessage; CreatedAt time.Time }

type ReserveRequest struct{ WorkspaceID, GenerationID, PriceID uuid.UUID; FullMC, MinMC credits.MC; TTL time.Duration
                            Actor *principal.Principal /* ADDED: enables daily allowance; nil = skip */ }
type SettleRequest  struct{ HoldID, GenerationID uuid.UUID; ActualMC credits.MC; RefType string /* generation|image|document */ }
type Settlement     struct{ CapturedMC, AbsorbedMC, ReleasedMC credits.MC; BalanceAfterMC credits.MC; LedgerID uuid.UUID; AlreadySettled bool }
type GrantRequest   struct{ WorkspaceID uuid.UUID; Source GrantSource; AmountMC credits.MC; ExpiresAt *time.Time
                            RefID string; IdempotencyKey string; ActorID *uuid.UUID }
type WalletView     struct{ BalanceMC, HeldMC, AvailableMC credits.MC; Buckets []Bucket; NextExpiry *time.Time; LowCredits bool; AsOf time.Time }
type Bucket         struct{ Source GrantSource; RemainingMC credits.MC; ExpiresAt *time.Time }
```

**Invariants.** DB `CHECK` constraints enforce some of them; nightly reconciliation verifies all of them.

1. `balance_mc ≥ 0`. `0 ≤ held_mc ≤ balance_mc`.
2. `balance_mc = Σ ledger.amount_mc` for the wallet.
3. `balance_mc = Σ grants.remaining_mc`. Expired grants are zeroed by `credits.expire`.
4. `held_mc = Σ holds.amount_mc WHERE status='active'`.
5. Every ledger row has a unique `idempotency_key`. Ledger rows are never updated or deleted.
6. Callers **never** pass credit amounts that came from a client. Amounts come from catalog prices and provider usage.

**Spendable vs. balance.** Holds are created against **spendable** credits:

```
spendable = Σ remaining_mc FROM grants WHERE expires_at IS NULL OR expires_at > now()
available = spendable − held
```

Grants that have expired but not yet been swept can still be **consumed by settlements of holds created before they expired**. They can never back a new hold.

**Consumption order** (`policy.go`, 00 §6.4). Sort by `(source_rank, expires_at NULLS LAST, created_at, id)`:

| `source_rank` | Sources |
|---------------|---------|
| 0 | `daily` |
| 1 | `plan` |
| 2 | `promo`, `referral`, `adjust`, `refund` |
| 3 | `topup` |

```go
// Pure, unit-tested; returns per-grant takes; never exceeds Σ remaining.
func Split(grants []Grant /* pre-sorted */, amount credits.MC) (takes []Take, uncovered credits.MC)
```

## 4. Ports & contracts

**Canonical** (backend README §5, unchanged):

```go
func (s *Service) Reserve(ctx context.Context, r ReserveRequest) (Hold, error)       // joins ambient tx if present, else own tx
func (s *Service) SettleTx(ctx context.Context, r SettleRequest) (Settlement, error) // MUST run inside db.WithTx
func (s *Service) Release(ctx context.Context, holdID uuid.UUID, reason string) error // joins ambient tx if present
func (s *Service) GrantTx(ctx context.Context, g GrantRequest) error                 // MUST run inside db.WithTx
func (s *Service) Wallet(ctx context.Context, workspaceID uuid.UUID) (WalletView, error)
```

**Additions:**

```go
func (s *Service) EnsureWalletTx(ctx context.Context, workspaceID uuid.UUID) (uuid.UUID, error)            // workspace bootstrap
func (s *Service) ReverseGrantTx(ctx context.Context, r ReverseRequest) (reversed, granted credits.MC, err error) // refunds/chargebacks
func (s *Service) AdjustTx(ctx context.Context, r AdjustRequest) error                                     // admin (dual control in admin module)
func (s *Service) Ledger(ctx context.Context, workspaceID uuid.UUID, cur cursor.Cursor, limit int) ([]LedgerEntry, cursor.Cursor, error)

// domain/ports.go — consumed, implemented by subscription/app, wired in internal/app
type AllowanceProvider interface{ Ensure(ctx context.Context, p principal.Principal, workspaceID uuid.UUID) error }
```

**Implements** (`fulfiller_topup.go`):
- `payment.Fulfiller` with `Purpose() == "topup"`.
- `payment.Quoter`, which turns a top-up product into a price snapshot.
- `payment.Reverser`, for refunds of unused top-up credits.

All three read the frozen `intent.Snapshot`, never the live catalog.

## 5. Use-cases

**Reserve** (hot path, budget ≤ 2 ms p95). Steps:
1. If `r.Actor != nil`, call `allowance.Ensure(db.Detached(ctx), *r.Actor, r.WorkspaceID)`. This runs in its **own** short tx before any wallet lock, so a rollback of the caller's tx can't lose the daily grant.
2. Run `reserve.sql` (§7) through `db.Conn(ctx)`, joining the ambient tx#1 of generation if present.
3. `amount = min(available, FullMC)`.
4. If `amount < MinMC`, return `apperr credits.insufficient{required_mc: FullMC, available_mc: available}`.
5. The insert is idempotent on `generation_id`. If a hold already exists for the generation, return it unchanged.

Output: a `Hold` whose `AmountMC` may be less than `FullMC`. The caller fits `max_output_tokens` to it.

**SettleTx.** Called inside the orchestrator's `WithTx`, alongside `chat.FinalizeTx` and `usage.RecordTx`. Steps:
1. Lock the wallet, then the wallet's grants (lock order §7).
2. Transition the hold with a conditional update. If no row is affected, the hold was already captured or released: return `Settlement{AlreadySettled:true}` from the existing ledger row (key `settle:<generation_id>`).
3. `cap = min(ActualMC, hold.AmountMC)`. **Overage beyond the hold is absorbed** (`AbsorbedMC`).
4. If the hold had `status='expired'` (the sweeper already released it), also cap at `balance − held`. The rest is absorbed and counted in `credit_settle_after_expiry_total`.
5. Debit grants with `Split`. Insert one `debit` ledger row (`meta.grants=[{id,mc}]`). Update the wallet.

`ActualMC = 0` is valid: it marks the hold captured with zero, writes **no** ledger row, and releases the hold. Errors: `apperr internal` if no tx is present.

**Release.** Steps: lock the wallet; conditional `active→released`; `held -= amount`. Idempotent. Used for failures before the first token, moderation blocks, and image job failures.

**GrantTx.** Steps:
1. Lock the wallet.
2. `INSERT grant ON CONFLICT (idempotency_key) DO NOTHING`. If it was a duplicate, return nil.
3. Ledger `grant` row with key `grant:<idempotency_key>`.
4. `balance += amount`.

`AmountMC ≤ 0` returns `validation.failed`.

**ReverseGrantTx.** The request is `ReverseRequest{RefID, IdempotencyKey, Reason, Mode: unused|all_remaining}`. Steps:
1. Lock the wallet.
2. Lock the grants with `ref_id` (`FOR UPDATE`).
3. `x = min(Σ remaining, balance − held)`.
4. Zero those grants by `x`. Ledger `reversal` (−x). `balance -= x`.

Returns `(reversed=x, granted=Σ amount)`. Payment uses the pair for pro-rata money refunds.

**AdjustTx.** Steps: a positive amount becomes `GrantTx(source=adjust)`; a negative amount debits by `Split` with the same caps as Reverse (never below `held`). Always has `ActorID`. The ledger kind is `adjust`.

**Wallet.** Read from the **primary**, because the balance must be fresh for the Cost Halo. One query on the wallet plus grants grouped into buckets (`daily`, `plan`, `promo*`, each `topup` with its expiry). `LowCredits = plan_remaining ≤ 10% of the plan's monthly credits` (from `entitlement.Set.Plan`).

**Ledger.** Keyset on `(wallet_id, id DESC)`. Pages whose cursor is older than 60 s read from the replica (01 §8.7).

**Top-up fulfilment** (`FulfilTx(ctx, intent)`): calls `GrantTx`:

```go
GrantTx(ctx, GrantRequest{
    Source:         topup,
    AmountMC:       intent.Snapshot.CreditsMC,
    ExpiresAt:      intent.PaidAt + Snapshot.ValidityDays,
    RefID:          intent.ID,
    IdempotencyKey: "topup:" + intent.ID,
})
```

## 6. Transport

| Method | Path | Auth | RateClass | Idempotency | Timeout | Priority |
|--------|------|------|-----------|-------------|---------|----------|
| GET | `/v1/credits/wallet` | AuthRequired | read | IdemNone | 2 s | Normal |
| GET | `/v1/credits/ledger?cursor&limit≤100` | AuthRequired | read | IdemNone | 3 s | Normal |

```jsonc
// GET /credits/wallet → 200 (Cache-Control: no-store)
{ "balance_mc": 5120000, "held_mc": 45000, "available_mc": 5075000, "low_credits": false,
  "buckets": [ {"source":"daily","remaining_mc":40000,"expires_at":"…"},
               {"source":"plan","remaining_mc":4200000,"expires_at":"…"},
               {"source":"topup","remaining_mc":880000,"expires_at":"…"} ],
  "next_expiry": "…", "as_of": "…" }
// GET /credits/ledger → { "items":[{"id","kind","amount_mc","balance_after_mc","ref_type","ref_id","created_at"}], "next_cursor":"…" }
```

The workspace comes from `principal.WorkspaceID`. There is no path parameter, so BOLA is impossible.

## 7. Persistence

**Tables owned:** `credit_wallets`, `credit_grants`, `credit_holds`, `credit_ledger` (01 §5.2), plus these additions:

```sql
ALTER TABLE app.credit_grants ADD COLUMN idempotency_key text NOT NULL UNIQUE,
  ADD COLUMN source_rank smallint GENERATED ALWAYS AS
    (CASE source WHEN 'daily' THEN 0 WHEN 'plan' THEN 1 WHEN 'topup' THEN 3 ELSE 2 END) STORED;
ALTER TABLE app.credit_holds  ADD COLUMN captured_mc bigint, ADD COLUMN settled_at timestamptz, ADD COLUMN release_reason text;
ALTER TABLE app.credit_ledger ADD COLUMN meta jsonb;
CREATE TABLE app.credit_reconcile_issues(id uuid PRIMARY KEY, wallet_id uuid, kind text, expected_mc bigint, actual_mc bigint,
  detected_at timestamptz, resolved_at timestamptz);
-- indexes (supersede the generic grant index in 01 §5.3)
CREATE INDEX ON app.credit_grants (wallet_id, source_rank, expires_at, id) WHERE remaining_mc > 0;
CREATE INDEX ON app.credit_grants (ref_id) WHERE ref_id IS NOT NULL;
CREATE INDEX ON app.credit_holds  (expires_at) WHERE status = 'active';
CREATE INDEX ON app.credit_ledger (wallet_id, id DESC);
ALTER TABLE app.credit_wallets SET (fillfactor = 85, autovacuum_vacuum_scale_factor = 0.02);
ALTER TABLE app.credit_holds   SET (autovacuum_vacuum_scale_factor = 0.02);
```

**Lock order (deadlock-free; everywhere):** `credit_wallets` (FOR UPDATE) → `credit_grants` → `credit_holds` → `credit_ledger`. **Any write to grants, holds, or the ledger of a wallet must hold that wallet's row lock first.**

```sql
-- reserve.sql  (≤ 4 round trips; pgx batch where the driver allows)
SELECT id, balance_mc, held_mc FROM app.credit_wallets WHERE workspace_id = $1 FOR UPDATE;
SELECT COALESCE(SUM(remaining_mc),0) AS spendable FROM app.credit_grants
 WHERE wallet_id = $w AND remaining_mc > 0 AND (expires_at IS NULL OR expires_at > now());
INSERT INTO app.credit_holds (id, wallet_id, generation_id, amount_mc, price_id, status, expires_at, created_at)
VALUES ($h, $w, $g, $amt, $price, 'active', now() + $ttl, now())
ON CONFLICT (generation_id) DO NOTHING RETURNING id;          -- no row ⇒ load existing hold, skip UPDATE
UPDATE app.credit_wallets SET held_mc = held_mc + $amt, updated_at = now() WHERE id = $w;

-- settle.sql  (order: wallet → grants → holds → ledger)
SELECT id, balance_mc, held_mc FROM app.credit_wallets WHERE id = $w FOR UPDATE;
SELECT id, remaining_mc FROM app.credit_grants WHERE wallet_id = $w AND remaining_mc > 0
 ORDER BY source_rank, expires_at NULLS LAST, created_at, id FOR UPDATE;
WITH old AS (SELECT id, status, amount_mc FROM app.credit_holds WHERE id = $h AND status IN ('active','expired'))
UPDATE app.credit_holds h
   SET status = 'captured', settled_at = now(),
       captured_mc = LEAST($actual, old.amount_mc,
                           CASE WHEN old.status = 'expired' THEN $bal - $held ELSE old.amount_mc END)
  FROM old WHERE h.id = old.id
RETURNING old.status AS prev_status, old.amount_mc, h.captured_mc;  -- 0 rows ⇒ AlreadySettled; $cap := captured_mc
-- Go: takes := policy.Split(grants, $cap)
UPDATE app.credit_grants g SET remaining_mc = g.remaining_mc - v.take
  FROM (VALUES ($id1::uuid,$t1::bigint), …) AS v(id, take) WHERE g.id = v.id;     -- single statement
INSERT INTO app.credit_ledger (id, wallet_id, kind, amount_mc, balance_after_mc, ref_type, ref_id, idempotency_key, meta, created_at)
VALUES ($l, $w, 'debit', -$cap, $bal - $cap, $ref_type, $g, 'settle:' || $g, $meta, now());
UPDATE app.credit_wallets SET balance_mc = balance_mc - $cap,
       held_mc = held_mc - CASE WHEN $prev_status = 'active' THEN $hold_amount ELSE 0 END, updated_at = now() WHERE id = $w;
-- ActualMC = 0 ⇒ skip grants UPDATE + ledger INSERT; still capture (0) and reduce held

-- release.sql
SELECT id FROM app.credit_wallets WHERE id = $w FOR UPDATE;
UPDATE app.credit_holds SET status = 'released', release_reason = $reason, settled_at = now()
 WHERE id = $h AND status = 'active' RETURNING amount_mc;     -- 0 rows ⇒ no-op
UPDATE app.credit_wallets SET held_mc = held_mc - $amount, updated_at = now() WHERE id = $w;

-- grant.sql
SELECT id, balance_mc FROM app.credit_wallets WHERE workspace_id = $ws FOR UPDATE;
INSERT INTO app.credit_grants (id, wallet_id, source, amount_mc, remaining_mc, expires_at, ref_id, idempotency_key, created_at)
VALUES ($id, $w, $src, $amt, $amt, $exp, $ref, $key, now()) ON CONFLICT (idempotency_key) DO NOTHING RETURNING id;
INSERT INTO app.credit_ledger (…, kind, amount_mc, balance_after_mc, idempotency_key) VALUES (…, 'grant', $amt, $bal + $amt, 'grant:' || $key);
UPDATE app.credit_wallets SET balance_mc = balance_mc + $amt, updated_at = now() WHERE id = $w;
```

**Idempotency keys:**

| Operation | Key |
|-----------|-----|
| Hold | `credit_holds.generation_id` (unique) |
| Settle | `settle:<generation_id>` |
| Grant | `grant:<caller key>` (e.g. `topup:<intent>`, `plan:<sub>:<period_start>`, `daily:<ws>:<yyyy-mm-dd>`) |
| Expire | `expire:<grant_id>:<remaining_before>` |
| Reverse | `reverse:<caller key>` |
| Adjust | `adjust:<approval_id>` |

**Privileges:** the app roles get `INSERT, SELECT` only on `credit_ledger`. No `UPDATE` or `DELETE` (granted in migrations).

## 8. Jobs

| Kind | Queue | Schedule | Behavior | Retry |
|------|-------|----------|----------|-------|
| `holds.sweep` | maintenance | every 30 s | Select up to 500 `active` holds with `expires_at < now()`, grouped by wallet. One tx per wallet: lock the wallet, `UPDATE … SET status='expired' WHERE id = ANY($ids) AND status='active' RETURNING amount_mc`, `held -= Σ`. | Next tick |
| `credits.expire` | maintenance | hourly | For each wallet with grants where `expires_at ≤ now() AND remaining_mc > 0` (batch 1,000): lock the wallet. `x = min(Σ expired remaining, balance − held)`. Zero the grants up to `x` in consumption order. Ledger `expire` per grant. `balance -= x`. Any remainder (held by in-flight holds) is retried next run. | 3× backoff |
| `ledger.reconcile` | maintenance | nightly 03:00 Asia/Dhaka | `REPEATABLE READ` read-only snapshot on the **replica**. Runs the three drift queries below. Each mismatch writes `credit_reconcile_issues`, sets `ledger_drift_mc`, and raises a **P1 alert**. Never auto-corrects. | 1× |

```sql
-- (a) ledger vs balance
SELECT w.id, w.balance_mc, COALESCE(l.s,0) AS ledger
  FROM app.credit_wallets w LEFT JOIN (SELECT wallet_id, SUM(amount_mc) s FROM app.credit_ledger GROUP BY wallet_id) l
    ON l.wallet_id = w.id WHERE w.balance_mc <> COALESCE(l.s,0);
-- (b) grants vs balance
SELECT w.id FROM app.credit_wallets w LEFT JOIN (SELECT wallet_id, SUM(remaining_mc) s FROM app.credit_grants GROUP BY wallet_id) g
    ON g.wallet_id = w.id WHERE w.balance_mc <> COALESCE(g.s,0);
-- (c) active holds vs held
SELECT w.id FROM app.credit_wallets w LEFT JOIN (SELECT wallet_id, SUM(amount_mc) s FROM app.credit_holds WHERE status='active' GROUP BY wallet_id) h
    ON h.wallet_id = w.id WHERE w.held_mc <> COALESCE(h.s,0);
```

Scale path: once the ledger exceeds ~50M rows, switch (a) to incremental checkpoints. A table `credit_reconcile_checkpoints(wallet_id, upto_ledger_id, sum_mc)` holds the last result, and each run sums only the delta.

## 9. Concurrency & performance

- **Budget.** Reserve p95 ≤ 2 ms, Settle p95 ≤ 4 ms. The wallet lock is held only for the statements above, with **no logging, network, or allocation-heavy work inside the critical section**. The `Split` computation runs in memory over ≤ ~10 grants.
- A personal wallet has ≤ 4 concurrent generations (plan cap), so lock contention is negligible. Team wallets (Phase 3) are the contention risk.
- **Retries.** `40P01`/`40001` are retried by `TxManager` (×3). `lock_timeout = 2 s` turns pathological waits into retryable errors, never hangs.
- **Wallet sharding (BE-302, sketch).** Trigger: `credit_lock_wait_seconds` p99 > 5 ms on a wallet.
  - Add `credit_wallet_shards(wallet_id, shard smallint, balance_mc, held_mc)` with N = 8.
  - Reserve and settle lock `shard = hash(generation_id) % N`.
  - A rebalancer tx moves credit slices from the parent wallet to shards under the parent lock when a shard's `available < 2 × p95 hold`.
  - Grants and the ledger stay at the parent level. Shard debits are summarized into parent ledger entries per rebalance window.
  - The invariants extend to `parent.balance = Σ shard.balance + unallocated`.

## 10. Security & abuse

- **BE-AB-04 (cost bombs).** Holds cap spend before any provider call. `MinMC` prevents dust generations. Overage is absorbed, never charged.
- **BE-AB-07 (payment replay).** Unique `idempotency_key` on grants and the ledger, so a replayed fulfilment grants once.
- No endpoint accepts amounts. Admin `AdjustTx` requires `ActorID` and admin-side dual control above threshold (admin module).
- DB `CHECK` constraints are the last line of defense: an attempted negative balance is a tx error, never a silent state.

## 11. Config

| Key | Default | Notes |
|-----|---------|-------|
| `CREDIT_HOLD_TTL_DEFAULT` | `15m` | Callers pass `TTL = model max duration + 5m` |
| `CREDIT_SWEEP_BATCH` | `500` | |
| `CREDIT_EXPIRE_BATCH` | `1000` | |
| `CREDIT_LOW_THRESHOLD_PCT` | `10` | |
| `CREDIT_LEDGER_PAGE_MAX` | `100` | |

## 12. Observability

| Type | Name |
|------|------|
| Gauge | `credits_holds_active` |
| Histogram | `credit_reserve_duration_seconds`, `credit_settle_duration_seconds`, `credit_lock_wait_seconds` |
| Counter | `credit_reserve_rejected_total{reason}`, `credit_reserve_reduced_total` (graceful fit), `credit_overage_absorbed_mc_total`, `credit_settle_after_expiry_total`, `holds_swept_total`, `credits_expired_mc_total` |
| Drift | `ledger_drift_mc` |

- **Spans:** `credit.reserve`, `credit.settle`, `credit.grant`, `credit.release`, with attributes `wallet_id` (pseudonymous) and `amount_mc`.
- **Logs:** generation, hold, and ledger IDs. Never amounts with user identifiers in analytics exports.

## 13. Tests & acceptance checklist

- [ ] `Split` unit tests: rank order, expiry order, exact coverage, uncovered remainder, zero amount.
- [ ] **Property test (`rapid`)**: random sequences of grant, reserve, settle, release, sweep, expire, reverse, and adjust keep invariants 1–5 after every step.
- [ ] **Concurrency**: 200 goroutines reserve then settle random amounts on one wallet (testcontainers PG, `-race`). Balance never < 0, Σ captured ≤ initial, no deadlock, every hold terminal.
- [ ] Duplicate `SettleTx` (same generation) gives one ledger row and `AlreadySettled = true`.
- [ ] Reserve with `available < FullMC` returns a reduced hold. `available < MinMC` returns 402 with `required_mc` and `available_mc`.
- [ ] Settle after the sweeper expired the hold: captures ≤ `balance − held`, absorbed counted, `held` untouched.
- [ ] `credits.expire` with active holds never violates `held ≤ balance`. The remainder expires on the next run.
- [ ] Expired-but-unswept grants are excluded from new holds but consumable by older holds.
- [ ] Top-up `FulfilTx` replayed 3× grants once. Expiry equals `paid_at + validity`.
- [ ] `ReverseGrantTx` returns the correct `(reversed, granted)` when part of the grant was consumed.
- [ ] Reconcile detects injected drift in (a), (b), and (c), and raises the alert.
- [ ] `/credits/wallet` p95 < 10 ms server time. `/credits/ledger` uses the keyset (EXPLAIN shows an index scan).
- [ ] App role cannot `UPDATE`/`DELETE` `credit_ledger` (migration grant test).
