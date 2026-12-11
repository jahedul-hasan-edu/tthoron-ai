# platform/redis — Implementation Spec

> Folder: `backend/internal/platform/redis/` · Parent: 01 §2.2, §6.5, §7.5, §11 (L4) · Backlog: BE-104, BE-108 · Status: Draft v0.1

## 1. Purpose & boundaries

**Owns:**
- The Redis (or Valkey) clients: a fast pool for normal commands, and a separate blocking pool for `XREAD BLOCK`.
- The Lua script registry.
- The `StreamPublisher` and `StreamReader` used for generation fan-out and reattach.
- The `Invalidator` pub/sub used for cache invalidation.
- The key-naming scheme, command metrics, and hooks.

**Does NOT own:**
- Rate-limit logic (`guard`).
- Idempotency semantics (`httpx`).
- OTP logic (`auth`).
- Event content (`generation`).

## 2. Files to create

```
redis/
├── client.go       # New(cfg) (*Clients, error): Fast (redis.UniversalClient) + Blocking client; hooks; Close
├── keys.go         # key builders (§3) — the ONLY place key formats are defined
├── scripts.go      # Registry: Register(name, src) *Script; Preload(ctx); Run via EVALSHA→EVAL fallback
├── streams.go      # Publisher (implements StreamPublisher) + Batcher helper
├── reader.go       # Reader (implements StreamReader): Range, Follow (bounded followers)
├── invalidator.go  # Invalidator impl: one shared PubSub conn, topic dispatch, reconnect ⇒ "*" flush
├── codec.go        # sse.Event ⇄ stream entry (fields i,n,d; entry ID "<id>-0")
├── hooks.go        # go-redis hook: duration/error metrics; redisotel tracing
└── metrics.go
```

## 3. Domain model

### 3.1 Key scheme

The format is `<area>:<kind>:<id…>`. Keys stay short to save memory. **No hash tags**: launch topology is a single shard (see `guard` §9). Environments are isolated by separate Redis instances, never by key prefix.

| Key | Owner | Type | TTL |
|-----|-------|------|-----|
| `gd:deny:{sid}` | guard | string | until access-token exp |
| `gd:slots:{uid}` | guard | zset | 15 min (refreshed) |
| `gd:rl:{class}:{dim}:{id}:{win}` | guard | string | GCRA-derived |
| `gen:{generation_id}` | generation | stream | 10 min after `done` |
| `idem:{uid}:{key}` | httpx | string (JSON) | 24 h |
| `otp:{challenge_id}` | auth | hash | 5 min |
| `db:ryw:{uid}` | db | string | 5 s |
| `inv:{topic}` | invalidator | pub/sub channel | — |

### 3.2 Stream entry encoding

- **Entry ID** = `"<event.ID>-0"`. Generation event IDs are strictly increasing from 1, so Redis IDs map 1:1 to SSE `id:` values. No field parsing is needed for ordering or resume.
- **Fields:** `n` = event name, `d` = data (JSON bytes).

### 3.3 Invalidation topics

`catalog`, `pricing`, `plans`, `entitlement`, `flags`, `killswitch`. The payload is the key (e.g. a workspace ID), or `*` for everything.

## 4. Ports & contracts

**Canonical (backend/SPEC §5):**

```go
type StreamPublisher interface{ Append(ctx context.Context, key string, evs []sse.Event) error; Expire(ctx context.Context, key string, ttl time.Duration) error }
type StreamReader    interface{ Range(ctx context.Context, key string, afterID uint64) ([]sse.Event, error)
                                Follow(ctx context.Context, key string, afterID uint64) (<-chan sse.Event, error) }
type Invalidator     interface{ Publish(ctx context.Context, topic, key string) error; Subscribe(ctx context.Context, topic string, fn func(key string)) }
```

**Additions (✚):**

```go
type Clients struct{ Fast redis.UniversalClient; Blocking redis.UniversalClient }
func NewBatcher(pub StreamPublisher, key string, cfg BatcherConfig) *Batcher // one per generation
func (b *Batcher) Add(ev sse.Event)                    // non-blocking; never blocks the producer
func (b *Batcher) Close(ctx context.Context, ttl time.Duration) error // final flush + Expire(ttl)
type Script struct{ /* wraps *redis.Script */ }
func (r *Registry) Register(name, src string) *Script
func (s *Script) Run(ctx context.Context, c redis.Scripter, keys []string, args ...any) *redis.Cmd
func Keys() KeyBuilder                                 // KeyBuilder.Deny(sid), .Slots(uid), .RL(...), .Gen(id), .Idem(uid,key), .OTP(id), .RYW(uid)
```

## 5. Use-cases

### 5.1 Clients

| Setting | Fast | Blocking |
|---------|------|----------|
| Dial timeout | 200 ms | 200 ms |
| Read / Write timeout | **50 ms** / 50 ms | Block duration + 1 s / 50 ms |
| `ContextTimeoutEnabled` | true | true |
| Pool size | `10 × GOMAXPROCS` | `REDIS_BLOCKING_POOL` (default 256) = max concurrent followers |
| Min idle | 4 | 0 |
| Pool timeout | 100 ms | 200 ms |
| `MaxRetries` | **0** (no hidden retries on non-idempotent Lua); callers retry explicitly where idempotent | 0 |
| Conn max idle time | 5 min | 1 min |

- Topology: `redis.NewUniversalClient` with a single address (managed primary), or Sentinel via `MasterName`.
- `REDIS_URL` uses TLS (`rediss://`) in prod.

### 5.2 Script registry

- Each owner package embeds its script source and calls `Register(name, src)`. Registration happens at wiring time.
- `Preload(ctx)` runs `SCRIPT LOAD` for every script at boot.
- `Run` uses go-redis `Script.Run`: `EVALSHA`, falling back to `EVAL` on `NOSCRIPT` (after failover). `NOSCRIPT` hits are counted.
- Script rules:
  - Every key is passed in `KEYS`.
  - No time calls inside Lua; `now` comes via `ARGV` from the app clock.
  - O(keys) work only. Execution < 50 µs, benchmarked.

### 5.3 Streams publisher (`Append`, `Expire`, `Batcher`)

- `Append`: one pipeline per call. Each event becomes `XADD gen:{id} MAXLEN ~ 2000 <ID>-0 n <name> d <data>`, giving **one RTT per batch**.
  - An ID ≤ the last ID (a duplicate flush after a retry) produces `ERR … equal or smaller`. This is treated as success (idempotent).
- **Batcher** (01 §7.5):
  - Events accumulate in a mutex-guarded slice.
  - A flush fires every `50 ms` (timer armed on the first add) or at 64 events.
  - `meta`, `done`, and `error` events trigger an immediate flush.
  - **Bounded:** if pending exceeds 2,000 events (Redis slow or down), the oldest pending events are dropped (`redis_stream_dropped_total++`). Reattach then degrades (01 §11 L4) while live delivery continues unaffected.
- `Close(ctx, ttl)`: final flush, then `PEXPIRE gen:{id} 600000` (10 min after `done`). Failures are logged, never propagated to the generation.
- One Batcher goroutine per live generation. It exits on `Close`. It is created and owned by the Generation Manager.

### 5.4 Streams reader

- `Range(ctx, key, after)`: `XRANGE key (<after>-0 + COUNT 2000`, using the exclusive `(` start. Decodes to `[]sse.Event`. A missing key returns an empty slice with no error.
- `Follow(ctx, key, after)`:
  1. Acquire a follower slot (semaphore `REDIS_MAX_FOLLOWERS`, default 2,000). If none is free → `apperr overloaded`.
  2. Start a goroutine (owned by the caller's ctx) and return a buffered channel (256).
  3. Loop: `XREAD COUNT 256 BLOCK 15000 STREAMS key <lastID>` on the **Blocking** client. Emit events in order.
  4. Close the channel when:
     - a `done` event is emitted;
     - the ctx ends;
     - the key no longer exists (`EXISTS` checked after an empty BLOCK timeout); or
     - the consumer is slow (channel full for > 1 s → close; the client reattaches).
  5. Release the slot on exit.

### 5.5 Invalidator

- `Publish`: `PUBLISH inv:{topic} key` on the Fast client. Callers invoke it **after** their DB commit.
- `Subscribe(ctx, topic, fn)`:
  - Registers `fn` on one shared `*redis.PubSub` per process, using `Subscribe` for new topics.
  - A single dispatcher goroutine reads `ps.Receive(ctx)`:
    - `*redis.Message` → call the topic's callbacks sequentially. Callbacks must be non-blocking, < 1 ms.
    - `*redis.Subscription` with `Kind=="subscribe"` after the first one means **a reconnect happened** and messages may have been lost. Call every callback with `"*"` so caches flush fully. `redis_pubsub_reconnects_total++`.
  - Health: `ps.Ping` every 30 s. go-redis reconnects and resubscribes automatically.
- Callers must also keep TTLs on caches (60 s for entitlements, 01 §4.11), so a missed message self-heals.

## 6. Transport

N/A.

## 7. Persistence

Redis only; see §3.1.
- **Durability:** Redis is **not** a system of record. Everything here can be lost without corrupting money or data; the worst case is degraded UX (01 §11 L4).
- **Memory policy:** `maxmemory-policy volatile-lru`. Every key we write has a TTL, except pub/sub channels.

## 8. Jobs

N/A.

## 9. Concurrency & performance

- The fast path budget is **one RTT per request** (the guard script), plus one pipelined RTT per 50 ms per live generation (publisher).
- Separate pools stop blocking reads from starving admission commands (classic pool-starvation bug).
- Codec allocations:
  - `XADD` argument slices are pooled.
  - `strconv.AppendUint` builds entry IDs.
  - `d` is passed as `[]byte`, never converted to a string.
- Follower count is bounded (§5.4). Batcher memory is bounded at 2,000 events per generation (~32 KB typical).
- Sizing at 10k concurrent streams: about 200 pipelined XADD/s per 1k streams. Redis handles this easily, so a single primary suffices at launch (01 §9 scale target).

## 10. Security & abuse

- Requires TLS and AUTH (ACL user `app` with commands restricted to `+@read +@write +@stream +@pubsub +@scripting -@admin -@dangerous`).
- No PII in keys. Phone and email values are HMAC-hashed by callers (guard §10). Stream data holds generated text, which is why it has a short TTL (10 min).
- Reattach is authorized by the **generation module** before any read: the generation must belong to the principal. Redis keys are never addressable by clients.

## 11. Config

| Key | Default |
|-----|---------|
| `REDIS_URL` | — (`rediss://` in prod) |
| `REDIS_SENTINEL_MASTER` | `""` |
| `REDIS_TIMEOUT_MS` | `50` |
| `REDIS_POOL_PER_CPU` | `10` |
| `REDIS_BLOCKING_POOL` / `REDIS_MAX_FOLLOWERS` | `256` / `2000` |
| `REDIS_STREAM_MAXLEN` | `2000` |
| `REDIS_STREAM_FLUSH_MS` / `REDIS_STREAM_FLUSH_EVENTS` | `50` / `64` |
| `REDIS_STREAM_TTL_AFTER_DONE` | `10m` |
| `REDIS_FOLLOW_BLOCK_MS` | `15000` |

## 12. Observability

- **Metrics:**
  - `redis_cmd_duration_seconds{cmd,client=fast|blocking}`
  - `redis_errors_total{cmd,kind=timeout|conn|noscript|other}`
  - `redis_pool_hits_total`, `redis_pool_misses_total`, `redis_pool_timeouts_total`
  - `redis_pool_total_conns{client}`, `redis_pool_idle_conns{client}`
  - `redis_stream_append_batch_size` (histogram)
  - `redis_stream_append_errors_total`
  - `redis_stream_dropped_total`
  - `redis_stream_followers`
  - `redis_stream_follow_closed_total{reason=done|ctx|missing|slow}`
  - `redis_pubsub_reconnects_total`
  - `redis_invalidations_total{topic,dir=pub|sub}`
- **Spans:** `redisotel` tracing on the Fast client, sampled with the parent span. No span per `XREAD` poll; one span per `Follow` session.
- **Logs:** a warn line on pub/sub reconnect and on publisher drops (rate-limited to 1/min per generation).

## 13. Tests & acceptance checklist

- [ ] Key builders: golden strings for each key (§3.1). No other package formats Redis keys (lint: `forbidigo` on `"gd:"`, `"gen:"`, etc. outside `keys.go`).
- [ ] Script registry: works after `SCRIPT FLUSH` (`NOSCRIPT` → `EVAL` fallback, counter increments).
- [ ] Streams (testcontainers Redis 7 and Valkey 8):
  - [ ] Append 5,000 events with MAXLEN trimming applied.
  - [ ] `Range(after=N)` returns exactly IDs > N in order.
  - [ ] A duplicate-ID re-append is a no-op success.
  - [ ] Expire after `Close` is set.
- [ ] Batcher flushes at 50 ms or 64 events, flushes immediately on `done`, and never blocks `Add` when Redis is down (Toxiproxy). It drops beyond 2,000 with the counter.
- [ ] `Follow`: replays the backlog then live events, closes on `done`, on a missing key, and on a slow consumer. The follower semaphore rejects beyond the max with `overloaded`.
- [ ] Invalidator: publish → callback < 50 ms. A forced reconnect (client kill) → every subscriber gets `"*"`.
- [ ] Pool isolation: 256 blocked `XREAD`s don't increase Fast-client p99 latency (benchmark).
- [ ] `goleak` clean after `Close` of all clients, followers, and dispatcher.
