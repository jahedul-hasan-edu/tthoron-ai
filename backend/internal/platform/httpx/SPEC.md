# platform/httpx — Implementation Spec

> Folder: `backend/internal/platform/httpx/` · Parent: 01 §6.1, §6.3, §6.4, §7.7, §7.8 · Backlog: BE-003, BE-007 · Status: Draft v0.1

## 1. Purpose & boundaries

**Owns:** the three HTTP listeners (public, admin, ops); `Router` + `RouteSpec` (registration and boot validation); the middleware chain; problem+json rendering from `apperr`; `StreamSSE`; idempotency middleware; response compression; trusted-proxy client-IP resolution; drain state.

**Does NOT own:**
- Token verification — injected `Authenticator`, implemented by `auth.Service`.
- Admission decisions — `platform/guard`.
- Plan limits — `guard.LimitsProvider`.
- Business handlers — modules' `transport/`.
- Webhook signature checks — `payment` handlers. httpx only enforces source-IP allowlists.

## 2. Files to create

```
httpx/
├── server.go               # NewServer(kind ServerKind, cfg, h http.Handler) *http.Server; Run/Shutdown; h2c switch
├── router.go               # Router{engine *gin.Engine; specs []RouteSpec}; Handle; Validate; Inventory
├── routespec.go            # RouteSpec, AuthMode, IdemMode, Priority alias, Streaming sentinel, class defaults
├── chain.go                # builds the middleware chain per RouteSpec (order §5.1)
├── mw_requestid.go         # X-Request-Id accept/generate (UUIDv7), echo
├── mw_recover.go           # panic → 500 internal, stack logged, metric
├── mw_ingress.go           # guard.Ingress TryAcquire (non-SSE vs SSE kinds)
├── mw_otel.go              # otelgin wrapper; span name = METHOD + route template
├── mw_log.go               # access log via observability logger (sampled)
├── mw_auth.go              # AuthMode handling + Gates (version, maintenance) + device binding
├── mw_admit.go             # guard.Admit; RateLimit headers; lease into ctx
├── mw_bodylimit.go         # http.MaxBytesReader per class
├── mw_timeout.go           # context deadline per RouteSpec/class
├── mw_idempotency.go       # IdemRedis / IdemPostgres flows (§5.4)
├── idem_redis.go           # Redis store
├── idem_pg.go              # Postgres store (app.idempotency_keys)
├── problem.go              # apperr → problem+json; mapping table (§3.3)
├── bind.go                 # BindJSON[T] with validator → validation.failed field errors
├── respond.go              # JSON, NoContent, ETag/If-None-Match helpers, no-store headers
├── sse.go                  # StreamSSE, SSEOptions, pooled writer
├── compress.go             # gzip (klauspost gzhttp) for JSON ≥ 1 KB; never SSE
├── clientip.go             # SetTrustedProxies / TrustedPlatform config
├── drain.go                # Drainer: state, Ready(), Drain() broadcast to SSE writers
├── ops.go                  # ops mux: /healthz /readyz /metrics /debug/pprof/* (mounts observability)
└── metrics.go
```

## 3. Domain model

### 3.1 RouteSpec (canonical, backend/SPEC §8; additions marked ✚)

```go
type AuthMode uint8
const ( AuthRequired AuthMode = iota; AuthNone; AuthWebhook; AuthAdmin; AuthOptional /* ✚ parse if present, e.g. GET /v1/config */ )
type IdemMode uint8
const ( IdemNone IdemMode = iota; IdemRedis; IdemPostgres )
type Priority = guard.Priority  // Critical | Gen | Normal | Background (re-exported consts below)
const ( Critical = guard.PriorityCritical; Gen = guard.PriorityGen; Normal = guard.PriorityNormal; Background = guard.PriorityBackground )
const Streaming time.Duration = -1 // Timeout sentinel: no request deadline, SSE write-deadline handling

type RouteSpec struct {
    Method, Path string; Auth AuthMode; RateClass string; Idempotency IdemMode
    Timeout time.Duration; Priority Priority; Permission string
}
func (r *Router) Handle(spec RouteSpec, h gin.HandlerFunc)
func (r *Router) Validate() error          // ✚ called once before Serve; aggregated errors
func (r *Router) Inventory() []RouteSpec    // ✚ for OpenAPI drift test + `api --print-routes`
```

### 3.2 Class defaults (applied when `Timeout == 0`)

| RateClass | Timeout | Body limit | Required Idempotency (POST) |
|-----------|---------|-----------|------------------------------|
| `read` | 5 s | — | — |
| `write` | 5 s | 256 KB | optional |
| `auth`, `auth-otp` | 5 s | 16 KB | — |
| `gen` | `Streaming` (SSE) / 5 s (JSON 202) | 256 KB | **IdemRedis** |
| `upload` | 5 s | 16 KB | IdemRedis on `/files/uploads` |
| `pay` | 20 s (gateway call ≤ 15 s) | 32 KB | **IdemPostgres** |
| `events` | 5 s | 128 KB | — |
| `webhook` | 15 s | 64 KB | — (gateway event IDs dedupe in `payment`) |

Per-route overrides are allowed, e.g. `/v1/estimate` uses 2 s.

### 3.3 Problem mapping (single table; source 01 §6.4)

| `apperr.Code` | Status | Retry headers | Notes |
|---------------|--------|---------------|-------|
| `validation.failed` | 400 (413 when body too large) | — | `errors:[{field,rule}]` |
| `auth.invalid`, `auth.expired`, `auth.reuse_detected` | 401 | — | `WWW-Authenticate: Bearer error="invalid_token"` |
| `auth.otp_invalid` / `auth.otp_locked` | 400 / 429 | `Retry-After` on locked | |
| `integrity.failed` | 403 | — | |
| `plan.model_not_allowed`, `plan.limit_exceeded` | 403 | — | `required_plan` meta |
| `credits.insufficient` | 402 | — | `required_mc`, `available_mc` |
| `not_found` | 404 | — | Also used for authz failures |
| `conflict.idempotency`, `conflict.state` | 409 | `Retry-After: 1` on in-progress | |
| `moderation.blocked` | 422 | — | `category` |
| `rate_limited`, `concurrency_limited` | 429 | `Retry-After` + RateLimit headers | |
| `app.update_required` | 426 | — | |
| `provider.unavailable`, `provider.timeout`, `overloaded`, `maintenance` | 503 | `Retry-After` | |
| *(non-apperr error)* | 500 `internal` | — | Logged with stack; detail never leaked |

- Body: `{type, title, status, code, detail, request_id, ...meta}`. `type = https://docs.<domain>/errors/<code>`.
- `title` is localized from `Accept-Language` (`en`/`bn`) through a static catalog in `problem.go`.
- `context.DeadlineExceeded` → `overloaded` (503, `Retry-After: 1`). `context.Canceled` (client gone) → no body written, status 499 recorded only in metrics and logs.

## 4. Ports & contracts

```go
type Authenticator interface{ VerifyAccess(ctx context.Context, raw string) (principal.Principal, error) }      // auth.Service
type AdminAuthenticator interface{ VerifyAdmin(ctx context.Context, r *http.Request) (AdminPrincipal, error) } // admin module
type AdminPrincipal struct{ AdminID uuid.UUID; Email string; Permissions map[string]bool }
type Gates interface{ MinSupportedVersion() semver.Version; Maintenance() bool }                               // remoteconfig (cached)
type WebhookAllowlist interface{ Allowed(routePath string, ip netip.Addr) bool }                              // config-driven
type RYWMarker interface{ MarkWrite(ctx context.Context, userID uuid.UUID) }                                    // platform/db (§5.3)
type IdemStore interface {
    Begin(ctx context.Context, uid uuid.UUID, key, route string, reqHash [32]byte) (IdemResult, error)
    Complete(ctx context.Context, uid uuid.UUID, key string, status int, body []byte, ref string) error
    Abort(ctx context.Context, uid uuid.UUID, key string) error
}
type IdemResult struct{ State IdemState /* New|InProgress|Replay|Conflict */; Status int; Body []byte; Ref string }
// SSE (canonical, backend/SPEC §5)
func StreamSSE(c *gin.Context, events <-chan sse.Event, opts SSEOptions) error
type SSEOptions struct{ CoalesceWindow time.Duration /*20ms*/; CoalesceBytes int /*1024*/; Heartbeat time.Duration /*15s*/;
    WriteTimeout time.Duration /*10s per flush*/; OnClose func(reason CloseReason) }
// Idempotent SSE replay helpers (✚)
func IdemReplayRef(ctx context.Context) (ref string, ok bool) // set when a gen POST replays: ref = generation_id
func IdemSetRef(ctx context.Context, ref string)               // handler records generation_id after Manager.Start
```

Consumed: `guard.Guard` (`Admit`, `Ingress`), `guard.LeaseFrom`/`TakeLease`, `observability` (logger, metrics, tracer), `principal.With`.

## 5. Use-cases

### 5.1 Middleware order (per request; built once per route in `chain.go`)

1. **request-id**: accept the inbound `X-Request-Id` if it is ≤ 64 chars `[A-Za-z0-9-]`, else generate a UUIDv7. Echo it back.
2. **recover**: `defer` recover → 500 `internal`, `http_panics_total++`, stack trace at error level.
3. **ingress limiter**: `guard.Ingress().TryAcquire(kind)`. The kind is `SSE` when `Timeout == Streaming`, else `Normal`. Critical routes bypass it. Reject → 503 `overloaded`, `Retry-After: 1`. Released in `defer`. For SSE, release happens when `StreamSSE` returns.
4. **OTel**: server span, `http.route` = template.
5. **slog**: access log after the handler (latency, status, bytes, code). Success sampled at 10%, warn/error always logged.
6. **auth** (with gates):
   - `AuthRequired`: parse `Authorization: Bearer`, call `VerifyAccess`. **`X-Device-Id` must equal `Principal.DeviceID`**, else 401 `auth.invalid`.
   - `AuthOptional`: same steps, but a missing header is allowed.
   - `AuthAdmin` (admin listener only): `VerifyAdmin` + `Permission` check. Missing permission → 404.
   - `AuthWebhook`: `WebhookAllowlist.Allowed` or 404.
   - Gates (all modes except Webhook/Admin):
     - `X-App-Version < MinSupportedVersion` → 426.
     - `Maintenance()` and the route is non-read and non-Critical → 503 `maintenance`.
7. **guard admission**: `guard.Admit(ctx, AdmitRequest{…})`, see guard §5.
   - Sets the `RateLimit-Policy` and `RateLimit` headers.
   - For `gen` POSTs it stores the `Lease` in ctx.
   - After the handler: `if l, ok := guard.LeaseFrom(ctx); ok && !taken { l.Release() }`.
8. **body limit**: `http.MaxBytesReader` (class §3.2). A `*http.MaxBytesError` from bind → 413.
9. **timeout**: `context.WithTimeout` unless `Streaming`. Handlers must honor ctx. The middleware does not write after a deadline if the handler already wrote headers.
10. **idempotency**: §5.4.

After the handler returns successfully (2xx) on a non-GET route with a principal: `RYWMarker.MarkWrite` (async-safe, 20 ms budget, errors ignored).

### 5.2 Boot validation (`Router.Validate`)

The router fails boot with aggregated errors if any of these hold:
- Missing or unknown `RateClass` (ops routes excepted).
- `AuthAdmin` without `Permission`, or an admin route registered on the public router (or vice versa).
- A POST in class `gen` without `IdemRedis`, or in class `pay` without `IdemPostgres`.
- `Streaming` on a route not in class `gen` (or on GET `/generations/{id}/stream`).
- `Priority == Critical` on a route not in {auth refresh, webhooks, payment verify}.
- Duplicate `Method+Path`, or a path that doesn't start with `/v1/`, `/admin/v1/`, or `/webhooks/`.

`Inventory()` feeds the OpenAPI drift test (owned by `api/`).

### 5.3 Client IP

- `engine.SetTrustedProxies(cfg.TrustedProxies)` with explicit edge/LB CIDRs; never `nil` (trust all) in prod. Boot fails if the list is empty and `APP_ENV=prod`.
- If `HTTP_TRUSTED_PLATFORM=cloudflare`, set `engine.TrustedPlatform = gin.PlatformCloudflare`.
- The `ClientIP()` result is parsed to `netip.Addr` once and stored in ctx.

### 5.4 Idempotency

- Key format: 16–64 chars `[A-Za-z0-9_-]`. Missing on a required route → 400 `validation.failed{field: Idempotency-Key}`.
- `reqHash = SHA-256(method ‖ route template ‖ raw body)`. The body is buffered by the body-limit reader; the cap is ≤ 256 KB.
- **IdemRedis** (gen, 24 h):
  - `SET idem:{uid}:{key} {h,st:"p"} NX EX 86400`.
  - On an existing key:
    - Hash mismatch → 409 `conflict.idempotency`.
    - `st:"p"` with no `ref` → 409 `conflict.state`, `Retry-After: 1`.
    - `ref` present (generation started) → set `IdemReplayRef` and call the handler. The handler **reattaches** (`generation.Attach` from event 0) instead of starting a new generation.
  - JSON responses (e.g. image 202) are stored (≤ 64 KB) and replayed byte-identical.
  - `Complete` writes `{h, st:"d", s:status, b:body, ref}` and keeps the TTL.
  - A 5xx before any write → `Abort` (DEL), so the client may retry.
- **IdemPostgres** (money, 48 h) on `app.idempotency_keys`:
  ```sql
  INSERT INTO app.idempotency_keys (user_id, key, route, request_hash, status, expires_at)
  VALUES ($1,$2,$3,$4,0, now()+interval '48 hours') ON CONFLICT DO NOTHING RETURNING status;
  -- 0 rows ⇒ SELECT request_hash, status, response FROM app.idempotency_keys WHERE user_id=$1 AND key=$2;
  --   hash ≠ → 409 conflict.idempotency; status=0 → 409 conflict.state; else replay (status, response)
  UPDATE app.idempotency_keys SET status=$3, response=$4 WHERE user_id=$1 AND key=$2;  -- after handler (2xx/4xx)
  DELETE FROM app.idempotency_keys WHERE user_id=$1 AND key=$2 AND status=0;            -- on 5xx (allow retry)
  ```
  These statements run **outside** the handler's business transaction (short autocommit statements). Expired rows are pruned by the `idempotency.prune` job (§8).

### 5.5 `StreamSSE` algorithm

1. Set headers:
   - `Content-Type: text/event-stream; charset=utf-8`
   - `Cache-Control: no-store`
   - `X-Accel-Buffering: no`
   - No `Content-Encoding`
   - 200 with an immediate flush
2. `rc := http.NewResponseController(w)`, then `rc.SetWriteDeadline(time.Time{})` to clear the server `WriteTimeout`.
3. Get a `bufio.Writer` (4 KB) from a `sync.Pool`. Loop on `select`:
   - `ev, ok := <-events`:
     - Channel closed → final flush, return `nil` (the producer closed it after `done`, or dropped a slow client → `CloseSlowClient`).
     - Otherwise encode `id: <ID>\nevent: <Name>\ndata: <Data>\n\n`. `Data` must be single-line JSON; if it contains `\n` it is split into multiple `data:` lines. `strconv.AppendUint` is used for the ID, giving zero allocations per event.
     - Flush **immediately** for `meta, error, done, usage, reconnect, tool, citation`.
     - Coalesce `delta`, `reasoning`, `image`: flush when the buffered bytes reach `CoalesceBytes` **or** the coalesce timer (armed on the first unflushed event, `CoalesceWindow`) fires.
   - Coalesce timer → flush.
   - Heartbeat ticker (reset on every flush): write `: hb\n\n`, then flush.
   - `<-drainer.C()`: write `event: reconnect\ndata: {"after_ms":<0–2000 jitter>}\n\n` **without an `id`**, so `Last-Event-ID` stays valid. Flush, return `nil`.
   - `<-c.Request.Context().Done()`: return `ctx.Err()`. **The generation is NOT cancelled** (detached ctx, 01 §2.3).
4. Every flush: `rc.SetWriteDeadline(now+WriteTimeout)`, then `bw.Flush()` and `rc.Flush()`. A write error or timeout → return `ErrSlowClient` (`sse_dropped_slow_total++`).

Coalescing is flush-level: event IDs stay 1:1 with producer events, so replay is exact. Merging text across events is the producer's concern.

## 6. Transport

| Listener | Addr | Routers |
|----------|------|---------|
| public | `HTTP_ADDR` (:8080) | `/v1/*`, `/webhooks/*` |
| admin | `ADMIN_ADDR` (:9090) | `/admin/v1/*` (CORS: admin console origin only) |
| ops | `OPS_ADDR` (:9091) ✚ | `/healthz` (process alive), `/readyz` (draining=false, DB ping 500 ms, River client started on worker; **Redis excluded**, see 01 §11 L4), `/metrics`, `/debug/pprof/*` |

`http.Server` settings (01 §7.7):
- `ReadHeaderTimeout 5s`, `ReadTimeout 30s`, `WriteTimeout 30s` (SSE clears it), `IdleTimeout 120s`, `MaxHeaderBytes 16<<10`.
- `ErrorLog` → slog bridge.
- Public listener: h2c (`golang.org/x/net/http2/h2c`) when `HTTP_H2C=true` (private-network LB→origin).

Default headers:
- `X-Content-Type-Options: nosniff`, `Referrer-Policy: no-referrer`.
- `Cache-Control: no-store` on every authenticated response, unless the handler sets an ETag policy.
- HSTS is set at the edge.

Compression (`compress.go`):
- `gzhttp` wrapper with `MinSize 1024` and content types `application/json` and `application/problem+json` only.
- **Skipped when `Timeout == Streaming`** or when `Content-Type` is `text/event-stream`.
- Brotli is applied at the edge.

## 7. Persistence

- Uses `app.idempotency_keys` (DDL in `migrations/`, 01 §5.2).
- Index: PK `(user_id, key)`, plus `(expires_at)` for pruning.
- No other tables.

## 8. Jobs

| Kind | Queue | Schedule | Behavior |
|------|-------|----------|----------|
| `idempotency.prune` ✚ | maintenance | hourly | `DELETE FROM app.idempotency_keys WHERE expires_at < now() LIMIT`-batched (10k per loop via ctid subselect) |

## 9. Concurrency & performance

- Middleware is built **once per route** at registration, with no per-request closure allocation. The target is ≤ 6 allocations per request in the chain, excluding handler and JSON work. Benchmark `BenchmarkChain_Read` must stay < 15 µs/op without Redis (guard faked).
- Hot-path budget (non-AI, server time): chain overhead p95 < 1 ms + one Redis RTT (guard). JWT verification is local.
- SSE: one goroutine per attached client (the request goroutine itself; no extra goroutine). Pooled buffers. Heartbeat uses a single `time.Timer` reset per flush, never `time.After` in a loop.
- JSON encoding uses the Gin build tag (`sonic`/`go_json`, 01 §2.4). `respond.JSON` writes via `c.Render` with a pre-set `Content-Type`.
- Drain: `Drainer.Drain()` closes a channel, so all SSE writers return within one loop iteration.

## 10. Security & abuse

- Trusted proxies and IP spoofing (§5.3). Device binding on every authenticated request (BE-AB-03).
- 404 instead of 403 on admin permission misses and resource authz (BE-AB-12).
- Body caps and timeouts (BE-AB-04, BE-AB-13). `MaxHeaderBytes`, plus `ReadHeaderTimeout` against slowloris.
- Ops listener bound to the cluster-internal interface. pprof never on the public or admin listener.
- Problem `detail` never includes internal errors, SQL, or provider messages. Those appear only in logs, with the request ID.
- Idempotency replay is user-scoped (`uid` in key). Keys are never shared across users.

## 11. Config

| Key | Default |
|-----|---------|
| `HTTP_ADDR` / `ADMIN_ADDR` / `OPS_ADDR` | `:8080` / `:9090` / `:9091` |
| `HTTP_H2C` | `true` |
| `HTTP_TRUSTED_PROXIES` | — (required in prod) |
| `HTTP_TRUSTED_PLATFORM` | `""` \| `cloudflare` |
| `HTTP_BODY_LIMIT_BYTES` | `262144` |
| `HTTP_SSE_COALESCE_MS` / `HTTP_SSE_COALESCE_BYTES` | `20` / `1024` |
| `HTTP_SSE_HEARTBEAT_S` / `HTTP_SSE_WRITE_TIMEOUT_S` | `15` / `10` |
| `HTTP_COMPRESS_MIN_BYTES` | `1024` |
| `IDEM_REDIS_TTL_H` / `IDEM_PG_TTL_H` | `24` / `48` |
| `HTTP_DRAIN_LB_WAIT_S` / `HTTP_SHUTDOWN_REQUEST_S` | `10` / `15` |
| `ADMIN_CORS_ORIGIN` | — |

## 12. Observability

- **Metrics:**
  - `http_requests_total{route,method,code_class}`
  - `http_request_duration_seconds{route,method}` (buckets 1 ms…10 s, exemplars carry the trace ID)
  - `http_inflight_requests{listener}`
  - `http_problem_total{code}`
  - `http_panics_total`
  - `http_body_too_large_total{class}`
  - `sse_clients`
  - `sse_dropped_slow_total`
  - `sse_flush_total{reason=coalesce|immediate|heartbeat}`
  - `sse_coalesce_bytes` (histogram)
  - `sse_reconnect_sent_total`
  - `idempotency_total{mode,result=new|replay|conflict|inprogress|abort}`
- **Spans:** server span per request with attributes `rate_class`, `priority`, `idem.result`. SSE adds the events `first_flush` and `close{reason}`.
- **Log fields:** `request_id`, `trace_id`, `route`, `method`, `status`, `code`, `latency_ms`, `bytes`, `uid` (pseudonymous), `ip`, `app_version`.

## 13. Tests & acceptance checklist

- [ ] Chain order test: a recording middleware stub asserts the exact sequence of §5.1 for each `AuthMode`.
- [ ] `Router.Validate` rejects each invalid case in §5.2 (table test). The app boot test registers all module routes and validates cleanly.
- [ ] Problem mapping golden test covers every `apperr.Code` in 01 §6.4 → status, headers, JSON shape, en and bn titles.
- [ ] Idempotency (Redis and Postgres): new → replay identical bytes; different body → 409 `conflict.idempotency`; concurrent duplicate → one wins, other 409 `conflict.state`; 5xx → key aborted so a retry succeeds; gen replay with ref → handler attaches (no second generation).
- [ ] `StreamSSE`:
  - [ ] Deltas coalesced (≥ 2 events per flush under 1 kHz input).
  - [ ] Immediate flush for `meta`/`done`.
  - [ ] Heartbeat after 15 s idle.
  - [ ] Multi-line data split.
  - [ ] Slow client (blocked reader) dropped within `WriteTimeout`.
  - [ ] Drain emits `reconnect` with no `id` and returns.
  - [ ] Client disconnect returns without cancelling the producer.
- [ ] SSE responses are never gzip-encoded, and JSON ≥ 1 KB is (test with `Accept-Encoding: gzip`).
- [ ] Spoofed `X-Forwarded-For` from an untrusted peer is ignored. Boot fails in prod with empty `HTTP_TRUSTED_PROXIES`.
- [ ] Device mismatch → 401. Old app version → 426. Maintenance blocks writes but not reads or Critical routes.
- [ ] Lease released after a non-gen handler. A `gen` handler that calls `guard.TakeLease` leaves it unreleased.
- [ ] `BenchmarkChain_Read` < 15 µs/op and ≤ 6 allocs/op (guard faked). `goleak` clean.
- [ ] pprof unreachable on public and admin listeners (integration test).

## Abuse hardening (from docs/specs/03-abuse-hardening.md)

- No-body-progress drop after 10 s; max SSE lifetime = model max duration + 2 min; list limit cap 50 (100 ledger/usage); unknown query params ignored on cached GETs; uniform-timing padding (±25 ms) for OTP, promo and invite routes. Canonical matrix row: 03 §3; bounds: 03 §7.


## Device-only images (overrides earlier sections)

`RouteSpec` gains `MaxBodyBytes`. Only the multipart messages route sets 6 MB; the default stays 256 KB. Multipart parts are parsed streaming into bounded memory, never spooled to disk.
