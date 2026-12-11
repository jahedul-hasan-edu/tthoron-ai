# platform/guard — Implementation Spec

> Folder: `backend/internal/platform/guard/` · Parent: 01 §6.5, §7.2–§7.4, §10 (BE-AB-03/04/05/06/13), §11 · Backlog: BE-104 · Status: Draft v0.1

## 1. Purpose & boundaries

**Owns:**
- Request admission in **one Redis round trip**: session-denylist check, multi-key GCRA rate limits, and per-user concurrency-slot acquisition.
- The `Lease` lifecycle.
- The per-instance ingress limiter.
- The priority load shedder.
- Redis-down local fallback.
- RateLimit response headers.
- The denylist write API, used by `auth`.

**Does NOT own:**
- Plan values. These are injected via `LimitsProvider`, which `entitlement` implements.
- Business caps such as daily images or pending payment intents. Those are DB-checked in their modules.
- Which routes use which class. That is declared in `httpx.RouteSpec`.

## 2. Files to create

```
guard/
├── guard.go        # Guard{rdb, script, classes, limits LimitsProvider, shed *Shedder, ingress *Ingress, fb *fallback}; New; Admit; Allow; AcquireSlots
├── types.go        # Priority, Limits, AdmitRequest, Subject, Decision, Lease, LimitsProvider
├── classes.go      # ClassTable parsed from config ("limit/window[:burst]"), dims per class
├── lua/admit.lua   # embedded (//go:embed) — §5.1
├── lua/slots.lua   # embedded — atomic n-slot acquire for Weave (§5.2)
├── admit_redis.go  # build KEYS/ARGV (pooled slices), run script, decode result
├── lease.go        # redisLease / localLease: Release (sync.Once), KeepAlive; ctx helpers LeaseFrom/TakeLease
├── denylist.go     # RevokeSession(sid, until)
├── ingress.go      # atomic in-flight counters per kind (Normal, SSE)
├── shedder.go      # signal sampling loop, pressure level with hysteresis, Shed(priority) bool, Level()
├── fallback.go     # breaker (gobreaker v2) + local x/time/rate limiters (otter-bounded) + local slot counters
├── headers.go      # RateLimit-Policy / RateLimit / Retry-After writers
└── metrics.go
```

## 3. Domain model

```go
type Priority uint8
const (
    PriorityCritical Priority = iota // auth refresh, webhooks, payment verify — never shed, bypass ingress
    PriorityGen                      // route-level; resolved at runtime to PaidGen/FreeGen via Limits.Class
    PriorityNormal                   // CRUD
    PriorityBackground               // client analytics (/events) and similar
    PriorityPaidGen                  // runtime class
    PriorityFreeGen                  // runtime class
)
type Limits struct{ GenRPM, MaxConcurrent int; Class Priority } // canonical (backend/SPEC §5); Class ∈ {PriorityPaidGen, PriorityFreeGen}
type LimitsProvider interface{ Limits(ctx context.Context, p principal.Principal) (Limits, error) } // canonical

type Lease interface{ Release(); KeepAlive(ctx context.Context) } // canonical
func LeaseFrom(ctx context.Context) (Lease, bool)                  // canonical — peek
func TakeLease(ctx context.Context) (Lease, bool)                  // ✚ transfer ownership; httpx will NOT release it

type AdmitRequest struct {
    Route, RateClass string; Priority Priority
    Principal *principal.Principal // nil when unauthenticated
    IP netip.Addr; DeviceID string
    NeedSlot bool                  // true for class "gen" POST
}
type Subject struct{ Dim, ID string } // ✚ handler-supplied keys, e.g. {Dim:"phone", ID: hmac(phone)}
type Decision struct {
    Allowed bool; Code apperr.Code // rate_limited | concurrency_limited | auth.invalid | overloaded
    RetryAfter time.Duration; Policy string; Remaining int; Reset time.Duration
}
```

- **Class table** (defaults from 01 §6.5, all overridable via config). Each class has one or more `(dim, limit, window, burst)` rows. GCRA parameters: `emission = window / limit`, `burst_offset = emission × burst`. **Burst defaults to `limit`** when not given.

  | Class | Rows |
  |-------|------|
  | `auth-otp` | ip 20/1h · device 5/1h · *(via `Allow`)* phone 3/15m and phone 10/24h |
  | `auth` | ip 30/1m · device 10/1m |
  | `read` | user 120/1m:40 |
  | `write` | user 60/1m:20 |
  | `gen` | user = `Limits.GenRPM`/1m, burst = max(2, RPM/5) · ip 120/1m · slots = `Limits.MaxConcurrent` |
  | `upload` | user free 5/1h, paid 30/1h (picked by `Limits.Class`) |
  | `pay` | user 10/1h |
  | `events` | device 6/1m |
  | `webhook` | ip 300/1m |

- **Lease states:** `held → released`. TTL-expired leases are removed by the next admission via `ZREMRANGEBYSCORE`. `Release` is idempotent.

## 4. Ports & contracts

**Exposes:**
- `(*Guard).Admit(ctx, AdmitRequest) (Decision, Lease, error)`, used by the httpx admit middleware.
- `(*Guard).Allow(ctx, class string, subjects ...Subject) (Decision, error)` ✚, for body-derived keys such as the phone number in `auth/otp/send`.
- `(*Guard).AcquireSlots(ctx, p principal.Principal, n int) ([]Lease, error)` ✚, for extra Weave lanes: **one `Lease` per slot** (each its own zset member), acquired atomically (all n or none → `concurrency_limited`). Each lane owns and releases its own lease.
- `(*Guard).RevokeSession(ctx, sid uuid.UUID, until time.Time) error` ✚, used by `auth`.
- `(*Guard).Ingress() *Ingress`, with `TryAcquire(kind) (release func(), ok bool)`.
- `(*Guard).Level() int` ✚, the current shed level (0–3). Read by `generation` and `catalog` for 01 §11 L2 behavior.
- `(*Shedder).RegisterSignal(name string, fn func() float64, threshold [3]float64)` ✚. Signals `db_acquire_wait_p99`, `provider_slot_saturation`, and others are registered at wiring.

**Consumes:**
- `LimitsProvider` (`entitlement`, in-process cached).
- `platform/redis` client and script registry.
- `observability.RuntimeSampler`, for scheduler-latency p99 and heap vs. `GOMEMLIMIT`.

## 5. Use-cases

### 5.1 Admit (hot path; one `EVALSHA`)

1. **Shed check** (no I/O): `effective = Priority`. If `PriorityGen`, resolve it via `LimitsProvider` (in-process, ~100 ns) to `Limits.Class`. If `shed.Shed(effective)` → `Decision{overloaded, RetryAfter: 1s}`.
2. **Build keys.**
   - `KEYS[1] = gd:deny:{sid}`, or the placeholder `gd:none` if there is no principal.
   - `KEYS[2] = gd:slots:{uid}`, or `gd:none`.
   - `KEYS[3..] = gd:rl:{class}:{dim}:{id}:{window}` for each row whose dim is available: `user`→uid, `ip`→IP (IPv6 bucketed to /64), `device`→DeviceID.
   - `ARGV`: `now_ms, need_slot, slot_max, slot_ttl_ms, lease_id, n_rl`, then per rl key `(emission_ms, burst_offset_ms, window_ms)`.
3. **Script `admit.lua`** (pseudocode):
   ```lua
   -- ARGV: [1]now_ms [2]need_slot [3]slot_max [4]slot_ttl_ms [5]lease_id [6]n_rl, then per key i: [6+3(i-1)+1]emission_ms [+2]burst_offset_ms [+3]window_ms
   local now, n_rl = tonumber(ARGV[1]), tonumber(ARGV[6])
   if KEYS[1] ~= 'gd:none' and redis.call('EXISTS', KEYS[1]) == 1 then return {3,0,0,0} end   -- revoked session
   -- phase A: evaluate every GCRA key WITHOUT writing
   local worst_retry, min_remaining, min_reset, new_tats = 0, 1e9, 0, {}
   for i = 1, n_rl do
     local base = 6 + 3*(i-1)
     local k, em, bo = KEYS[2+i], tonumber(ARGV[base+1]), tonumber(ARGV[base+2])
     local tat = tonumber(redis.call('GET', k) or now); if tat < now then tat = now end
     local new_tat = tat + em
     local allow_at = new_tat - bo
     if now < allow_at then worst_retry = math.max(worst_retry, allow_at - now)
     else new_tats[i] = new_tat
          min_remaining = math.min(min_remaining, math.floor((now - allow_at) / em))
          min_reset = math.max(min_reset, new_tat - now) end
   end
   if worst_retry > 0 then return {1, worst_retry, 0, min_reset} end                    -- rate limited, nothing consumed
   -- phase B: concurrency slot
   if ARGV[2] == '1' then
     redis.call('ZREMRANGEBYSCORE', KEYS[2], '-inf', now)                               -- purge expired leases
     if redis.call('ZCARD', KEYS[2]) >= tonumber(ARGV[3]) then return {2, 1000, 0, 0} end
     redis.call('ZADD', KEYS[2], now + tonumber(ARGV[4]), ARGV[5]); redis.call('PEXPIRE', KEYS[2], ARGV[4])
   end
   -- phase C: commit GCRA writes
   for i = 1, n_rl do redis.call('SET', KEYS[2+i], new_tats[i], 'PX', math.ceil(new_tats[i] - now) + 1000) end
   return {0, 0, min_remaining, min_reset}
   ```
   **Denied requests consume no tokens and no slot.** All keys are declared in `KEYS` for cluster safety.
4. **Map the result:**
   - `0` → allowed (returns a `redisLease` if `need_slot`).
   - `1` → `rate_limited`.
   - `2` → `concurrency_limited`.
   - `3` → `auth.invalid` (revoked session).
5. **Lease id** = UUIDv7. The lease is stored in ctx (`withLease`), and httpx releases it after the handler unless `TakeLease` was called.

### 5.2 Lease ownership (gen routes)

- `chat` (or `image`/`compare`) handler: `l, _ := guard.TakeLease(ctx)`, then `StartRequest.Slot = l` (`generation/domain.SlotLease`).
- The Generation Manager runs `l.KeepAlive(genCtx)` in its supervised goroutine. It blocks, refreshing every `GUARD_SLOT_KEEPALIVE_S` via `ZADD XX gd:slots:{uid} <now+ttl> <lease_id>`, and returns on ctx done.
- The manager calls `l.Release()` on any terminal state (`ZREM`, 50 ms timeout, one retry). The 15-minute TTL is the safety net.
- Weave: the handler takes lane 0's slot via `TakeLease` and calls `AcquireSlots(ctx, p, n-1)` for lanes 1..n-1 (one lease per lane, set as `LaneSpec.Slot`); the manager releases each lane's lease when that lane ends.
- `AcquireSlots` uses a second embedded script, `lua/slots.lua`. It runs as one `EVALSHA` and is all-or-nothing, so a partial Weave can never hold slots:
  ```lua
  -- KEYS[1] = gd:slots:{uid}; ARGV = now_ms, max_concurrent, ttl_ms, n, lease_id_1..lease_id_n
  local now, max, ttl, n = tonumber(ARGV[1]), tonumber(ARGV[2]), tonumber(ARGV[3]), tonumber(ARGV[4])
  redis.call('ZREMRANGEBYSCORE', KEYS[1], '-inf', now)
  if redis.call('ZCARD', KEYS[1]) + n > max then return 0 end          -- concurrency_limited, nothing taken
  for i = 1, n do redis.call('ZADD', KEYS[1], now + ttl, ARGV[4 + i]) end
  redis.call('PEXPIRE', KEYS[1], ttl)
  return n
  ```
  The caller already holds lane 0's slot, so `ZCARD` includes it. `max` comes from `LimitsProvider` (Weave counts N slots, 01 §10 BE-AB-05).

### 5.3 Ingress limiter

- Two `atomic.Int64` counters per instance: `Normal` (max 2,000) and `SSE` (max 6,000).
- `TryAcquire` is a CAS increment. Over the limit → reject without waiting.
- `PriorityCritical` bypasses it.

### 5.4 Load shedder

- A sampler goroutine (lifecycle errgroup) runs every 250 ms and computes the pressure level from:
  - Scheduler latency p99 delta (`/sched/latencies:seconds`): L1 ≥ 20 ms · L2 ≥ 50 ms · L3 ≥ 100 ms.
  - `heap_live / GOMEMLIMIT`: L1 ≥ 0.80 · L2 ≥ 0.90 · L3 ≥ 0.95.
  - Registered signals (DB acquire-wait p99 ms, provider-slot saturation ratio) with per-signal thresholds.
- `level = max(levels)`.
- **Hysteresis:** the level rises immediately and falls only after 5 s below 80% of its threshold.
- Shed order:

  | Level | Shed |
  |-------|------|
  | 1 | `Background` |
  | 2 | + `FreeGen` |
  | 3 | + `Normal` writes. `PaidGen` and reads keep running. |

  `Critical` is never shed.

### 5.5 Redis-down fallback

- `gobreaker/v2` around the script call: trips after 5 consecutive failures or > 50% failures over 10 s. Half-open probe after 5 s.
- **Local mode:**
  - Per-key `rate.Limiter` from `x/time/rate` at `GUARD_FALLBACK_FACTOR` × the limit and burst (default 0.5), held in an `otter` cache bounded to 100k keys.
  - Local slot counters per uid (sharded mutex map) capped at `MaxConcurrent` (per instance, so approximate).
  - The denylist is **not checked** (`guard_denylist_unchecked_total++`). Access tokens live ≤ 15 minutes, which bounds exposure.
- In local mode `Level()` reports at least 2, so the 01 §11 L2/L4 behaviors engage.

### 5.6 RateLimit headers (`headers.go`)

- `RateLimit-Policy: "<class>";q=<limit>;w=<window_s>` for the tightest row.
- `RateLimit: "<class>";r=<remaining>;t=<reset_s>`.
- On 429/503: `Retry-After: ceil(RetryAfter seconds)` (min 1).

## 6. Transport

N/A. Headers are written through httpx (§5.6).

## 7. Persistence

None (Redis only).

| Key | Type | TTL |
|-----|------|-----|
| `gd:deny:{sid}` | string | `PXAT` access-token expiry |
| `gd:slots:{uid}` | zset (member = lease_id, score = expiry ms) | slot TTL |
| `gd:rl:{class}:{dim}:{id}:{window}` | string (TAT ms) | `new_tat - now + 1s` |

## 8. Jobs

N/A. TTLs and the `ZREMRANGEBYSCORE`-on-admit self-clean all state.

## 9. Concurrency & performance

- Budget: `Admit` ≤ 1 Redis RTT (≈ 0.3–1 ms in-AZ) and < 20 µs CPU. **Lua execution < 50 µs** with ≤ 6 keys (benchmark against real Redis).
- `KEYS`/`ARGV` slices come from a `sync.Pool`. Key strings are built with `strconv.Append*` into pooled byte buffers. Target ≤ 4 allocations per `Admit`.
- **Redis topology:** single shard (primary + replica) at launch, so multi-key Lua works. If the deployment moves to Redis Cluster, split the script into a user-tagged part (`{u:<uid>}` keys: deny, slots, user GCRA) and an IP/device part, pipelined in parallel. Document the CROSSSLOT constraint in code comments.
- The shedder sampling loop allocates nothing; it reuses `[]metrics.Sample`.
- Lease `KeepAlive` is O(1) per minute per active generation.

## 10. Security & abuse

- BE-AB-03 (concurrency caps vs. sharing), BE-AB-04/05 (flooding), BE-AB-06 (OTP limits per phone/device/IP via `Allow` with HMAC-hashed phone; raw numbers never land in Redis keys), BE-AB-13 (per-IP limits, ingress cap).
- Phase-A/B/C ordering stops a denied burst from burning a user's quota.
- IPv6 addresses are bucketed by /64 so address rotation can't bypass limits.
- The revoked-session check shares the same round trip, so there is no extra latency for security.

## 11. Config

| Key | Default |
|-----|---------|
| `GUARD_REDIS_TIMEOUT_MS` | `50` |
| `GUARD_SLOT_TTL_S` / `GUARD_SLOT_KEEPALIVE_S` | `900` / `60` |
| `GUARD_INGRESS_MAX_INFLIGHT` / `GUARD_INGRESS_MAX_SSE` | `2000` / `6000` |
| `GUARD_FALLBACK_FACTOR` | `0.5` |
| `GUARD_SHED_SCHED_P99_MS` | `20,50,100` |
| `GUARD_SHED_HEAP_RATIO` | `0.80,0.90,0.95` |
| `GUARD_SHED_RECOVER_S` | `5` |
| `GUARD_CLASS_<CLASS>_<DIM>` | e.g. `GUARD_CLASS_READ_USER=120/1m:40` (defaults §3) |
| `GUARD_IPV6_PREFIX` | `64` |

## 12. Observability

- **Metrics:**
  - `guard_admit_total{class,result=ok|rate|concurrency|revoked|shed}`
  - `guard_admit_duration_seconds`
  - `guard_mode{mode=redis|local}` (gauge)
  - `guard_shed_level`
  - `guard_shed_total{priority}`
  - `guard_ingress_inflight{kind}`
  - `guard_ingress_rejected_total{kind}`
  - `guard_leases_held` (this instance)
  - `guard_lease_release_errors_total`
  - `guard_denylist_unchecked_total`
  - `guard_signal_value{signal}`
- **Span events:** `guard.decision{result, retry_after_ms}` on the request span.
- **Log:** a warn line on every mode change and every shed-level change.

## 13. Tests & acceptance checklist

- [ ] GCRA correctness against real Redis (testcontainers): steady rate, burst, multi-window (3/15m and 10/day), multi-key worst-retry, **denied calls consume nothing**.
- [ ] Slots: N+1st concurrent admit is denied. Release frees immediately. A crashed holder (no release) frees after TTL. KeepAlive extends.
- [ ] Revoked session → `auth.invalid` in the same call. Unauthenticated routes skip the deny and slot keys.
- [ ] `TakeLease` transfers ownership: httpx doesn't release, and the Manager's release is observed.
- [ ] Redis killed (Toxiproxy): breaker opens within 5 failures, local mode at half limits, `Level() ≥ 2`, recovery to redis mode after the probe.
- [ ] Shedder: synthetic signals drive levels 0→3. Shed order matches §5.4. Hysteresis prevents flapping (no more than 1 change per 5 s at a boundary).
- [ ] Ingress: 2,001st concurrent normal request gets 503 `overloaded`. Critical bypasses.
- [ ] Headers: RateLimit-Policy, RateLimit, and Retry-After are present and correct on 200 and 429.
- [ ] Benchmarks: `Admit` < 20 µs CPU and ≤ 4 allocs (fake Redis). Lua < 50 µs (real Redis, 6 keys). `goleak` clean.
- [ ] Phone numbers never appear in Redis keys (key-scan assertion in the integration test).

## Abuse hardening (from docs/specs/03-abuse-hardening.md)

- Daily ceilings (24 h sliding counters, per user and workspace), new rate classes search/stream/estimate/public/admin, abuse score (Redis hash per user, read in the admit Lua round trip, decays 10 points/day; thresholds 40/60/75/90 → throttle/step-up/limited/hold), ASN reputation input, per-IP open-SSE cap 50 and per-user 6. Canonical matrix row: 03 §3; bounds: 03 §7.

