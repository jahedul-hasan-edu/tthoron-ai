# internal/app + cmd + internal/config — Implementation Spec

> Folders: `backend/internal/app/`, `backend/cmd/{api,worker,migrate}/`, `backend/internal/config/` · Parent: 01 §2.1, §7.8, §15 · Backlog: BE-002, BE-003 · Status: Draft v0.1

## 1. Purpose & boundaries

**Owns:**
- The **composition root**: constructing every platform adapter and module, and wiring implementations to ports (backend/SPEC §4–§5).
- Process lifecycle and graceful shutdown.
- The three binaries.
- The typed configuration, validated at boot.

**Does NOT own:**
- Business logic.
- Route definitions (modules register their own via `Register(*httpx.Router)`).
- Job workers (modules expose `Jobs() []queue.JobDef`).
- Middleware internals (`platform/httpx`).

`cmd/*/main.go` contains **only**: parse flags, `config.Load()`, `app.New…(cfg)`, `Run(ctx)`, exit code.

## 2. Files to create

```
backend/cmd/api/main.go            # signal.NotifyContext(SIGINT,SIGTERM) → app.NewAPI(cfg).Run(ctx)
backend/cmd/worker/main.go         # → app.NewWorker(cfg).Run(ctx)
backend/cmd/migrate/main.go        # goose up/down/status/redo; --dry-run; exits non-zero on failure
backend/internal/config/config.go  # Config struct (§11), Load() from env + secret refs, Validate()
backend/internal/config/secrets.go # SecretSource port + adapters (AWS SM / GCP SM / Vault / file for local), hot-reload watcher
backend/internal/app/platform.go   # buildPlatform(cfg) → *Platform (db, redis, queue, storage, obs, integrity, messaging, guard)
backend/internal/app/modules.go    # buildModules(p *Platform) → *Modules (constructs all modules with Deps, wires ports)
backend/internal/app/api.go        # APIApp: HTTP servers (public + admin/internal), generation drain, lifecycle
backend/internal/app/worker.go     # WorkerApp: River client with all JobDefs, periodic jobs, lifecycle
backend/internal/app/lifecycle.go  # Runner (errgroup), readiness flag, shutdown sequence (§5.3)
backend/internal/app/boot_test.go  # wiring smoke test, RouteSpec dump, job registry uniqueness
```

## 3. Domain model

```go
type Platform struct {
    Cfg       config.Config
    Clock     clock.Clock
    Obs       *observability.Obs          // logger, metrics registry, tracer provider, profiler
    PG        *pgxpool.Pool               // single pool (01 §8.1)
    DB        *gorm.DB                    // GORM over stdlib.OpenDBFromPool(PG)
    Tx        db.TxManager
    Redis     *redis.Client
    Streams   struct{ Pub redisx.StreamPublisher; Read redisx.StreamReader }
    Inval     redisx.Invalidator
    Queue     *queue.Client               // River client (insert-only in api; workers in worker)
    Storage   *storage.Service
    Integrity *integrity.Verifier
    SMS       messaging.SMSSender; Email messaging.EmailSender; Push messaging.PushSender
    Guard     *guard.Guard
}
type Modules struct { Auth *auth.Module; User *user.Module; Workspace *workspace.Module; Catalog *catalog.Module
    Entitlement *entitlement.Module; Gateway *gateway.Module; Moderation *moderation.Module; Credit *credit.Module
    Payment *payment.Module; Subscription *subscription.Module; Usage *usage.Module; File *file.Module
    Generation *generation.Module; Chat *chat.Module; Agent *agent.Module; Document *document.Module
    Image *image.Module; Notification *notification.Module; RemoteConfig *remoteconfig.Module; Admin *admin.Module }
```

Readiness is an `atomic.Bool`, set true only after: DB ping, Redis ping, catalog snapshot loaded, provider connections pre-warmed (01 §4.5), and the River client started (worker).

## 4. Ports & contracts

**Wiring order.** Each module is constructed once, as `<mod>.New(<mod>.Deps{…})`, in this order:

| # | Construct | Deps (from Platform / earlier modules) | Port bindings performed here |
|---|-----------|----------------------------------------|------------------------------|
| 1 | Platform (§3) | cfg | — |
| 2 | `user`, `workspace`, `catalog`, `remoteconfig` | DB, Tx, Inval, Clock | — |
| 3 | `credit`, `usage`, `file`, `moderation`, `notification` | DB, Tx, Queue, Storage, Push | — |
| 4 | `payment` | DB, Tx, Queue, gateways (config) | `Fulfillers: []payment.Fulfiller{credit.App(), subscription.App()}` is filled in step 6 (late-bound slice) |
| 5 | `auth` | user, workspace, Redis, SMS, Email, Integrity | — |
| 5 | `entitlement` | catalog, workspace, subscription (read), Redis, Inval | **`guard.SetLimitsProvider(entitlement.App())`** (implements backend/SPEC §5 `LimitsProvider`) |
| 5 | `gateway` | catalog, key secrets, Clock | — |
| 6 | `subscription` | payment(domain), credit, catalog, Queue | `payment.RegisterFulfiller(subscription.App())`, `payment.RegisterFulfiller(credit.TopupFulfiller())` |
| 6 | `document` | file, gateway.Router (Embed), credit | — |
| 7 | `generation` | gateway.Router, credit, moderation, usage, catalog, Streams, Tx, Queue | `ContextBuilder`, `Finalizer`, `ToolRuntime` are set in step 9 (setter injection before `Run`) |
| 8 | `agent` | generation(domain), file, document, gateway, Storage | — |
| 8 | `image` | generation(domain), gateway, credit, moderation, file, Storage, Queue | — |
| 9 | `chat` | generation.Manager, agent(domain), file, catalog, entitlement, Tx, Queue | **`generation.Bind(chat.ContextBuilder(), chat.Finalizer(), agent.ToolRuntime())`** |
| 10 | `admin` | all module facades | — |

**Rules:**
- **Late binding is limited to `generation.Bind(...)` and `payment.RegisterFulfiller(...)`.** Both panic if called after `Run` starts.
- `boot_test.go` asserts every port is bound.
- A module never receives another module's `*Module`. It receives only the facade interface it declared in its own `domain` (BE-STD-02). Adapters between facade method sets and consumer ports are written inline here when signatures differ.

**Routers:**
- `public := httpx.NewRouter(cfg.HTTP, p.Guard, p.Obs, authVerifier=Auth.App())`, with each module's `Register(public)`.
- `admin := httpx.NewAdminRouter(cfg.Admin, …)`, with `Admin.Register(admin)`.
- `internalMux` serves `/healthz`, `/readyz`, `/metrics`, and `/debug/pprof/*` on `OPS_ADDR` (`:9091`), **never** on `HTTP_ADDR` or `ADMIN_ADDR`.

## 5. Use-cases

### 5.1 Binaries

| Binary | Runs | Must not run |
|--------|------|--------------|
| `api` | Public HTTP server, admin listener (if `ADMIN_ENABLED`), internal ops mux, Generation Manager, River **insert-only** client, cache invalidation subscribers, provider connection pre-warm | River workers, periodic jobs |
| `worker` | River client with all `Modules.*.Jobs()` (queues and sizes per 01 §7.2), periodic jobs (backend/SPEC §7), internal ops mux | Public HTTP |
| `migrate` | goose against `DB_MIGRATOR_DSN` (role `app_migrator`), commands `up`, `up-to N`, `down 1`, `status`, `validate` | Anything else |

### 5.2 Startup sequence (api)

1. `config.Load()` → `Validate()`. On failure, exit 2 with every error listed.
2. `observability.Init` (logger first, so all later failures are logged).
3. `buildPlatform`. DB and Redis connect with a 10 s timeout and 3 retries.
4. `buildModules`, then the bind assertions.
5. Warm-up: `catalog.Snapshot`, `remoteconfig` load, `gateway.Prewarm(ctx)` (TLS + HTTP/2 to each provider host).
6. Start servers. Set `ready=true`.

### 5.3 Graceful shutdown (01 §7.8, `api`)

```
SIGTERM → ctx cancelled
 t+0     ready=false (/readyz → 503)
 t+0…10s sleep cfg.Shutdown.LBDeregister (default 10s)
 t+10    public.Shutdown(ctx 15s)         // stops accepting; waits non-SSE requests
         generation.Drain(ctx 90s)         // sends `reconnect` to SSE clients, lets running gens finish,
                                           // marks remaining `interrupted`, settles partials
 t≤115   flush: usage/analytics batchers, Streams publisher, tracer, profiler
         close: queue client → redis → gorm/pgxpool
 exit 0 (or 1 if any step errored)
```

For `worker`:
1. `ready=false`.
2. River `StopAndCancel` after `Shutdown.WorkerSoft` (default 60 s), so in-flight jobs finish or are retried by River.
3. Close pools.

### 5.4 Lifecycle

- `Runner` wraps `errgroup.WithContext`. Every long-running component implements `Run(ctx) error`.
- The first non-nil error cancels all components and triggers the shutdown sequence.
- Panics inside components are recovered, logged with a stack trace, counted (`app_component_panics_total{component}`), and returned as errors.

## 6. Transport

| Listener | Addr (default) | Content |
|----------|----------------|---------|
| Public | `HTTP_ADDR=:8080` | `/v1/*`, `/webhooks/*` |
| Admin | `ADMIN_ADDR=:9090` | `/admin/v1/*` only (VPN/zero-trust only; enabled by `ADMIN_ENABLED`) |
| Ops | `OPS_ADDR=:9091` | `/healthz` (process alive), `/readyz` (ready flag + DB/Redis ping cached 2 s), `/metrics`, `/debug/pprof/*` |

## 7. Persistence

N/A. This package opens pools (via `platform/db`) and owns no tables.

## 8. Jobs

The `worker` registers `JobDef`s from all modules. `boot_test` asserts:
- kinds are unique
- every kind in backend/SPEC §7 is registered
- each queue exists with the configured `MaxWorkers`

## 9. Concurrency & performance

- One pgxpool per process (01 §8.1). `DB_MAX_CONNS` defaults: api 6, worker 8 (2 vCPU).
- `GOMEMLIMIT` and `GOGC` are read by the runtime from the environment. `config.Validate` warns if `GOMEMLIMIT` is unset in non-local environments.
- `runtime/debug.SetGCPercent` is never called in code. Tuning happens via env, guided by profiles.
- `GOMAXPROCS` is set from the cgroup CPU quota (Go ≥ 1.25 does this natively; otherwise via `automaxprocs`).

## 10. Security & abuse

- Secrets are loaded only through `SecretSource` by reference (`*_SECRET_REF`). Raw secret values in env are rejected when `APP_ENV=prod`.
- `Config.String()` / `slog.LogValuer` redacts every field tagged `secret:"true"`.
- The ops listener binds to the pod IP only. NetworkPolicy blocks it from the LB (deploy spec).
- Hot reload: the secrets watcher (default every 5 min) swaps provider keys, gateway credentials, and JWT keysets atomically (`atomic.Pointer`). JWT reload keeps old `kid`s until `exp + 15 min`.

## 11. Config

```go
type Config struct {
    Env            string        `env:"APP_ENV" default:"local" validate:"oneof=local dev staging prod"`
    HTTP           struct{ Addr string `env:"HTTP_ADDR" default:":8080"`; TrustedProxies []string `env:"HTTP_TRUSTED_PROXIES"`
                           MaxInflight int `env:"HTTP_MAX_INFLIGHT" default:"2000"`; MaxSSE int `env:"HTTP_MAX_SSE" default:"6000"` }
    OpsAddr        string        `env:"OPS_ADDR" default:":9091"`            // ops mux: health, metrics, pprof
    AdminAPI       struct{ Enabled bool `env:"ADMIN_ENABLED" default:"false"`; Addr string `env:"ADMIN_ADDR" default:":9090"` // admin API only
                           OIDCIssuer, OIDCClientID string; OIDCSecretRef string `secret:"true"` }
    DB             struct{ DSNRef string `env:"DB_DSN" secret:"true" validate:"required"`; MaxConns int32 `env:"DB_MAX_CONNS" default:"6"`
                           DirectConn bool `env:"DB_DIRECT_CONN" default:"true"`; ReplicaDSNRef string `env:"DB_REPLICA_DSN" secret:"true"`
                           MigratorDSNRef string `env:"DB_MIGRATOR_DSN" secret:"true"` }
    RedisURLRef    string        `env:"REDIS_URL" secret:"true" validate:"required"`
    S3             struct{ Endpoint, Region string; BucketUploads string `env:"S3_BUCKET_UPLOADS"`; BucketMedia string `env:"S3_BUCKET_MEDIA"`
                           BucketExports string `env:"S3_BUCKET_EXPORTS"`; CredsRef string `secret:"true"`; CDNBaseURL string
                           CDNSigningKeyRef string `env:"CDN_SIGNING_KEY" secret:"true"` }
    JWT            struct{ ActiveKID string `env:"JWT_ACTIVE_KID" validate:"required"`; KeysRef string `env:"JWT_KEYS_SECRET_REF" secret:"true"`
                           Issuer string `default:"https://api.<domain>"`; Audience string `default:"tthoron-app"`; AccessTTL time.Duration `default:"15m"` }
    OTP            struct{ PepperRef string `secret:"true"`; TTL time.Duration `default:"5m"`; MaxAttempts int `default:"5"`; AllowedCC []string `default:"+880"` }
    OpenRouter     OpenRouterCfg // OPENROUTER_BASE_URL, OPENROUTER_API_KEYS_SECRET_REF, OPENROUTER_DAILY_BUDGET_USD (500), OPENROUTER_MIN_BALANCE_USD (200), OPENROUTER_APP_TITLE / OPENROUTER_HTTP_REFERER (optional) — paid tiers
    HuggingFace    HFCfg         // HF_BASE_URL (https://router.huggingface.co/v1), HF_TOKEN_SECRET_REF, HF_MONTHLY_BUDGET_USD (300), HF_ENDPOINT_URLS (optional) — Bronze tier, embeddings, safety classifier
    Integrity      struct{ ProjectNumber int64 `env:"PLAY_INTEGRITY_PROJECT"`; PackageName string `default:"ai.tthoron.app"`; SACredsRef string `secret:"true"` }
    GoogleOAuth    struct{ ClientIDs []string `env:"GOOGLE_OAUTH_CLIENT_IDS" validate:"min=1"` }
    Pay            struct{ BkashRef, SSLCZRef, NagadRef string `secret:"true"`; Mode string `default:"sandbox" validate:"oneof=sandbox live"`
                           WebhookAllowCIDRs map[string][]string }
    SMS            struct{ Primary, Secondary string `env:"SMS_PRIMARY"/"SMS_SECONDARY"`; CredsRef string `secret:"true"`; DailyBudgetBDT int64 `default:"5000"` }
    Email          struct{ Provider string; CredsRef string `secret:"true"`; From string }
    FCM            struct{ SACredsRef string `secret:"true"`; ProjectID string }
    Obs            struct{ PyroscopeURL string `env:"PYROSCOPE_URL"`; OTLPEndpoint string `env:"OTEL_EXPORTER_OTLP_ENDPOINT"`
                           TraceSampleRatio float64 `default:"0.05"`; LogSuccessSample float64 `default:"0.1"` }
    Shutdown       struct{ LBDeregister time.Duration `default:"10s"`; HTTP time.Duration `default:"15s"`; GenDrain time.Duration `default:"90s"`
                           WorkerSoft time.Duration `default:"60s"` }
    Secrets        struct{ Backend string `default:"file" validate:"oneof=file aws gcp vault"`; ReloadEvery time.Duration `default:"5m"` }
}
```

**Validation rules:**
- `prod` requires `Secrets.Backend != file`, `Pay.Mode=live`, a non-empty `HTTP.TrustedProxies`, and `OTLPEndpoint`.
- `Shutdown.HTTP + GenDrain + LBDeregister` must be < 115 s (the pod has 120 s; see deploy).
- `DB.MaxConns × expected replicas` must be ≤ `DB_CONN_BUDGET` (if set).

## 12. Observability

- Metrics: `app_build_info{version,commit,pgo}` = 1, `app_ready` gauge, `app_component_panics_total{component}`, `app_shutdown_seconds{phase}`, `app_secret_reload_total{result}`.
- Logs: one structured `boot` line listing config (redacted), modules wired, and listeners. One `shutdown` line per phase with its duration.

## 13. Tests & acceptance checklist

- [ ] `boot_test`: builds api + worker graphs with fakes and asserts every port is bound, no nil deps, and unique job kinds.
- [ ] `boot_test`: dumps `RouteSpec`s for the API parity check (api/SPEC §13).
- [ ] Config: table tests for defaults, env override, prod validation failures, and secret redaction in logs.
- [ ] Shutdown: integration test with a fake provider (slow stream). SIGTERM → the client receives `reconnect`. The generation completes or is marked `interrupted` with a settled hold. Exit within 115 s.
- [ ] Readiness: `/readyz` is 503 until warm-up completes and 503 immediately on SIGTERM.
- [ ] `goleak.VerifyTestMain` passes for `internal/app` (no leaked goroutines after Run returns).
- [ ] `cmd/migrate validate` fails on a migration that is missing its down step or has an out-of-order version.
