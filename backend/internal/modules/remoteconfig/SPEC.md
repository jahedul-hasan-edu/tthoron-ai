# remoteconfig — Implementation Spec
> Folder: `backend/internal/modules/remoteconfig/` · Parent: 01 §4.19 (BE-CFG), §11.1 (L5), 02 §23 · Backlog: BE-120 · Status: Draft v0.1

## 1. Purpose & boundaries
**Owns:**
- `GET /v1/config`.
- Feature-flag storage and evaluation.
- Remote settings: minimum and latest app version, maintenance, hidden payment gateways, upload limits, certificate-pin metadata, legal links.
- Tables `feature_flags` (01) and `remote_settings` (addition).
- Hooks for the httpx maintenance and min-version gates.

**Does NOT own:**
- Per-user limits. These come from `entitlement` through the `LimitsSource` port.
- Admin UI and auth (the `admin` module calls this facade).
- Model and provider kill switches (`catalog`).

## 2. Files to create
```
remoteconfig/
├── module.go
├── domain/
│   ├── entities.go   # ClientConfig, Flag, FlagRules, Rule, Setting keys, MaintenanceState, PinSet
│   ├── ports.go      # FlagRepo, SettingRepo, LimitsSource
│   ├── eval.go       # pure rule evaluation + bucketing
│   └── errors.go
├── app/service.go    # ForClient, Flag, Maintenance, MinVersionCheck, GatewayEnabled, SetFlag, SetSetting
├── infra/ repo_gorm.go · snapshot.go (atomic snapshot + Invalidator) · metrics.go
└── transport/ dto.go · handler.go · routes.go
```

## 3. Domain model
```go
type ClientConfig struct {
    Flags               map[string]bool     `json:"flags"`
    MinSupportedVersion string              `json:"min_supported_version"` // semver
    LatestVersion       string              `json:"latest_version"`
    UpdateRequired      bool                `json:"update_required"`        // computed vs X-App-Version
    Maintenance         MaintenanceState    `json:"maintenance"`           // {active, until, message_key}
    HiddenGateways      []string            `json:"hidden_gateways"`       // e.g. ["nagad"]
    Upload              UploadLimits        `json:"upload"`                // {allowed_mime[], image_max_px, chunk_hint_bytes}
    Limits              *ClientLimits       `json:"limits,omitempty"`      // per principal; nil when anonymous
    Pins                PinSet              `json:"pins"`                  // {hosts[], spki_sha256[], expires_at}
    Links               map[string]string   `json:"links"`                 // terms, privacy, support, delete_account_web
    ServerTime          time.Time           `json:"server_time"`
}
type ClientLimits struct{ Plan string; Tiers []string; MaxInputTokens, WeaveMax, ImagesPerDay, FileMaxPages, DocsPerDay, AgentCap int; FileMaxBytes int64 }
type FlagRules struct{ Default bool `json:"default"`; Kill bool `json:"kill"`; Rules []Rule `json:"rules"` }
type Rule struct{ Plans []string `json:"plans,omitempty"`; RiskTiers []string `json:"risk_tiers,omitempty"`
    AppVersion *struct{ Min, Max string } `json:"app_version,omitempty"`; Percent *int `json:"percent,omitempty"`; Value bool `json:"value"` }
```

**Evaluation** (`eval.go`, pure):
1. `Kill` → `false`.
2. Rules in order. The first rule whose **every** present condition matches returns `Value`.
3. Otherwise `Default`.

**Conditions:**
- `Plans`: plan ∈ list.
- `RiskTiers`: tier ∈ list.
- `AppVersion`: semver in `[Min, Max]` inclusive. An absent bound is open.
- `Percent`: `fnv32a(flagKey + ":" + subjectID) % 100 < Percent`.
  - `subjectID` = user ID, or device install ID when anonymous.
  - If there is no subject, the percent condition never matches.

**Remote settings keys:**

| Key | Type |
|-----|------|
| `min_supported_version`, `latest_version` | semver string |
| `maintenance` | `{active, until, message_key}` |
| `hidden_gateways` | `[]string` |
| `upload` | UploadLimits |
| `pins` | PinSet |
| `links` | map |

## 4. Ports & contracts
```go
// Facade (backend/SPEC §5 canonical + additions)
func (s *Service) ForClient(ctx context.Context, p *principal.Principal, appVersion string) (ClientConfig, string /*etag*/, error) // canonical
func (s *Service) Flag(ctx context.Context, key string, p *principal.Principal, appVersion string) bool  // server-side flag checks
func (s *Service) Maintenance() MaintenanceState                                                       // httpx L5 gate (no ctx: snapshot read)
func (s *Service) MinVersionCheck(appVersion string) error                                             // apperr app.update_required (426)
func (s *Service) GatewayEnabled(gateway string) bool                                                  // payment adapter consults before intent creation
func (s *Service) SetFlag(ctx context.Context, key string, rules FlagRules, actor uuid.UUID) error      // admin; audited
func (s *Service) SetSetting(ctx context.Context, key string, value json.RawMessage, actor uuid.UUID) error

// Consumer port (adapter over entitlement.For, wired in internal/app)
type LimitsSource interface{ ClientLimits(ctx context.Context, p principal.Principal) (ClientLimits, error) }
```

**httpx integration** (platform/httpx hooks, injected at wiring):
- **Maintenance gate.** When `Maintenance().Active`, every route except `/v1/config`, `/v1/auth/refresh`, GETs of history, webhooks, and `GET /v1/payments/intents/{id}` returns `503 maintenance` with `Retry-After` = `until - now` (min 60 s).
- **Version gate.** If `X-App-Version` < `min_supported_version`, every route except `/v1/config` returns `426 app.update_required`.

## 5. Use-cases
**ForClient(p, appVersion):**
1. Read the global snapshot via `atomic.Pointer[snapshot]`, holding parsed flags and settings.
2. Evaluate every client-visible flag. Flags whose key starts with `server.` are never sent to clients.
3. If `p != nil`, attach `LimitsSource.ClientLimits`.
4. `UpdateRequired = semver(appVersion) < MinSupportedVersion`. An unparsable version is treated as `0.0.0`, so the update prompt shows.
5. Serialize to canonical JSON (sorted map keys, `ServerTime` excluded from the hash).
6. `etag = "\"" + hex(sha256(body)[:16]) + "\""`.
7. If it matches `If-None-Match`, return 304.

**SetFlag / SetSetting (admin):**
1. Validate:
   - `percent` 0–100.
   - Plan and risk-tier values from known sets.
   - Semvers parse.
   - `pins.spki_sha256` must contain ≥ 2 entries (current + backup, 02 §13).
   - `hidden_gateways` ⊂ known gateways.
2. Tx: upsert the row, then `audit.WriteTx`.
3. After commit: `Invalidator.Publish("remoteconfig", "*")`.

## 6. Transport
| Method | Path | Auth | RateClass | Idempotency | Timeout | Priority |
|--------|------|------|-----------|-------------|---------|----------|
| GET | `/v1/config` | **AuthOptional** *(httpx addition: parse the bearer if present, never reject)* | read (keyed by user, else device, else IP) | IdemNone | 2 s | Critical |

**Response headers:**
- `ETag`
- `Cache-Control: private, max-age=60`. This is per principal; a CDN must not cache it.

`/v1/config` is exempt from the version and maintenance gates.

## 7. Persistence
- `feature_flags(key text pk, rules jsonb, updated_at timestamptz)` (01), plus the **addition** `updated_by uuid`.
- **Addition:** `remote_settings(key text pk, value jsonb not null, updated_at timestamptz, updated_by uuid)`.
- Seeded by migration with:
  - `min_supported_version = "1.0.0"`
  - `maintenance.active = false`
  - `hidden_gateways = []`
  - `upload` defaults
  - `links`
- Full reload query, on boot and on invalidation:
  ```sql
  SELECT key, rules FROM app.feature_flags;
  SELECT key, value FROM app.remote_settings;
  ```

## 8. Jobs
N/A. A safety refresh of the snapshot also runs every 5 min in a background loop under the app `errgroup`.

## 9. Concurrency & performance
- **Snapshot** is an immutable struct swapped atomically. Readers never lock.
- Reload is triggered by `Invalidator.Subscribe("remoteconfig")`, the 5-min ticker, or boot. Reloads are coalesced with singleflight.
- `ForClient` budget: p95 < 1 ms on the server, excluding `LimitsSource`, which is an entitlement cache hit (~µs).
- Response < 4 KB. gzip applies above 1 KB (01 §6.1).
- `Maintenance()` and `MinVersionCheck()` are on **every** request path: allocation-free, plus one semver compare. The parsed min version is cached in the snapshot, and parsed app versions are cached in a 1k-entry LRU.
- If the DB is down at boot, start with the compiled-in defaults (maintenance off, min `1.0.0`), log at ERROR, and retry with backoff.

## 10. Security & abuse
- `server.*` flags are never serialized to clients. Settings never carry secrets.
- Pin metadata is public by nature. Pin changes require ≥ 2 pins, which prevents bricking clients.
- Flags and settings writes need admin permission `flags:write`, are audited, and propagate within 1 s.
- Percent bucketing is deterministic, so a client cannot re-roll it by refetching.

## 11. Config
| Key | Default |
|-----|---------|
| `RC_SNAPSHOT_REFRESH` | `5m` |
| `RC_CLIENT_MAX_AGE` | `60s` |
| `RC_KNOWN_GATEWAYS` | `bkash,sslcommerz,nagad,playbilling` |

## 12. Observability
- **Metrics:**
  - `remoteconfig_requests_total{result=200|304}`
  - `remoteconfig_reload_total{trigger}`, `remoteconfig_reload_errors_total`
  - `remoteconfig_maintenance_active` (gauge)
  - `http_update_required_total` (from the version gate)
- Log on every flag or setting change with key and actor (values for flags; settings values redacted only for `pins`).

## 13. Tests & acceptance checklist
- [ ] Eval table tests: kill overrides everything, first-match wins, all conditions must match, open semver bounds work, percent bucketing is stable across calls and roughly uniform (±2% over 100k IDs).
- [ ] Anonymous request (no bearer) → 200 with `limits` omitted. An invalid bearer is ignored, not 401.
- [ ] Same content → same ETag. `If-None-Match` → 304 with an empty body.
- [ ] Old `X-App-Version` → `/v1/config` 200 with `update_required=true`. Other routes → 426.
- [ ] Maintenance on → generation POST 503 with `Retry-After`. `/v1/config` and `/auth/refresh` still served.
- [ ] Setting a flag on instance A is visible on instance B within 1 s.
- [ ] `server.` flag absent from the client payload.
- [ ] Pins update with 1 SPKI → `validation.failed`.
- [ ] Boot with the DB down → defaults served and no panic.

## Abuse hardening (from docs/specs/03-abuse-hardening.md)

- Kill switches per route, feature, model, upstream, gateway, plan and the free tier; a single admin with the killswitch permission can disable; re-enable needs dual approval; propagation < 2 s. Canonical matrix row: 03 §3; bounds: 03 §7.

