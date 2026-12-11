# generation — Implementation Spec

> Folder: `backend/internal/modules/generation/` · Parent: 01 §2.3, §4.6, §5.5, §6.3, §7.1–7.5, §7.8 · 00 §6.3–6.5 · Backlog: BE-108, BE-206 · Status: Draft v0.1

## 1. Purpose & boundaries

**Owns:**
- Live execution of chat, agent, and Weave-lane generations.
- Hold sizing: calling `credit.Reserve` with a fitted `max_output_tokens`.
- The speculative-moderation gate.
- The provider read loop, the ring buffer, coalescing, and fan-out to SSE subscribers and Redis Streams.
- Reattach, cancel, and the agent tool-loop driver.
- **Settlement orchestration**: one `WithTx` covering credit, chat, usage, and generation status, plus the `settle.retry` job.
- Drain on shutdown.
- Concurrency-slot release.
- Routes under `/v1/generations/*`.

**Does NOT own:**
- Message rows. `chat` implements `TurnWriter`, `ContextBuilder`, and `Finalizer`.
- Wallet math (`credit`), pricing (`catalog`), and provider specifics (`gateway`).
- Moderation logic (`moderation`, through an adapter).
- Image jobs (`image` module). Chat and Weave HTTP routes (`chat`, which calls `Manager`).

## 2. Files to create

```
generation/
├── module.go
├── domain/
│   ├── types.go          # Kind, Status, StartRequest, CompareRequest, LaneSpec, Turn, Result, ToolScope, Handle, Priority, ModerationMode
│   ├── ports.go          # SlotLease, ContextBuilder, Finalizer, ToolRuntime, TurnWriter, Router, Reserver, Settler, Moderator, OutputMonitor, UsageRecorder, Estimator, Catalog, Repo
│   ├── charge.go         # ChargeFor(price, usage, outcome) — pure, 00 §6.5
│   └── errors.go
├── app/
│   ├── manager.go        # Manager: Start, StartCompare, Attach, Cancel, Get, Drain; 64-shard registry
│   ├── run.go            # per-generation pipeline goroutine (state machine)
│   ├── ring.go           # ring buffer + subscribers (non-blocking fan-out)
│   ├── coalesce.go       # delta coalescer (20 ms / 1 KB)
│   ├── publisher.go      # batched StreamPublisher (50 ms)
│   ├── modgate.go        # speculative / sequential moderation gate
│   ├── toolloop.go       # agent step driver
│   ├── compare.go        # Weave lanes multiplexing
│   ├── settle.go         # settlement tx + in-memory retry + settle.retry enqueue
│   └── drain.go
├── infra/ repo_gorm.go, models_gorm.go, jobs.go (settle.retry worker), metrics.go
└── transport/ handler.go, dto.go, routes.go
```

## 3. Domain model

```go
type Kind string   // "chat" | "agent" | "compare" (parent, no hold) | "compare_lane" | "image" | "doc_ingest" (external: rows only, run by worker jobs)
type External struct{ ID, WorkspaceID, UserID uuid.UUID; Kind Kind /* image|doc_ingest */; ModelID string; HoldID uuid.UUID; ParentID *uuid.UUID }
type Status string // "queued" | "running" | "complete" | "cancelled" | "failed" | "interrupted"
type ModerationMode uint8 // ModSpeculative | ModSequential
type SlotLease interface{ Release(); KeepAlive(ctx context.Context) } // satisfied by platform/guard.Lease

type Turn struct {
    ConversationID uuid.UUID; ParentMessageID *uuid.UUID   // nil = conversation root
    UserContent string; Parts []llm.Part; AttachmentIDs []uuid.UUID
    RegenerateOf *uuid.UUID                                 // set → no new user message
    Mode string; AgentVersionID *uuid.UUID; MaxInputTokens int; Locale string
}
type StartRequest struct {
    Principal principal.Principal; Kind Kind; ModelID string; Turn Turn
    AllowFallback bool; AllowedTiers []catalog.Tier; Priority Priority; ModMode ModerationMode
    MaxOutputCap int        // 0 = model.MaxOutput
    Slot SlotLease          // REQUIRED for chat/agent; Manager owns Release from here on
    AppVersion string
}
type LaneSpec struct{ ModelID string; Slot SlotLease }
type CompareRequest struct{ Base StartRequest /* ModelID, Slot ignored */; Lanes []LaneSpec } // 2..3 lanes
type Handle struct{ ID uuid.UUID; MessageID uuid.UUID; Events <-chan sse.Event }          // backend/SPEC §5
type ToolScope struct{ Principal principal.Principal; WorkspaceID, ConversationID, GenerationID uuid.UUID; AgentVersionID uuid.UUID; Deadline time.Time }
type Result struct {
    GenerationID, MessageID, ConversationID uuid.UUID; Lane int; Status Status
    Content string; Citations []llm.Citation; Tools []ToolTrace; ModelUsed, FallbackFrom string
    Usage llm.Usage; DeliveredOut int; CreditsMC credits.MC; ErrorCode apperr.Code
    StartedAt, FirstTokenAt, FinishedAt time.Time
}
```

**Lifecycle (row `generations.status`):**

```
queued ──(provider stream open)──► running ──► complete
   │                                  ├──(user cancel)──────► cancelled
   │                                  ├──(error / mod block)─► failed
   │                                  └──(drain deadline)────► interrupted
   └──(slot/route fail, sequential mod block)──► failed
```

Terminal states are final. Each transition is written once, inside the settlement tx (except `running`, see §7).

**Charge rules** (`charge.go`, implementing 00 §6.5). `ChargeFor(p catalog.Price, u llm.Usage, deliveredOut int, outcome) credits.MC`:

| Outcome | Charge |
|---------|--------|
| Failed before first token, or moderation block (sequential or speculative) | **0** |
| `cancelled` | `in·InPer1K + cachedIn·CachedInPer1K + deliveredOut·OutPer1K` (provider usage if present, else estimator on delivered text) |
| Provider or platform error mid-stream, or `interrupted` | Same as cancelled. **0 if `deliveredOut < 20`.** |
| `complete` | Full usage + `tools × Tool` |

All values use `ceil` per 00 §6.2. The result is clamped to the hold amount (overage is absorbed).

## 4. Ports & contracts

**Exposed** (backend/SPEC §5, plus additions):
```go
func (m *Manager) Start(ctx, r StartRequest) (Handle, error)
func (m *Manager) StartCompare(ctx, r CompareRequest) (Handle, error)        // ADDED; Handle.ID = parent compare id
func (m *Manager) Attach(ctx, p principal.Principal, genID uuid.UUID, lastEventID uint64) (<-chan sse.Event, error)
func (m *Manager) Cancel(ctx, p principal.Principal, genID uuid.UUID) error
func (m *Manager) Get(ctx, p principal.Principal, genID uuid.UUID) (GenerationView, error) // ADDED
func (m *Manager) Drain(ctx context.Context) error                                          // ADDED; called by internal/app
// External generations (image jobs, document ingestion). Rows only — no in-process pipeline. The owning worker job
// publishes standard sse.Events to Redis Stream gen:{id}, so Attach and GET /v1/generations/{id}/stream work unchanged.
func (m *Manager) CreateExternalTx(ctx context.Context, g External) error                            // ADDED; status queued
func (m *Manager) FinishExternalTx(ctx context.Context, id uuid.UUID, status Status, errorCode string) error // ADDED; terminal
```

**Consumed** (all defined in `generation/domain/ports.go`, wired in `internal/app`):
```go
type ContextBuilder interface{ Build(ctx context.Context, t Turn) (llm.ChatRequest, error) }                           // chat
type TurnWriter     interface{ BeginTx(ctx context.Context, t Turn, g TurnIDs) error }                                  // chat — ADDED
                    // TurnIDs{GenerationID, UserMessageID, AssistantMessageIDs []uuid.UUID (1 per lane), ModelIDs []string}
type Finalizer      interface{ FinalizeTx(ctx context.Context, r Result) error }                                         // chat
type ToolRuntime    interface{ Specs(ctx, agentVersionID uuid.UUID) ([]llm.ToolSpec, error); Execute(ctx, call llm.ToolCall, scope ToolScope) (llm.ToolResult, error) } // agent
type Router         interface{ Stream(ctx, gateway.RouteRequest) (llm.ChatStream, gateway.RouteInfo, error) }  // via adapter (types mirrored)
type Reserver       interface{ Reserve(ctx, credit.ReserveRequest) (credit.Hold, error); Release(ctx, holdID uuid.UUID, reason string) error }
type Settler        interface{ SettleTx(ctx, credit.SettleRequest) (credit.Settlement, error) }
type UsageRecorder  interface{ RecordTx(ctx, usage.Event) error }
type Moderator      interface{ CheckInput(ctx, p principal.Principal, text string, imageIDs []uuid.UUID) (ModVerdict, error)
                               NewOutputMonitor(p principal.Principal, modelID string) OutputMonitor /* nil if self-moderated */ }
type OutputMonitor  interface{ Feed(text string) ModVerdict; Close(ctx context.Context) ModVerdict }
type Estimator      interface{ EstimateInput(modelID string, req llm.ChatRequest) int; EstimateText(modelID, text string) int }
```

`platform/redis.StreamPublisher` / `StreamReader`, `platform/redis.Invalidator` (topic `gen.cancel`), `platform/db.TxManager`, and a consumer-side `Enqueuer` (methods of `*queue.Client`) are used as defined in backend/SPEC §5–§6.

**Import note:** `generation/domain` may import only `catalog`, `usage`, and `pkg`. The `gateway` and `credit` request types are mirrored by thin adapters in `internal/app`.

## 5. Use-cases

### 5.1 `Start` (hot path; pre-provider budget ≤ 15 ms)
1. Validate: `Slot != nil`. `Kind ∈ {chat, agent}`. `m := catalog.Model(ModelID)`, `price := catalog.Price(ModelID)`.
2. `req := ContextBuilder.Build(Turn)`. Read-only, no tx.
3. If `AgentVersionID` is set, `req.Tools = ToolRuntime.Specs`.
4. Compute the estimate:
   - `estIn := Estimator.EstimateInput(m, req)`
   - `maxOut := min(m.MaxOutput, MaxOutputCap||∞)`
   - `fullMC := cost(estIn, maxOut)`. For agents, `fullMC = 3 × cost(estIn, maxOut)` (run budget).
   - `minMC := cost(estIn, 256)`
5. **tx#1** `TxManager.WithTx`:
   1. `TurnWriter.BeginTx(turn, ids)` writes the user message, the assistant placeholder, and the head.
   2. `INSERT generations(status='queued', …)`.
   3. `Reserver.Reserve{WorkspaceID, GenerationID, PriceID: price.ID, FullMC, MinMC, TTL: m.MaxDuration + 5m}`. Reserve **joins** the ambient tx.
   - `credits.insufficient` rolls everything back and returns 402 **before** any SSE header.
6. Fit the output: if `hold.AmountMC < fullMC`, then `maxOut = floor((hold − inCost) × 1000 / OutPer1K)` and `req.MaxOutputTokens = maxOut`.
7. Register the `run` in the shard (`shards[uuid[15] & 63]`), push `meta {generation_id, message_id, model_id, hold_mc, fallback_from:null, lane:0}` to the ring, subscribe the caller from `seq 0`, and spawn the run goroutine via the supervisor with `context.WithoutCancel(ctx)` plus a `m.MaxDuration` deadline.
8. Return the `Handle`. **Ownership of `Slot`, the hold, and the run now sits with the Manager.** On any error after step 5, the Manager releases the hold and the slot itself.

### 5.2 Run pipeline (`run.go`)
1. **Moderation gate:**
   - `ModSequential`: `CheckInput` must return `allow|warn` before the call.
   - `ModSpeculative`: start `CheckInput` in parallel with step 2. Buffer every provider event in `modgate` until the verdict arrives (budget 300 ms plus the provider's TTFB). Then flush, or on `block`, cancel the provider stream.
   - A block emits `error {code: moderation.blocked, retryable:false}`, the outcome becomes `failed`, and the charge is 0.
2. Call `Router.Stream({ModelID, AllowFallback, AllowedTiers, Chat: req, Priority, Need})`. Status becomes `running` (an async status write, §7). If `info.FallbackFrom != ""`, re-emit `meta` with `fallback_from`.
3. **Read loop** on `stream.Recv()`:
   - `Delta` → append to `content strings.Builder` (pre-grown to `maxOut × 4` bytes) and to the coalescer. On flush (≤ 20 ms or 1 KB), push `delta {"t":…}`.
   - `Reasoning` → `reasoning {"state":"thinking","elapsed_ms"}`, throttled to 1 per second. Raw reasoning text is never forwarded.
   - `Citation` → `citation`.
   - `ToolCall` → collected for the tool loop (§5.4).
   - `Usage` → stored.
   - `Done` → break.
   - `OutputMonitor` (non-nil for OSS models) is fed every delta. A `block` verdict cancels the stream and keeps the delivered text, charging the cancelled rate.
   - The first content event stamps `FirstTokenAt` and observes `gen_ttft_seconds` and `gen_gateway_overhead_seconds`.
4. **Finish:**
   1. Push `usage {in,out,credits_mc}`.
   2. Run **settlement** (§5.6).
   3. Push `done {status}`.
   4. Close the subscribers.
   5. `Slot.Release()`.
   6. Publisher final flush, then `StreamPublisher.Expire(key, 10m)`.
   7. Deregister from the shard after a 30 s grace so late local reattaches are served.

### 5.3 Ring buffer, fan-out, Redis (`ring.go`, `publisher.go`)
- **Ring:** capacity 2,048 events and ≤ 512 KB of data. The oldest events are evicted first. `seq` is a `uint64` that starts at 1 and becomes the SSE `id`.
- **Subscribers:** each has a buffered `chan sse.Event` of 256. Sends are **non-blocking**. When a buffer is full, the subscriber is closed (`sse_dropped_slow_total`) and the client reattaches. The generation is never blocked.
- **Publisher:** batches ring appends and calls `StreamPublisher.Append(ctx, "gen:"+id, batch)` every 50 ms or 64 events. Redis errors are counted and the generation continues. Reattach then degrades to local only.

### 5.4 Agent tool loop (`toolloop.go`)
**Caps:**
- `maxSteps = 8`
- `parallel ≤ 3` (errgroup `SetLimit(3)`)
- 20 s per-tool timeout
- 120 s wall clock
- `budgetMC = hold.AmountMC`

**Each step:**
1. Stream.
2. If `StopReason == tool_use`:
   1. Emit `tool {call_id,name,state:"running"}` per call.
   2. `ToolRuntime.Execute(ctx, call, scope)`.
   3. Emit `tool {state:"done", summary}`.
   4. Append the assistant `tool_call` parts and `tool` results to `req.Messages`.
3. `spent += ChargeFor(step usage) + Tool × calls`.
4. If `spent + nextStepEstimate > budgetMC`, or the step count or wall clock is exhausted, stop and finish `complete`. The final assistant text is whatever the model produced so far, plus a `tool` event with `summary:"budget reached"`.

Tool errors are returned to the model as `ToolResult{IsError:true}`. They do not fail the generation.

### 5.5 Weave (`StartCompare`, `compare.go`)
- Requires 2–3 lanes, each with its own `Slot` (chat acquires the extra slots, see the chat spec).
- **tx#1:**
  - One `TurnWriter.BeginTx` writes one user message and N assistant placeholders as siblings.
  - A parent `generations(kind='compare')` row, with no hold.
  - N lane rows (`kind='compare_lane', parent_id, lane`).
  - **N `Reserve` calls.** Any 402 rolls back all of them and returns `required_mc = Σ fullMC`.
- Each lane runs the §5.2 pipeline but pushes into the **parent's ring**, with `lane` set in every event's JSON. `meta` is emitted per lane and carries `parent_id` (= the compare id = parent generation id) and that lane's `message_id`.
- **Persistence:** lanes are **sibling assistant messages under one user message**, so unkept lanes remain reachable as knots in the thread. `POST /v1/compare/{id}/keep {lane}` only moves the conversation head.
- Lanes settle independently. The parent sends `done {status:"complete"}` after all lanes are terminal. A lane failure emits `error {lane}` and doesn't affect the other lanes.
- **Lane retry** = `POST /v1/messages/{laneMessageId}/regenerate` (a normal single-model generation creating another sibling); there is no compare-level retry.

### 5.6 Settlement (`settle.go`)
```go
err := tx.WithTx(ctx, func(ctx context.Context) error {
    st, err := settler.SettleTx(ctx, credit.SettleRequest{HoldID, GenerationID, ActualMC: charge}) // charge 0 ⇒ hold released, NO ledger entry
    if err != nil { return err }
    if st.AlreadySettled { return nil }                                                  // replay: nothing else to write
    res.CreditsMC = st.CapturedMC
    if err := finalizer.FinalizeTx(ctx, res); err != nil { return err }               // idempotent on status
    if err := usageRec.RecordTx(ctx, toUsageEvent(res, price, info)); err != nil { return err } // incl. PlanID, PriceID
    return repo.FinishTx(ctx, res)                                                       // status, error_code, timestamps
})
```
- `TxManager` retries `40001`/`40P01` 3 times.
- On a remaining failure, retry in memory (1 s, 2 s, 4 s). Then `enq.Insert(settle.retry{Result, HoldID, PriceID})` (consumer-side `Enqueuer`, backend/SPEC §5). If even the enqueue fails, keep retrying in memory until drain. After that, the hold's TTL expires and the sweeper releases it, so **the user is not charged**. This is logged at error level and counted.
- **Idempotency:** `SettleTx` captures only an `active` hold (rowcount check), and `FinalizeTx` updates only when `status='streaming'`. A replay is a no-op.

### 5.7 Attach / reattach (`GET /generations/{id}/stream`)
1. Authorize: `generations.user_id == p.UserID`, else `not_found`.
2. **Local run:** if `lastEventID ≥ ring.oldest−1`, replay from the ring and then go live. Otherwise, `StreamReader.Range(key, lastEventID)` for the gap, then the ring (dedupe by `seq`).
3. **Remote run** (on another instance): `Range` then `Follow` until `done`.
4. **Expired stream key** with a terminal status: emit one `done {status}`. The client then `GET`s the messages.
5. **Gap not retained anywhere:** emit `delta {"t": <full content so far>, "replace": true}` with the current `seq`, then continue live. This is an **additive SSE field**; the app must handle `replace`.

### 5.8 Cancel / Get / Drain
- **Cancel:**
  - If the run is local, call its `cancel(causeUserCancel)`.
  - Otherwise, `Invalidator.Publish("gen.cancel", genID)`. Every instance subscribes, and the owner cancels.
  - Respond `202`. Unknown or not-owned IDs return `not_found`. An already-terminal generation returns `202` (no-op).
- **Get:** returns `{id, status, kind, model_id, message_id, conversation_id, lane, parent_id, error_code, started_at, first_token_at, finished_at}`.
- **Drain** (01 §7.8), called after readiness goes false:
  1. `Start` returns `overloaded` (503).
  2. Push `reconnect {}` to all subscribers. Runs continue, and remote clients follow via Redis.
  3. After `GEN_DRAIN_TIMEOUT` (90 s), cancel survivors with `causeDrain`.
  4. Survivors settle partially, emit `error {code:"overloaded", retryable:true}` and `done {status:"interrupted"}`, then flush the publisher.

## 6. Transport

| Method | Path | Auth | RateClass | Idem | Timeout | Notes |
|--------|------|------|-----------|------|---------|-------|
| GET | `/v1/generations/{id}` | AuthRequired | read | — | 5 s | JSON view |
| GET | `/v1/generations/{id}/stream` | AuthRequired | read | — | `httpx.Streaming` | Reads `Last-Event-ID` (header) or `?last_event_id`. Uses `httpx.StreamSSE`. |
| POST | `/v1/generations/{id}/cancel` | AuthRequired | write | — | 5 s | 202 |

Event payloads match 01 §6.3 exactly, plus the additive `replace` flag on `delta`. They are pre-encoded with a pooled encoder.

## 7. Persistence

- **Table:** `generations` (01 §5.2), plus **added columns** `conversation_id uuid`, `message_id uuid`, and `idempotency_key text`.
- **Indexes:** `(user_id) WHERE status IN ('queued','running')` (01 §5.3), `(parent_id) WHERE parent_id IS NOT NULL`, and `(finished_at) WHERE finished_at IS NOT NULL` (for pruning).
- **Writes per generation:**
  - tx#1 insert.
  - One async `UPDATE … SET status='running', started_at` outside any tx. It is best-effort; on failure the settlement still sets the final state.
  - The final update inside the settlement tx.
- **Retention:** rows are pruned after 90 days by `generations.prune`, a new maintenance job that runs daily, in batches of 5k.

## 8. Jobs

| Kind | Queue | Args | Retry | Idempotency |
|------|-------|------|-------|-------------|
| `settle.retry` | default | `{result Result, hold_id, price_id, route_info}` | 10 attempts with exponential backoff up to 10 min | `SettleTx` hold-status check plus the `FinalizeTx` status check |
| `generations.prune` *(added)* | maintenance | — | default | `DELETE … LIMIT 5000` loop |

External generations (`image`, `doc_ingest`) are executed by their owners' jobs (`image.generate`, `doc.extract`/`doc.embed`); this module only writes their rows via `CreateExternalTx` / `FinishExternalTx`.

## 9. Concurrency & performance

- **Goroutines per generation:** 1 run/read loop, 1 publisher flusher, and N lanes for compare. The `httpx.StreamSSE` writer goroutines belong to httpx. Every goroutine starts through the supervisor (panic → `failed` + settle 0 + metric) and is checked with `goleak`.
- **Bounds:** `GEN_MAX_ACTIVE` per instance (6,000, matching the SSE pool). Over the bound, `Start` returns `overloaded`. Ring ≤ 512 KB per generation. Subscriber chan 256. Publisher batch 64.
- **Allocations:** the coalescer reuses a `bytes.Buffer` from a `sync.Pool`, and the SSE `Data` is encoded once per coalesced event and shared by all subscribers (immutable). The content builder is pre-grown.
- **Locks:** a shard RWMutex is held only for map get, put, and delete. Run state is owned by the run goroutine. Subscribers are attached through a run-local mutex.
- **Hot-path budget** (01 §13): pre-provider ≤ 15 ms p95 (context build ≤ 4 ms, tx#1 ≤ 5 ms). Gateway overhead p95 < 40 ms. Chunk → ring → subscriber is < 1 ms, plus coalescing (≤ 20 ms).

## 10. Security & abuse

- **Ownership:** every `Attach`, `Cancel`, or `Get` checks `user_id` and returns 404 otherwise (BE-AB-12).
- Holds are fitted to the balance, steps, budget, and wall clock are capped, and the max duration is enforced (BE-AB-04). Weave consumes N slots and N holds (BE-AB-05).
- Raw reasoning text is never streamed. Tool outputs are summarized in `tool` events and never echoed raw.
- The moderation gate runs before any token reaches the client in both modes (BE-AB-09).

## 11. Config

| Key | Default |
|-----|---------|
| `GEN_MAX_ACTIVE` | `6000` |
| `GEN_RING_EVENTS` / `GEN_RING_BYTES` | `2048` / `524288` |
| `GEN_SUB_BUFFER` | `256` |
| `GEN_COALESCE_MS` / `GEN_COALESCE_BYTES` | `20` / `1024` |
| `GEN_PUBLISH_MS` / `GEN_PUBLISH_BATCH` | `50` / `64` |
| `GEN_STREAM_TTL_AFTER_DONE` | `10m` |
| `GEN_MOD_GATE_BUDGET` | `300ms` |
| `GEN_AGENT_MAX_STEPS` / `GEN_AGENT_PARALLEL` / `GEN_AGENT_TOOL_TIMEOUT` / `GEN_AGENT_WALL` / `GEN_AGENT_BUDGET_MULT` | `8` / `3` / `20s` / `120s` / `3` |
| `GEN_MIN_OUTPUT_TOKENS` | `256` |
| `GEN_DRAIN_TIMEOUT` | `90s` |
| `GEN_REFUND_BELOW_TOKENS` | `20` |

## 12. Observability

- **Metrics:**
  - `gen_ttft_seconds{provider,model}`
  - `gen_gateway_overhead_seconds`
  - `gen_tokens_per_second{model}`
  - `gen_active{kind}`
  - `gen_fallback_total`
  - `gen_outcome_total{kind,status}`
  - `gen_mod_gate_wait_seconds`
  - `gen_mod_blocked_total{mode}`
  - `gen_settle_seconds`
  - `gen_settle_retry_total`
  - `gen_settle_lost_total`
  - `gen_ring_evictions_total`
  - `gen_reattach_total{source=local|redis|snapshot}`
  - `sse_dropped_slow_total`
  - `gen_tool_steps` (histogram)
  - `gen_drain_interrupted_total`
  - `credits_charged_mc_total{tier}`
- **Spans:**
  - `generation.start` (children: `context.build`, `tx1`)
  - `generation.run` (events: `mod_verdict`, `first_token`, `fallback`)
  - `generation.tool_step`
  - `generation.settle`
- **Log fields:** `generation_id`, `conversation_id`, `model_used`, `status`, `credits_mc`, `ttft_ms`. **Never content.**

## 13. Tests & acceptance checklist

- [ ] `ChargeFor` table tests for every row of 00 §6.5, including clamping to the hold and the < 20-token refund.
- [ ] Hold fitting: a low balance reduces `MaxOutputTokens`. Below `minMC`, the 402 arrives before SSE headers and no rows are persisted (rollback verified).
- [ ] Speculative gate: a provider event arriving before the verdict is buffered, flushed on allow, and never sent on block. Block results in charge 0 and status `failed/moderation.blocked`.
- [ ] Client disconnect mid-stream: the generation completes, settles, and the message is finalized. Reattach via `Last-Event-ID` returns the exact missing events, from local ring and from another instance via Redis.
- [ ] Ring overflow gap returns `delta{replace:true}` with the full content and then continues.
- [ ] A slow subscriber is dropped without stalling the generation (timing assertion). Other subscribers are unaffected.
- [ ] Cancel works locally and cross-instance (pub/sub). Partial charge = delivered tokens.
- [ ] Weave: N holds, a 402 rolls back all of them, `lane` is on every event, one lane's failure is isolated, and the parent `done` comes after all lanes.
- [ ] Agent loop honors steps, parallel ≤ 3, per-tool timeout, wall clock, and budget stop. Tool errors flow back to the model.
- [ ] Settlement idempotency: running settle twice (in-memory retry plus `settle.retry`) results in a single ledger debit and a single finalize.
- [ ] Drain: `reconnect` pushed, survivors `interrupted` at the deadline with partial settle, no goroutine leaks (`goleak`), and slots released (counter is 0).
- [ ] The slot is released exactly once on every path: success, error, panic, cancel, drain, and 402 after Start's step 5.
- [ ] Load (fake provider): 5,000 concurrent streams per instance with heap < 1 GB, gateway overhead p95 < 40 ms, and zero settle losses.

## Abuse hardening (from docs/specs/03-abuse-hardening.md)

- Stream reattach ≤2 concurrent per generation and ≤30/min per user; >3 reattaches in 10 s → 429; agent loop detection (same tool + args 3×) stops the run; web_search and url_fetch ≤5 each per run. Canonical matrix row: 03 §3; bounds: 03 §7.


## Device-only images (overrides earlier sections)

Image parts flow in memory only (`llm.Part.Data`) and are never persisted. The `image` SSE event carries `image_id, download_token, sha256, width, height, blurhash, bytes`. A new terminal status `expired_undelivered` triggers a refund.
