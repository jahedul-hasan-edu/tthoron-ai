# usage — Implementation Spec

> Folder: `backend/internal/modules/usage/` · Parent: 01 §4.15, §5.2, §5.4, §8.7; 00 §6.6, §12 · Backlog: BE-118 · Status: Draft v0.1

## 1. Purpose & boundaries

**Owns:**
- `usage_events`: one row per generation, written **inside** the settle tx.
- `usage_daily` rollups and the usage APIs (summary, events).
- Daily margin computation and alerting.
- Client analytics ingest (`POST /v1/events`), stored in `client_events`.

**Does NOT own:**
- Pricing or credit math (catalog and credit). Usage only records what settlement charged.
- FX rates (catalog), read through a port.
- Partition creation and dropping (`platform/db` `partitions.maintain`). Usage registers its tables there.

## 2. Files to create

```
usage/
├── module.go
├── domain/
│   ├── entities.go     # Event, DailyRow, Summary, MarginRow, ClientEvent
│   ├── ports.go        # Repository, FXSource, CreditValue, Alerter
│   └── taxonomy.go     # allowed client event names + prop schemas (02 §21)
├── app/
│   ├── service.go      # RecordTx, Summary, Events
│   ├── rollup.go       # usage.rollup worker logic
│   ├── margin.go       # margin.compute worker logic
│   └── ingest.go       # client events: bounded channel + batcher (owned by app lifecycle errgroup)
├── infra/
│   ├── repo_gorm.go, models_gorm.go
│   ├── copy_writer.go  # pgx.CopyFrom into client_events (documented exception to GORM)
│   ├── jobs.go, metrics.go
└── transport/ (handler.go, dto.go, routes.go)
```

## 3. Domain model

```go
type Event struct {                         // = usage_events row (01 §5.2) + ADDED fields
    ID uuid.UUID; OccurredAt time.Time      // set by DB now() (transaction time) — rollup watermark key
    WorkspaceID, UserID, GenerationID uuid.UUID
    ModelID, Provider, Mode string
    PlanID string                           // ADDED: plan at settlement time (free/starter/pro/team) for cost-by-plan
    InTokens, CachedInTokens, OutTokens, ReasoningTokens int
    Images int16; Pages int
    CreditsMC credits.MC                    // captured (0 for failed/blocked)
    ProviderCostUSDMicros int64             // from provider usage × provider_cost in the price version
    PriceID uuid.UUID                       // ADDED: price version used
    TTFTMs, LatencyMs int
    Status string                           // complete | cancelled | failed | interrupted | blocked
    FallbackFrom string; AppVersion string
}
type DailyRow struct{ WorkspaceID, UserID uuid.UUID; Day civil.Date /* Asia/Dhaka */; ModelID, Mode string
    Requests int; InTokens, OutTokens int64; Images, Pages int; CreditsMC credits.MC; ProviderCostUSDMicros int64 }
type ClientEvent struct{ Name string; Props map[string]any; OccurredAt time.Time; DeviceID uuid.UUID; UserID *uuid.UUID; AppVersion string }
```

**Invariants:**
- Exactly one `usage_events` row per settled generation. This is enforced primarily by settle idempotency: **the orchestrator MUST skip `RecordTx` when `credit.Settlement.AlreadySettled`**. The partition-compatible `UNIQUE (generation_id, occurred_at)` only guards same-tx duplicates.
- `Σ usage_events.credits_mc` per wallet per day = Σ settle debits in the ledger. Checked by the nightly reconcile, extended in §8.

## 4. Ports & contracts

**Canonical:**

```go
func (s *Service) RecordTx(ctx context.Context, e Event) error // MUST run inside db.WithTx (generation/image/document settle tx)
```

**Additions:**

```go
func (s *Service) Summary(ctx context.Context, p principal.Principal, q SummaryQuery) (Summary, error) // replica
func (s *Service) Events(ctx context.Context, p principal.Principal, cur cursor.Cursor, limit int) ([]Event, cursor.Cursor, error)
func (s *Service) Ingest(ctx context.Context, p *principal.Principal, deviceID uuid.UUID, batch []ClientEvent) (accepted, dropped int)

// domain/ports.go (consumer-side; wired in internal/app)
type FXSource    interface{ USDToBDT(ctx context.Context, day civil.Date) (rate decimal.Decimal, err error) } // catalog fx_rates
type CreditValue interface{ PoishaPerCredit() int64 }                                                     // config: 10 (= ৳0.10)
type Alerter     interface{ MarginBelowFloor(ctx context.Context, rows []MarginRow) error }
```

## 5. Use-cases

**RecordTx:** a single `INSERT` (no `RETURNING`) using `db.Conn(ctx)`. It fails with `apperr internal` if no tx is in `ctx`. Rows are recorded for every terminal status, including `failed` and `blocked` with `credits_mc = 0`, so error-rate analytics stay complete.

**Summary** (`GET /v1/usage/summary?range=7d|30d|90d&group_by=day|model|mode&scope=me|workspace`):
- Reads `usage_daily` from the **replica**.
- `scope=workspace` (Phase 3) requires role `owner|admin`.
- Days are Asia/Dhaka. The response carries `as_of` (the rollup watermark), so the app can show "updated N min ago".
- Totals: credits, requests, images, pages. Series by the chosen grouping. Top 5 models.

**Events** (`GET /v1/usage/events?cursor&limit≤50`): keyset on `(occurred_at, id) DESC` for the caller's `user_id`, last 90 days only (partition pruning). The opaque cursor is HMAC-signed (`pkg/cursor`).

**Ingest** (`POST /v1/events`):
1. Validate: ≤ 50 events, each ≤ 2 KB serialized, the name is in `taxonomy.go`, and props match the allowed enum/number keys.
2. **Reject free-text props**, so no prompt or content can leak.
3. Non-blocking `select` send to a channel of 10,000. If full, drop and count.
4. Always return `202 {"accepted":n,"dropped":m}`.

## 6. Transport

| Method | Path | Auth | RateClass | Idempotency | Timeout | Priority |
|--------|------|------|-----------|-------------|---------|----------|
| GET | `/v1/usage/summary` | AuthRequired | read | IdemNone | 3 s | Normal |
| GET | `/v1/usage/events` | AuthRequired | read | IdemNone | 3 s | Normal |
| POST | `/v1/events` | AuthRequired *(signed-out funnel events are allowed with device ID only: AuthNone + `X-Device-Id`)* | events | IdemNone | 2 s | Background |

```jsonc
// GET /usage/summary?range=30d&group_by=mode →
{ "as_of":"…", "range":"30d", "totals":{"credits_mc":8123000,"requests":412,"images":9,"pages":120},
  "series":[{"key":"2026-11-24","credits_mc":…,"requests":…}],         // group_by=day
  "breakdown":[{"key":"code","credits_mc":…,"share_bps":4200}],          // group_by=model|mode
  "top_models":[{"model_id":"…","credits_mc":…}] }
```

## 7. Persistence

```sql
-- usage_events (01 §5.2) + additions; monthly range partitions created 3 months ahead by platform/db
ALTER TABLE app.usage_events ADD COLUMN plan_id text, ADD COLUMN price_id uuid,
  ALTER COLUMN occurred_at SET DEFAULT now();
CREATE UNIQUE INDEX ON app.usage_events (generation_id, occurred_at);        -- partition-compatible uniqueness
-- per partition (template): BRIN (occurred_at), (user_id, occurred_at DESC), (workspace_id, occurred_at DESC)

ALTER TABLE app.usage_daily ADD COLUMN pages int NOT NULL DEFAULT 0,
  ADD COLUMN provider_cost_usd_micros bigint NOT NULL DEFAULT 0;
CREATE INDEX ON app.usage_daily (workspace_id, day);
CREATE TABLE app.usage_rollup_state (name text PRIMARY KEY, watermark timestamptz NOT NULL);

CREATE TABLE app.margin_daily (day date, model_id text, credits_mc bigint, revenue_poisha bigint, cost_usd_micros bigint,
  usd_bdt numeric(12,4), cost_poisha bigint, margin_bps int, free_cost_poisha bigint, PRIMARY KEY (day, model_id));

CREATE TABLE app.client_events (id uuid, received_at timestamptz NOT NULL, occurred_at timestamptz, device_id uuid, user_id uuid,
  name text NOT NULL, props jsonb, app_version text, PRIMARY KEY (received_at, id)) PARTITION BY RANGE (received_at);
-- per partition: BRIN (received_at), (name, received_at)
```

**Rollup** (one tx; exactly-once because the watermark and the upsert commit together):

```sql
SELECT watermark FROM app.usage_rollup_state WHERE name = 'usage_daily' FOR UPDATE;
-- $to := now() - interval '2 minutes'   (lag covers in-flight settle tx commit)
INSERT INTO app.usage_daily AS d (workspace_id, user_id, day, model_id, mode, requests, in_tokens, out_tokens,
                                  images, pages, credits_mc, provider_cost_usd_micros)
SELECT workspace_id, user_id, (occurred_at AT TIME ZONE 'Asia/Dhaka')::date, model_id, mode,
       count(*), sum(in_tokens + cached_in_tokens), sum(out_tokens + reasoning_tokens),
       sum(images), sum(pages), sum(credits_mc), sum(provider_cost_usd_micros)
  FROM app.usage_events WHERE occurred_at >= $wm AND occurred_at < $to
 GROUP BY 1,2,3,4,5
ON CONFLICT (workspace_id, user_id, day, model_id, mode) DO UPDATE SET
  requests = d.requests + EXCLUDED.requests, in_tokens = d.in_tokens + EXCLUDED.in_tokens,
  out_tokens = d.out_tokens + EXCLUDED.out_tokens, images = d.images + EXCLUDED.images, pages = d.pages + EXCLUDED.pages,
  credits_mc = d.credits_mc + EXCLUDED.credits_mc, provider_cost_usd_micros = d.provider_cost_usd_micros + EXCLUDED.provider_cost_usd_micros;
UPDATE app.usage_rollup_state SET watermark = $to WHERE name = 'usage_daily';
```

`occurred_at` defaults to the inserting tx's `now()`. Settle transactions are short (`idle_in_transaction_session_timeout` 10 s, statement 3 s), so the 2-minute lag is a safe upper bound for commits to become visible.

**Retention**, registered with `platform/db` partition maintenance:

| Table | Retention |
|-------|-----------|
| `usage_events` | **24 months** (detach + drop) |
| `client_events` | 13 months |
| `usage_daily` and `margin_daily` | 5 years (unpartitioned, small) |

## 8. Jobs

| Kind | Queue | Schedule | Behavior |
|------|-------|----------|----------|
| `usage.rollup` | maintenance | every 5 min | §7 SQL. Window capped at 1 h per run (catch-up loops). Unique job (no overlap). |
| `margin.compute` | maintenance | nightly 02:30 Asia/Dhaka (for yesterday) | Computes per model (below). Upserts `margin_daily`. Alerts when `margin_bps < MARGIN_FLOOR_BPS` (3000). Also checks `Σ usage_daily.credits_mc` (yesterday) == `Σ ledger debits` (yesterday). Drift feeds the credit reconcile alert. |

`margin.compute` per model:
```
revenue_poisha = credits_mc × PoishaPerCredit / 1000                   // list credit value (v1)
cost_poisha    = cost_usd_micros × usd_bdt × 100 / 1_000_000            // decimal math, rounded half-up
margin_bps     = (revenue − cost) × 10000 / revenue                     // revenue = 0 ⇒ NULL, flagged
free_cost_poisha = same cost formula restricted to plan_id = 'bronze'     // separate free-tier cost KPI
```

v1 uses the **list** credit value. Realized margin (paid revenue allocated to the credits consumed from paid grants) is a P2 enhancement.

## 9. Concurrency & performance

- `RecordTx` adds one indexed insert to the settle tx (≤ 0.5 ms). No batching is needed at generation rates, and staying in the tx is what keeps the ledger and usage consistent.
- **Ingest batcher:**
  - One goroutine per API instance, owned by the lifecycle errgroup.
  - Flushes every 1 s or 1,000 rows via `pgx.CopyFrom` on the shared pool.
  - On shutdown: drain the channel and flush (≤ 2 s), then drop the rest with a count.
  - **Lossy by design.** It never blocks requests and never retries more than once.
- Summary queries hit `usage_daily` only (≤ 90 days × models × modes rows per user), indexed on `(workspace_id, day)` and the PK. Target p95 < 15 ms on the replica.
- Events listing is bounded to 90 days with `LIMIT ≤ 50` and partition pruning on `occurred_at`.

## 10. Security & abuse

- Usage is scoped to `principal.UserID` (scope `me`) or to `WorkspaceID` with an admin role. No cross-tenant parameters exist.
- Client events accept **no free text**. Names and props are allowlisted. The `events` rate class (6 batches/min/device) plus size caps stop analytics abuse. Unauthenticated events need `X-Device-Id`, and their props are reduced to the funnel set.
- Usage rows contain no prompt content (01 §9.4). Analytics exports pseudonymize `user_id`.

## 11. Config

| Key | Default |
|-----|---------|
| `USAGE_ROLLUP_LAG` | `2m` |
| `USAGE_ROLLUP_MAX_WINDOW` | `1h` |
| `USAGE_EVENTS_LOOKBACK_DAYS` | `90` |
| `MARGIN_FLOOR_BPS` | `3000` |
| `CREDIT_VALUE_POISHA` | `10` |
| `INGEST_CHANNEL_SIZE` | `10000` |
| `INGEST_FLUSH_INTERVAL` | `1s` |
| `INGEST_FLUSH_ROWS` | `1000` |
| `INGEST_MAX_BATCH` | `50` |
| `INGEST_MAX_EVENT_BYTES` | `2048` |

## 12. Observability

| Type | Name |
|------|------|
| Gauge | `usage_rollup_lag_seconds` (now − watermark), `margin_bps{model}` |
| Histogram | `usage_rollup_duration_seconds`, `usage_ingest_flush_rows` |
| Counter | `usage_record_total{status}`, `margin_alerts_total`, `usage_ingest_accepted_total`, `usage_ingest_dropped_total{reason=full|invalid|shutdown}` |

**Alerts:**
- `usage_rollup_lag_seconds` > 20 min.
- Any `margin_alerts_total` increase.
- Ingest drop ratio > 5% for 15 min.

## 13. Tests & acceptance checklist

- [ ] `RecordTx` outside a tx returns an error. Inside the settle tx, a rollback leaves no usage row (integration with credit and chat).
- [ ] Duplicate settle of the same generation still leaves one usage row: `AlreadySettled` makes the orchestrator skip `RecordTx` (integration with generation).
- [ ] Rollup is exactly-once: crash after the upsert but before commit means the next run recomputes with no double counting. Overlapping job runs are prevented.
- [ ] Rollup day bucketing at the Asia/Dhaka midnight boundary (23:59:59 vs 00:00:00 local).
- [ ] Summary matches the raw `usage_events` aggregation for random fixtures. `as_of` equals the watermark.
- [ ] Events keyset pagination is stable under concurrent inserts. A tampered cursor gives 400.
- [ ] Margin math with fixed FX: decimal rounding, zero revenue flagged, alert fired below the floor.
- [ ] Usage vs. ledger daily cross-check detects an injected mismatch.
- [ ] Ingest rejects unknown names and free-text props. A full channel drops (counted) without blocking. A shutdown drains.
- [ ] Partition pruning is visible in EXPLAIN for the events query. Old partitions drop at 24 months (platform/db test).

## Abuse hardening (from docs/specs/03-abuse-hardening.md)

- /events: event-name allowlist, ≤20 props per event, ≤256 chars per value, ≤64 KB per batch; /usage/* 30/min, range ≤90 days. Canonical matrix row: 03 §3; bounds: 03 §7.


## Device-only images (overrides earlier sections)

Image usage events are recorded on delivery. `expired_undelivered` records 0 credits.
