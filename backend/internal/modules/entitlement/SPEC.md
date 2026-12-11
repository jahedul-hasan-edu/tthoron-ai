# entitlement — Implementation Spec
> Folder: `backend/internal/modules/entitlement/` · Parent: 01 §4.11, 00 §5, §8, D-11 · Backlog: BE-114 · Status: Draft v0.1

## 1. Purpose & boundaries
**Owns:**
- Computing the **effective limits** (`Set`) for a principal: plan entitlements, then workspace and user overrides, then risk tier, then strikes, then the D-11 top-up unlock.
- The in-process cache and its invalidation.
- Implementing `guard.LimitsProvider`.
- Table `entitlement_overrides` (addition).

**Does NOT own:**
- Plan definitions (`catalog.Plan.Entitlements` jsonb).
- The active plan (`subscription`).
- Strikes (`moderation`).
- Daily usage counters (images/day, docs/day, uploads/hour). The consuming modules enforce those in Redis using limits from `Set`.

## 2. Files to create
```
entitlement/
├── module.go
├── domain/
│   ├── entities.go     # Set, PlanEntitlements (jsonb schema), Override, Restriction
│   ├── ports.go        # PlanResolver, PlanSource, StrikeSource, TopupBalance, OverrideRepo
│   ├── policy.go       # Compute(...) — pure, table-tested; helper checks on Set
│   └── errors.go
├── app/service.go      # For, DeviceCap, ClientLimits, SetOverride, RemoveOverride
├── infra/
│   ├── repo_gorm.go    # entitlement_overrides
│   ├── cache.go        # otter + singleflight + Invalidator subscription
│   ├── guard_limits.go # implements guard.LimitsProvider (infra may import platform)
│   └── metrics.go
└── transport/          # N/A — no public routes (admin uses the facade)
```

## 3. Domain model
```go
type Set struct { // backend/SPEC §5 fields (canonical) + additions marked *
    Plan string; Tiers TierSet; Upstreams []string /* openrouter|huggingface */; MaxConcurrent int; GenRPM int; MaxInputTokens int; WeaveMax int
    ImagesPerDay int; FileMaxBytes int64; FileMaxPages int; DocsPerDay int; AgentCap int; DeviceCap int
    HistoryRetentionDays int; Restricted bool; RestrictedUntil time.Time
    ImageHD bool /* * */; AgentTiers TierSet /* * */; UploadsPerHour int /* * */; FreeAllowanceMC credits.MC /* * */
    FreeAllowanceEligible bool /* * */; Paid bool /* * */
}
type TierSet uint8 // bit flags: TierLite=1, TierStandard=2, TierFrontier=4; parsed from catalog tier strings "lite|standard|frontier"
```

**`plans.entitlements` jsonb schema** (validated when catalog loads plans; unknown keys rejected):
```json
{"tiers":["lite"],"max_concurrent":1,"gen_rpm":6,"max_input_tokens":8000,"weave_max":0,
 "images_per_day":2,"image_hd":false,"file_max_bytes":10485760,"file_max_pages":30,"docs_per_day":2,
 "uploads_per_hour":5,"agent_cap":1,"agent_tiers":["lite"],"device_cap":2,"history_retention_days":90,
 "free_allowance_mc":40000}
```
Seed values per plan come from 00 §5. `0` means "not allowed" and `-1` means "unbounded within fair use", which **Compute maps to a configured hard cap**. Nothing is truly unlimited.

**Override:** `{scope: workspace|user, key (a jsonb key above), value jsonb, expires_at, reason, created_by}`.

## 4. Ports & contracts
```go
// Facade
func (s *Service) For(ctx context.Context, p principal.Principal) (Set, error)                 // canonical
func (s *Service) DeviceCap(ctx context.Context, userID uuid.UUID) (int, error)                // addition: auth.DeviceCapProvider
func (s *Service) SetOverride(ctx context.Context, o Override, actor uuid.UUID) error            // admin; audited; publishes invalidation
func (s *Service) RemoveOverride(ctx context.Context, id uuid.UUID, actor uuid.UUID) error

// Helper checks on Set (return apperr; used by chat, gateway, image, document, agent, file)
func (s Set) AllowsTier(tier string) error             // plan.model_not_allowed {required_plan}
func (s Set) AllowsInput(tokens int) error             // plan.limit_exceeded {limit:"max_input_tokens"}
func (s Set) AllowsWeave(n int) error                  // plan.limit_exceeded {limit:"weave_max"}
func (s Set) AllowsFile(bytes int64, pages int) error  // plan.limit_exceeded {limit:"file_max_bytes"|"file_max_pages"}
func (s Set) AllowsAgentCount(current int) error       // plan.limit_exceeded {limit:"agent_cap"}
func (s Set) AllowsAgentTier(tier string) error
func (s Set) AllowsImage(hd bool) error

// Consumer ports (wired in internal/app with thin adapters; primitives only)
type PlanResolver interface{ ActivePlanID(ctx context.Context, workspaceID uuid.UUID) (string, error) } // adapter over subscription.Service.Current; "bronze" when none
type PlanSource   interface{ Plan(ctx context.Context, id string) (catalog.Plan, error) }                 // catalog (entitlement → catalog edge)
type StrikeSource interface{ Restriction(ctx context.Context, userID uuid.UUID) (until time.Time, level int, err error) } // adapter over moderation
type TopupBalance interface{ TopupMC(ctx context.Context, workspaceID uuid.UUID) (credits.MC, error) }  // adapter over credit.Wallet buckets
type OverrideRepo interface{ Active(ctx context.Context, workspaceID, userID uuid.UUID) ([]Override, error) }
type PaymentHolds interface{ Active(ctx context.Context, workspaceID uuid.UUID) (bool, error) }          // adapter over payment_holds (chargeback), payment SPEC §5.7

// infra/guard_limits.go — implements platform/guard.LimitsProvider
func (g *GuardLimits) Limits(ctx context.Context, p principal.Principal) (guard.Limits, error)
// → guard.Limits{GenRPM: set.GenRPM, MaxConcurrent: set.MaxConcurrent, Class: guard.PriorityPaidGen | guard.PriorityFreeGen}
```

## 5. Use-cases
**For(p)**: cache lookup on key `(p.WorkspaceID, p.UserID, p.RiskTier)`. On a miss, singleflight runs `Compute`:
1. `planID = PlanResolver.ActivePlanID(ws)` → `PlanSource.Plan(planID).Entitlements` → base `Set`. `Paid = planID != "bronze"`.
2. Apply **overrides**: workspace scope, then user scope. Unexpired only, replaced key by key.
3. Apply **risk tier** (`p.RiskTier`):
   - `limited` → `FreeAllowanceEligible=false`, `GenRPM = ceil(GenRPM/2)`.
   - On Bronze: `ImagesPerDay=0`, `UploadsPerHour=min(UploadsPerHour,2)` (BE-AB-01/02).
   - `standard` / `trusted` → `FreeAllowanceEligible = (plan=="bronze" && tier=="trusted")`.
4. Apply **strikes**: `StrikeSource.Restriction`. If `until > now` (00 §8 ladder):
   - `Restricted=true`, `RestrictedUntil=until`, `Tiers=TierLite`, `ImagesPerDay=0`, `WeaveMax=0`, `AgentTiers=TierLite`.
   - `level ≥ 3` (suspension) is enforced by `user.status`, not here.
4b. Apply **payment holds**: if `PaymentHolds.Active(ws)` (an uncleared chargeback hold), paid features are restricted: entitlements fall back to the Bronze tier's values (top-up D-11 unlock disabled) until an admin clears the hold (BE-AB-07). Invalidation: payment publishes `entitlement` / `ws:{id}` when a hold is created or cleared.
5. **D-11** (flag `free_topup_unlocks_standard`, default on): if `plan=="bronze"` and `TopupMC > 0`, then `Tiers |= TierStandard` (never Frontier) and `Upstreams |= openrouter`. Pay-as-you-go top-up credits fund the OpenRouter cost. This D-11 path is the only way Bronze traffic can reach OpenRouter.
6. **Upstreams:** `Set.Upstreams` comes from `plan.entitlements.upstreams` (Bronze = `{huggingface}`). `AllowsModel(m)` requires `m.Upstream ∈ Upstreams`, in addition to the tier check. The gateway enforces it again.
6. Clamp `-1` values to `ENT_HARD_CAP_*`.

**DeviceCap(userID):**
- Resolves the user's personal workspace plan (via `PlanResolver` on the personal workspace from `workspace.Personal`).
- Overrides apply. Not cached separately: it uses the same cache key with risk tier `standard`.

**SetOverride / RemoveOverride:**
- Tx: upsert the row, then `audit.WriteTx`.
- After commit: `Invalidator.Publish("entitlement", "ws:{id}" | "user:{id}")`.

## 6. Transport
N/A. There are no public routes:
- The app gets plan entitlements from `GET /v1/plans` (catalog).
- Effective limits for UI pre-checks come from `GET /v1/config` (`remoteconfig.LimitsSource` is adapted over `For`).
- Admin routes live in the `admin` module.

## 7. Persistence
- **Addition:** `entitlement_overrides(id uuid pk, workspace_id uuid, user_id uuid null, key text, value jsonb, expires_at timestamptz null, reason text not null, created_by uuid not null, created_at timestamptz)`.
  - `CHECK (key IN (<jsonb schema keys>))`
  - Index `(workspace_id) WHERE expires_at IS NULL OR expires_at > now()` (rewritten as a partial index on `expires_at IS NULL` plus a range filter at query time).
  - Index `(user_id) WHERE user_id IS NOT NULL`.

```sql
SELECT key, value, user_id FROM app.entitlement_overrides
WHERE workspace_id = $1 AND (user_id IS NULL OR user_id = $2) AND (expires_at IS NULL OR expires_at > now())
ORDER BY (user_id IS NOT NULL), created_at;   -- workspace scope first, user scope last (wins)
```

## 8. Jobs
N/A. Expiry is evaluated at read time, and cached Sets expire within TTL.

## 9. Concurrency & performance
- **Hot path:** `For` is called on every generation, upload, and agent run, and by `guard` on every `gen` request.
  - Cache hit p99 < 5 µs, zero allocations (value-typed `Set` copied out).
  - **Zero DB reads in the hot path** (01 §4.11).
- **Cache:** otter, capacity 200k, TTL `ENT_CACHE_TTL` (60 s) with ±10% jitter, so expiries don't stampede.
- **Invalidation** (`Invalidator.Subscribe("entitlement", …)`):

  | Key | Effect | Published by |
  |-----|--------|--------------|
  | `ws:{id}` | Drop all entries for the workspace | subscription (plan change), credit (top-up fulfilled or top-up bucket reaches 0), admin (overrides) |
  | `user:{id}` | Drop the user's entries | moderation (strike change), admin |
  | `*` | Flush all | catalog (plan entitlement edit) |

- On a miss, the dependent reads (plan, overrides, strikes, top-up) run **in parallel** via `errgroup`. Budget < 8 ms p95.
- If a source errors on a miss, fall back to the previous cached value when one exists (stale-if-error up to 5 min). Otherwise return a conservative **Bronze+limited** `Set` and increment `entitlement_degraded_total`. Never fail open to paid limits.

## 10. Security & abuse
- Enforces BE-AB-01/02/03/04 limits as data. Strike restrictions apply within ≤ 1 s, via pub/sub.
- Degraded mode fails **closed** (Bronze+limited).
- Overrides need an admin permission (`entitlements:write`), a reason, and an audit entry. Override values are validated against the schema with min/max bounds.

## 11. Config
| Key | Default |
|-----|---------|
| `ENT_CACHE_TTL` | `60s` |
| `ENT_STALE_IF_ERROR` | `5m` |
| `ENT_HARD_CAP_GEN_RPM` / `_CONCURRENT` / `_AGENTS` / `_IMAGES_PER_DAY` | `120` / `8` / `500` / `500` |
| Flag `free_topup_unlocks_standard` (remoteconfig) | `true` |

## 12. Observability
- **Metrics:**
  - `entitlement_lookup_total{cache=hit|miss|stale}`
  - `entitlement_compute_seconds`
  - `entitlement_degraded_total`
  - `entitlement_invalidations_total{topic_key_kind}`
  - `entitlement_overrides_active` (gauge, nightly)
- **Span** `entitlement.compute` (misses only), with attributes `plan` and `risk_tier`. No user ID in attributes.

## 13. Tests & acceptance checklist
- [ ] `Compute` table tests cover every plan × risk tier × strike × override × D-11 combination, with golden outputs.
- [ ] Bronze + `limited` → `FreeAllowanceEligible=false`, `ImagesPerDay=0`, halved RPM.
- [ ] Active strike → `AllowsTier("standard")` returns `plan.model_not_allowed`.
- [ ] Bronze + top-up > 0 → `AllowsTier("standard")` OK and `AllowsTier("frontier")` fails.
- [ ] A `-1` value in plan jsonb is clamped to the hard cap. An unknown jsonb key fails plan load.
- [ ] The cache hit benchmark shows 0 allocs/op. 1,000 concurrent misses for one key → 1 compute (singleflight).
- [ ] Publishing `ws:{id}` on instance A drops the cache on instance B within 1 s.
- [ ] When the plan source errors with no cache → Bronze+limited Set returned and the degraded metric is incremented.
- [ ] `GuardLimits.Limits` maps paid/free to the correct guard priority class.
