# catalog — Implementation Spec

> Folder: `backend/internal/modules/catalog/` · Parent: 01 §4.4, §5.2, §6.2 · 00 §5, §6.2, §6.6 · Backlog: BE-105 · Status: Draft v0.1

## 1. Purpose & boundaries

**Owns:**
- Models, providers (status only), versioned model prices, plans, top-up products, and FX rates.
- The in-process catalog snapshot with its ETag.
- Kill switches.
- `POST /v1/estimate`.
- Rate-derivation math (00 §6.2).

**Does NOT own:**
- Provider calls or keys (`gateway`).
- Wallet math (`credit`).
- Effective per-user limits (`entitlement` reads `Plan.Entitlements`).
- Admin HTTP routes. `admin` mounts them and calls `catalog/app.AdminService`.

**Hard rule:** no model ID, provider model ID, or price literal appears in Go code. Everything is a row.

## 2. Files to create

```
catalog/
├── module.go                  # New(Deps) *Module; Register(r); Jobs() → fx.refresh
├── domain/
│   ├── entities.go            # Model, Provider, Price, ProviderCost, Plan, PlanEntitlements, Product, Snapshot, FXRate
│   ├── ports.go               # Repo, FXSource, ApprovalGate, TokenEstimator
│   ├── rates.go               # DeriveRates, Margin (math/big, no floats)
│   └── errors.go
├── app/
│   ├── service.go             # Service: Model, Price, PriceByID, Snapshot, Plan, Product (backend/SPEC §5)
│   ├── snapshot.go            # build / swap (atomic.Pointer) / singleflight reload / ETag
│   ├── usecase_estimate.go    # POST /estimate
│   └── admin.go               # AdminService: mutations behind ApprovalGate
├── infra/
│   ├── repo_gorm.go, models_gorm.go
│   ├── fx_source_http.go      # configurable USD→BDT reference source
│   ├── jobs.go                # fx.refresh worker
│   └── metrics.go
└── transport/ handler.go, dto.go, routes.go
```

## 3. Domain model

```go
type Tier string        // "lite" | "standard" | "frontier"
type Status string      // "enabled" | "degraded" | "disabled"
type Capabilities struct {
    Vision, Files, NativePDF, Tools, Reasoning, ImageOut, Embeddings, SelfModerated bool
    BanglaQuality uint8 // 0–3, from internal eval
}
type Model struct {
    ID, ProviderID, ProviderModelID, DisplayName, Family string
    Tier Tier; Modes []string; Caps Capabilities
    ContextWindow, MaxOutput int; MaxDuration time.Duration
    Speed, Quality uint8          // 1–5, shown as Lens mini-bars
    Status Status; Sort int; FallbackModelIDs []string
}
type ProviderCost struct{ InUSDMicrosPer1K, CachedInUSDMicrosPer1K, OutUSDMicrosPer1K, ImageUSDMicros, PageUSDMicros, ToolUSDMicros int64 }
type Price struct {
    ID uuid.UUID; ModelID string; EffectiveFrom time.Time
    InPer1K, CachedInPer1K, OutPer1K, Image, Page, Tool credits.MC
    Cost ProviderCost
}
type PlanEntitlements struct { // jsonb; entitlement module maps it onto entitlement.Set
    Tiers []Tier; MaxConcurrent, GenRPM, MaxInputTokens, WeaveMax, ImagesPerDay int; ImageHD bool
    FileMaxBytes int64; FileMaxPages, DocsPerDay, AgentCap, DeviceCap, HistoryRetentionDays int
    DailyFreeCredits credits.MC
}
type Plan struct{ ID, Name string; Price money.Poisha; Period string; MonthlyCredits credits.MC; Ent PlanEntitlements; Active bool; Version int }
type Product struct{ ID, Kind string; Price money.Poisha; Credits credits.MC; ValidityDays int; Active bool }
type Snapshot struct {
    Models []Model; byID map[string]*Model
    prices map[string][]Price      // per model, sorted by EffectiveFrom asc (includes scheduled future prices)
    Plans []Plan; Products []Product; Providers map[string]Status
    Version uint64; ETag string; BuiltAt time.Time
}
```

**Invariants:**
- **Effective status** = `min(provider.status, model.status)` (disabled < degraded < enabled).
- A `disabled` model is hidden from `/models` and rejected by `Model()` with `not_found`.
- A model is only selectable if it has a price with `effective_from ≤ now`.
- Every `FallbackModelIDs` entry must exist and have `tier ≤ model.tier`. This is validated on write.
- Prices are **append-only**. Changing a price means inserting a new row with a future or now `effective_from`.

## 4. Ports & contracts

**Exposed** (backend/SPEC §5 names, plus additions):
```go
func (s *Service) Model(ctx, id string) (Model, error)
func (s *Service) Price(ctx, modelID string) (Price, error)          // latest EffectiveFrom ≤ clock.Now()
func (s *Service) PriceByID(ctx, id uuid.UUID) (Price, error)         // ADDED: settlement uses hold.price_id
func (s *Service) Snapshot(ctx) (Snapshot, string, error)
func (s *Service) Plan(ctx, id string) (Plan, error)
func (s *Service) Product(ctx, id string) (Product, error)
func (s *Service) CheapestCapable(ctx, need Capabilities, maxTier Tier) (Model, error) // ADDED: "use cheaper lens", auto lens
func DeriveRates(c ProviderCost, usdBDTe4 int64, creditValuePoisha int64, markupBP int64) RateSet // pure
func Margin(p Price, usdBDTe4, creditValuePoisha int64) MarginSet                                  // pure; used by usage.margin.compute
```

**Consumed:**
```go
type Repo interface{ LoadAll(ctx) (rows SnapshotRows, err error); /* + admin writes */ }
type FXSource interface{ USDBDT(ctx context.Context, day time.Time) (usdBDTe4 int64, err error) }
type ApprovalGate interface{ Require(ctx context.Context, action string, payload any) (approved bool, requestID uuid.UUID, err error) } // impl: admin
type TokenEstimator interface{ EstimateText(modelID, text string) int; EstimateImage(modelID string, w, h int) int }  // impl: gateway
```
Plus `platform/redis.Invalidator` on topic `catalog`.

## 5. Use-cases

| Use-case | Steps | Errors |
|----------|-------|--------|
| `Snapshot` | Return `atomic.Pointer[Snapshot]`. No I/O. | — |
| `reload` | `singleflight("catalog")` → `Repo.LoadAll` → validate → build maps → `ETag = "W/" + hex(sha256(canonical client JSON))[:16]` → swap pointer. Triggered by boot, an `Invalidator` message, or a 60 s safety ticker. | On failure, keep the old snapshot and emit `catalog_reload_errors_total` |
| `Estimate` | Input `{model_id, mode, input_tokens?, text_len?, attachments?, n?}` → `Price(model)` → in = `input_tokens` or `TokenEstimator` → `min_mc = cost(in, 256 out)`, `max_mc = cost(in, model.MaxOutput)` × n (+ `Image`·n, `Page`·pages) | `validation.failed`, `not_found` |
| `AdminService.SetStatus(model\|provider, status)` | Kill switch. **No approval needed.** Write → `Invalidator.Publish("catalog","*")`. Propagates in < 2 s. | — |
| `AdminService.UpsertModel` | Validate the fallback and tier rules → write → publish | `validation.failed` |
| `AdminService.SchedulePrice(modelID, ProviderCost, markupBP, effectiveFrom)` | `DeriveRates` → `ApprovalGate.Require("catalog:price", …)`. If not yet approved, return `202 {request_id}`. On approval, insert the row and publish. `effective_from ≥ now`; never retroactive. | `conflict.state` if a row already exists at the same `effective_from` |
| `AdminService.UpsertPlan / UpsertProduct` | Behind `ApprovalGate("catalog:plan")`. Bump `version`. | — |

**Rate derivation** (00 §6.2). Integer math with `math/big` to avoid int64 overflow:
```
rate_mc = ceil( usd_micros × usd_bdt_e4 × 100 [poisha/৳] × 1000 [mc/credit] × (10000 + markup_bp)
                ÷ (10^6 [micros/$] × 10^4 [e4] × credit_value_poisha × 10000) )
```
`Margin` = `1 − provider_cost_bdt / revenue_bdt` per unit. It is returned in basis points.

## 6. Transport

| Method | Path | Auth | RateClass | Idem | Notes |
|--------|------|------|-----------|------|-------|
| GET | `/v1/models` | AuthRequired | read | — | `If-None-Match` → 304. The body excludes `provider_model_id` and `Cost`. `locked` is computed per principal from `entitlement.Set.Tiers` at the handler, after the cache, as a per-user overlay. |
| GET | `/v1/plans` | AuthRequired | read | — | ETag |
| GET | `/v1/products` | AuthRequired | read | — | ETag |
| POST | `/v1/estimate` | AuthRequired | read | — | Timeout 2 s |

The `ModelDTO` fields are: `id`, `name`, `family`, `tier`, `modes`, `capabilities`, `context_window`, `max_output`, `speed`, `quality`, `cost_level` (1–4, derived from `out_mc_per_1k` quartile), `rates{in,cached_in,out,image,page}`, `status`, `locked`.

## 7. Persistence

- **Tables owned:** `providers`, `models`, `model_prices`, `plans`, `products`, `fx_rates` (01 §5.2).
- **Added columns on `models`:**
  - `family text`: the vendor or family, used for UI grouping (`openai`, `anthropic`, `google`, `meta`, `qwen`…).
  - `upstream text NOT NULL CHECK (upstream IN ('openrouter','huggingface'))`.
  - `speed smallint`, `quality smallint`, `max_duration_s int default 600`.
  - `provider_model_id` holds the **OpenRouter slug** or the **HF repo id**.
  - The `capabilities` jsonb holds `Capabilities`, plus `open_source bool`, which the app shows as the "Open-source" badge.
- **Upstream rule:** models with `upstream='huggingface'` serve the Bronze tier (tier Lite). OpenRouter models are paid-only. `Plan.entitlements.upstreams` lists which upstreams a plan may use. Bronze = `['huggingface']`.
- **`catalog.sync` job** (daily, maintenance queue):
  - Pulls OpenRouter's model list and USD prices into `model_sync_pending`. An admin approves before anything is enabled or repriced (dual approval for pricing).
  - HF models are added manually, with an explicit cost basis: billed usage per token, or `endpoint_hourly_usd ÷ expected_tokens_per_hour`.
  - The `ModelDTO` gains `upstream` and `open_source`.
- Full load is about 4 small queries, run on reload only:
  ```sql
  SELECT ... FROM app.model_prices WHERE effective_from <= now() + interval '35 days' ORDER BY model_id, effective_from;
  ```
- The price row history is kept forever (settlements reference `price_id`).

## 8. Jobs

| Kind | Queue | Schedule | Behavior |
|------|-------|----------|----------|
| `fx.refresh` | maintenance | daily 10:00 Asia/Dhaka | `FXSource.USDBDT` → `INSERT … ON CONFLICT (day) DO UPDATE` → publish `catalog`. Retry 5× with backoff. If the stored rate is > 48 h old, alert. Pricing keeps using the last known rate. |

## 9. Concurrency & performance

- Every read is an `atomic.Pointer` load with **zero allocations**. Price lookup is a binary search over a ≤ 10-element slice.
- `/models` serves pre-encoded JSON bytes cached per (snapshot version × tier-set). There are ≤ 8 tier-set variants.
- Reload is single-flight. A rebuild of 200 models takes about 2 ms.

## 10. Security & abuse

- `provider_model_id` and provider cost are never sent to clients.
- Price and plan mutations require dual approval (BE-AB-15) and write an audit log through `admin`.
- Kill switches skip approval so incident response stays fast. They are still audited.

## 11. Config

| Key | Default |
|-----|---------|
| `CATALOG_RELOAD_INTERVAL` | `60s` |
| `CATALOG_CREDIT_VALUE_POISHA` | `10` (৳0.10) |
| `CATALOG_DEFAULT_MARKUP_BP` | per model (no global default; must be set) |
| `FX_SOURCE_URL`, `FX_SOURCE_KEY_SECRET_REF` | — |
| `FX_STALE_ALERT_AFTER` | `48h` |

## 12. Observability

- **Metrics:**
  - `catalog_snapshot_version`
  - `catalog_reload_seconds`
  - `catalog_reload_errors_total`
  - `catalog_models{tier,status}`
  - `fx_usd_bdt` (gauge)
  - `fx_age_seconds`
- **Spans:** `catalog.reload`, `catalog.estimate`.
- **Logs:** reload version and ETag. Price schedules logged with the approval `request_id`.

## 13. Tests & acceptance checklist

- [ ] `DeriveRates` golden tests, including the overflow edge (max cost × max FX) and ceil rounding. No float types in the package (lint).
- [ ] `Price()` switches exactly at `effective_from` (fake clock). `PriceByID` returns historical rows.
- [ ] Disabled provider hides all its models. Degraded is shown with its status.
- [ ] Fallback validation rejects higher-tier fallbacks and unknown IDs.
- [ ] ETag is stable across reloads with identical data and changes on any client-visible field.
- [ ] 304 on a matching `If-None-Match`. The per-user `locked` overlay is correct for each plan.
- [ ] A kill switch propagates to a second instance in < 2 s (integration with Redis).
- [ ] An unapproved price change is not visible. An approved one appears at `effective_from`.
- [ ] `fx.refresh` is idempotent per day. Stale-FX alert fires after 48 h.
- [ ] A grep test confirms there are no model-ID string literals in `internal/` outside tests and fixtures.
