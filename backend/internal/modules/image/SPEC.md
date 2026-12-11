# image — Implementation Spec

> Folder: `backend/internal/modules/image/` · Parent: 01 §4.8, §5.2, §6.2–6.3 · Product: 00 §5, §6 · Backlog: BE-201 · Status: Draft v0.1

## 1. Purpose and boundaries

**Owns:**
- Text→image generation jobs, including variations from a source image.
- Holds and settlement for images.
- Output storage, WebP derivatives, and blurhash.
- The OSS output-safety check.
- The `images` table, the gallery, signed URLs, deletion, and progress events.

**Does NOT own:**
- Image model calls (`gateway.Router.Image`):
  - **Bronze** has no image generation (`ImagesPerDay=0`); Silver and Gold use OpenRouter image models.
  - **Paid** uses image-capable models via OpenRouter.
  - Verify each upstream's current image-output API shape for the chosen models.
- Wallet math (`credit`).
- Prompt-policy logic (`moderation`).
- Thread messages (`chat`, reached through the `ThreadSink` port).
- Push delivery (`notification`).
- The SSE transport (`generation.Attach` + `platform/httpx`).

## 2. Files to create

```
image/
├── module.go
├── domain/
│   ├── entities.go     # Image, Job, Aspect, Quality, Style
│   ├── styles.go       # static style-preset table (id → prompt suffix, i18n key, swatch)
│   ├── ports.go        # Router, Reserver, Moderator, Storage, ThreadSink, ExternalGen, StreamPublisher
│   └── errors.go
├── app/
│   ├── service.go              # facade: Gallery, Get, Delete, Styles
│   ├── usecase_request.go      # RequestGeneration (API path)
│   └── usecase_run.go          # RunJob (worker path)
├── infra/
│   ├── repo_gorm.go, models_gorm.go
│   ├── vips.go                 # govips: WebP display + thumb, decode guard
│   ├── blurhash.go             # buckket/go-blurhash (4×3 components on a 32-px thumb)
│   ├── jobs.go                 # image.generate, image.purge
│   └── metrics.go
└── transport/ handler.go, dto.go, routes.go
```

## 3. Domain model

```go
type Aspect  string // "1:1" | "4:5" | "16:9" | "9:16"   → mapped per model to provider sizes (catalog capability image_sizes)
type Quality string // "standard" | "hd"                  (hd: Gold / Team)
type Image struct {
    ID, WorkspaceID, UserID, GenerationID uuid.UUID
    Prompt, ModelID string; Width, Height int
    StorageKey, DisplayKey, ThumbKey, Blurhash string   // original kept byte-exact (provenance), display/thumb = WebP
    Safety map[string]any; CreatedAt time.Time; DeletedAt *time.Time
}
type JobArgs struct { // River args for image.generate
    GenerationID, WorkspaceID, UserID, HoldID uuid.UUID
    ConversationID, AssistantMessageID *uuid.UUID
    ModelID, Prompt, Style string; Aspect Aspect; Quality Quality; N int; SourceImageID *uuid.UUID
    Priority int; CreatedAt time.Time
}
```

**Lifecycle**, using the `generations` row: `queued → running → complete | failed | cancelled`.

- Per-image results are written as they finish.
- **Charge rule:** `actual_mc = delivered_images × unit_mc`, where `unit_mc = price.ImageMC × quality_multiplier(model)`.
- Images blocked by the output classifier and images the provider failed to produce are **not charged**.

## 4. Ports and contracts

**Consumed, canonical** (backend/SPEC §5):
- `gateway.Router.Image(ctx, gateway.ImageRouteRequest) (llm.ImageResult, gateway.RouteInfo, error)`
- `credit.Reserve`, `credit.SettleTx`, `credit.Release`
- `moderation.CheckInput`
- `catalog.Model`, `catalog.Price`
- `entitlement.For`
- `file.GetReady` / `file.Open` (source image for variations)
- `usage.RecordTx`
- `notification.EnqueueTx`
- `db.TxManager`
- `Enqueuer` (`InsertTx`/`Insert`, methods of `*queue.Client`)
- `redis.StreamPublisher`

**Consumed, new** (other folders must provide these):

```go
// generation facade — lets non-chat jobs own a generations row and reuse GET /generations/{id}/stream
type ExternalGen interface {
    CreateExternalTx(ctx context.Context, g generation.External) error // External{ID, WorkspaceID, UserID, Kind:"image", ModelID, HoldID, ParentID?}
    FinishExternalTx(ctx context.Context, id uuid.UUID, status generation.Status, errorCode string) error
}   // both are canonical on generation.Manager (generation SPEC §4, backend/SPEC §5)
// moderation facade addition — image output safety (canonical signature in moderation SPEC §4)
CheckImage(ctx context.Context, subj moderation.Subject, img []byte, mime string) (moderation.Verdict, error)
// chat implements; wired in internal/app (image never imports chat)
type ThreadSink interface {
    RecordImageTurnTx(ctx context.Context, conversationID, userID uuid.UUID, prompt string, generationID uuid.UUID) (assistantMsgID uuid.UUID, err error)
    CompleteImageTurnTx(ctx context.Context, assistantMsgID uuid.UUID, imageIDs []uuid.UUID, status string) error
}
```

**Event stream.** The job publishes `sse.Event`s to the Redis Stream `gen:{generation_id}`. The format, `MAXLEN ~2000`, and the 10-min post-`done` TTL match `generation`, so `generation.Attach` replays it unchanged. Event IDs are monotonic; on a retry the job resumes from the last ID in the stream (`XREVRANGE … COUNT 1`).

## 5. Use-cases

**RequestGeneration** — `POST /images/generations`. Target p95 < 60 ms, excluding moderation.
1. Validate:
   - `prompt` is 1–2,000 runes after trimming.
   - `n` is 1–4.
   - `aspect` is supported by the model.
   - `style` exists in `styles.go`.
   - `quality=hd` requires entitlement.
   - `model.modes ∋ image` and `model.tier ∈ ent.Tiers`, else `plan.model_not_allowed`.
2. **Daily cap** per tier (`ImagesPerDay`): Redis `INCRBY img:day:{user}:{yyyymmdd} n` with TTL 48 h. If the result exceeds the cap → `DECRBY` + `plan.limit_exceeded{limit:"images_per_day"}`.
3. **Backpressure:** read the cached depth of the `images` queue (2 s TTL). Depth > `IMAGE_QUEUE_MAX` → `503 overloaded` + `Retry-After: 5`. Bronze requests are shed first (at 70% of the max).
4. **Moderation:** `CheckInput` runs **sequentially** for every plan. Images are async, so latency is not critical. `block` → `422 moderation.blocked` and no charge.
5. **Reserve:** `price := catalog.Price(model)`. `FullMC = MinMC = n × unit_mc` (no partial image batches). `TTL = 30m`. Insufficient → `402 credits.insufficient` + compensating `DECRBY`.
6. **One tx:**
   - `ExternalGen.CreateExternalTx(kind "image", status queued)`.
   - If `conversation_id` is set: `ThreadSink.RecordImageTurnTx`.
   - `enq.InsertTx(image.generate, Priority: plan→{Gold/Team:1, Silver:2, Bronze:3})`.
   - If the tx fails → `credit.Release` + `DECRBY`.
7. Publish the `meta` event (`generation_id`, `model_id`, `hold_mc`, `lane:0`) and `image{progress:0.05}`.
8. Return `202 {generation_id, hold_mc, stream_url:"/v1/generations/{id}/stream"}`.

**RunJob** — `image.generate` worker. Steps marked *(idempotent)* are safe to retry.
1. Load the generation. If it is already terminal → return nil.
2. If `now − CreatedAt > 25 min` (hold close to expiry) → `Release` + `FinishExternalTx(failed, "generation.expired")` + `error` event.
3. Set `running` and emit `image{progress:0.1}`.
4. Start a **progress ticker**: synthetic progress up to 0.9 based on the model's p50 latency from catalog metrics, emitted every 1.5 s. Providers expose no real progress.
5. **Checkpoint** *(idempotent)*: for `i < n`, if the original at key `img/{ws}/{gen}/{i}/original` already exists (`Head`), skip the provider call for that index. Retries never pay the provider twice for stored outputs.
6. **Provider call:** `Router.Image` with `ImageRouteRequest{ModelID, Prompt+style suffix, Size(aspect), Quality, N: missing, SourceImage?}`.
7. **Store each output:**
   - Base64 outputs are decoded. URL outputs are streamed through an `io.Pipe` to `storage.Put`, limited to 20 MB, so the image is never fully buffered.
   - The original bytes are stored **unchanged**, which preserves the provider's C2PA/watermark.
8. **Derivatives** (libvips): display WebP q90 (long edge ≤ 2048) and thumb WebP q75 (384 px), metadata stripped. Blurhash is computed from a 32 px decode.
9. **Output safety:** if the model is not self-moderated (`!capabilities.SelfModerated`, catalog SPEC — i.e., OSS), run `CheckImage` on the display derivative. `block` → delete the objects for that index, mark it `blocked`, don't charge, write a moderation event, and apply the strike ladder.
10. **Settle tx:**
    - Insert `images` rows for the delivered outputs.
    - `credit.SettleTx({HoldID, GenerationID, ActualMC: delivered × unit_mc})`.
    - `usage.RecordTx({Mode:"image", Images:delivered, CreditsMC, ProviderCostUSDMicros, LatencyMs})`.
    - `ThreadSink.CompleteImageTurnTx`.
    - `FinishExternalTx(complete | failed if delivered == 0)`.
    - `notification.EnqueueTx({Type:job_done, UserID, Data:{generation_id}})`.
11. **After commit:** for each image, emit `image{image_id, progress:1, thumb_url, blurhash, width, height}`, then `usage` and `done{status}`, then `Expire(gen:{id}, 10m)`. If `delivered == 0`, also `DECRBY` the daily cap.

**Errors:**
- A retryable provider error before any output is stored → the River retry (≤ 3) repeats the job.
- A final failure → `Release` + `FinishExternalTx(failed, code)` + an `error{code, retryable:false}` event.

**Gallery and Get:**
- Signed CDN URLs (`storage.SignedURL`, TTL 15 min) for display and thumb. Original-download URLs are minted only on `GET /images/{id}?download=1`.
- `expires_at` is returned so the app refreshes silently.

**Delete:** soft delete + `image.purge` scheduled 24 h later (objects removed, then the row is hard-deleted).

## 6. Transport

| Method | Path | RateClass | Idempotency | Timeout | Priority |
|--------|------|-----------|-------------|---------|----------|
| POST | `/v1/images/generations` | gen | IdemRedis | 5 s | Gen |
| GET | `/v1/images` | read | — | 2 s | Normal |
| GET | `/v1/images/{id}` | read | — | 2 s | Normal |
| DELETE | `/v1/images/{id}` | write | — | 2 s | Normal |

**Request:** `{prompt, model_id, size:"1:1|4:5|16:9|9:16", n:1..4, style?, quality?:"standard|hd", conversation_id?, source_image_id?}`. Using `size` for the aspect code keeps the 01 field name.

**Image DTO:** `{id, generation_id, prompt, model_id, width, height, url, thumb_url, blurhash, expires_at, created_at}`.

Progress is read through `GET /v1/generations/{id}/stream`. The `image` event follows 01 §6.3, plus the additive fields `thumb_url`, `blurhash`, `width`, and `height`.

## 7. Persistence

- **Table** `images` (01 §5.2). Add columns `display_key text`, `quality text`, `style text`, `aspect text`.
- **Indexes:**
  - `(user_id, id DESC) WHERE deleted_at IS NULL` for the gallery.
  - `(generation_id)` for idempotent settle checks.
  - `(deleted_at) WHERE deleted_at IS NOT NULL` for purge.
- **Gallery query (keyset):**
  ```sql
  SELECT id, generation_id, prompt, model_id, width, height, display_key, thumb_key, blurhash, created_at
  FROM app.images
  WHERE user_id = $1 AND workspace_id = $2 AND deleted_at IS NULL AND ($3::uuid IS NULL OR id < $3)
  ORDER BY id DESC LIMIT $4;   -- limit ≤ 60
  ```
- **Settle idempotency:** `credit.SettleTx` no-ops on an already-captured hold. Image inserts use `ON CONFLICT (generation_id, idx) DO NOTHING`, so add an `idx smallint` column and `UNIQUE (generation_id, idx)`.

## 8. Jobs

| Kind | Queue | Max attempts | Notes |
|------|-------|--------------|-------|
| `image.generate` | images (32 workers) | 3 | River priority by plan. Unique by `generation_id`. |
| `image.purge` | default | 10 | Scheduled 24 h after delete. Also invoked by account deletion. |

## 9. Concurrency and performance

- API path: one Redis round-trip (cap), one moderation call, one reserve tx, one enqueue tx. No provider I/O on the request path.
- **Worker bounds:** 32 `images` workers per process. libvips concurrency 2, cache off, ≤ 128 MB per job. Provider slots are enforced by `gateway` (bounded wait). On slot timeout the job retries with backoff.
- Bytes are streamed (`io.Pipe`) and never base64-re-encoded server-side. Buffers come from `sync.Pool`.
- **Queue backpressure:** `IMAGE_QUEUE_MAX` (default 2,000 available jobs). Bronze is shed at 70%.

## 10. Security and abuse

- **Prompts:** moderation is sequential, for every plan. The strike ladder applies to repeated blocks (BE-AB-09).
- **Outputs:** the OSS output classifier runs. Hosted providers' own filters are respected.
- **Cost:** a hold covers all `n` before the job runs. Daily caps apply per tier. The plan-priority queue sheds Bronze first under load (BE-AB-04, BE-AB-14).
- **Storage access:** buckets are private. Only short-lived signed URLs are issued. Keys contain no user text.
- **Variations:** `source_image_id` must come from `file.GetReady` (scanned and re-encoded) or be one of the user's own `images`.

## 11. Config

| Key | Default |
|-----|---------|
| `IMAGE_HOLD_TTL` | `30m` |
| `IMAGE_JOB_DEADLINE` | `25m` |
| `IMAGE_QUEUE_MAX` | `2000` |
| `IMAGE_SIGNED_URL_TTL` | `15m` |
| `IMAGE_THUMB_EDGE` | `384` |
| `IMAGE_DISPLAY_EDGE` | `2048` |
| `IMAGE_MAX_DOWNLOAD_BYTES` | `20MiB` |
| `IMAGE_PURGE_DELAY` | `24h` |

## 12. Observability

- **Metrics:**
  - `image_requests_total{model,result}`
  - `image_queue_depth{priority}`
  - `image_job_seconds{model}`
  - `image_delivered_total{model}`
  - `image_blocked_total{stage=prompt|output}`
  - `image_credits_mc_total{model}`
  - `image_retry_total`
- **Spans:** `image.request`, `image.job` (children: `gateway.image`, `storage.put`, `vips.derive`, `moderation.check_image`, `db.settle`).
- **Log fields:** `generation_id`, `model_id`, `n`, `delivered`, `result`. **No prompt text.**

## 13. Tests and acceptance checklist

- [ ] `n=4` with a balance for 3 → `402`, no job, the daily counter is compensated.
- [ ] A Bronze image request → `plan.limit_exceeded`. An `hd` request on Silver → `plan.limit_exceeded`.
- [ ] A blocked prompt → `422`, no hold.
- [ ] Happy path (fake provider): `meta` → progress → 4× `image` → `usage` → `done`. Exactly one ledger debit of `4 × unit_mc`.
- [ ] The provider returns 3 of 4 → charged for 3. The OSS classifier blocks 1 → charged for the rest. 0 delivered → hold released, `failed`.
- [ ] The worker crashes after storing 2 originals → the retry calls the provider for only the 2 missing images.
- [ ] A job starting after 25 min → released + `generation.expired`.
- [ ] Reattach via `/generations/{id}/stream` with `Last-Event-ID` replays the missing events from another instance.
- [ ] The original bytes are byte-identical to the provider output. The display/thumb WebP has no metadata. Blurhash decodes.
- [ ] The gallery keyset is stable under concurrent inserts. Signed URLs expire at the TTL.
- [ ] Delete → hidden immediately. The objects and row are gone after the purge.
- [ ] Load: 500 queued jobs with plan priorities → Gold p95 wait < Bronze p95 wait. `goleak` and `-race` are clean.

## Abuse hardening (from docs/specs/03-abuse-hardening.md)

- ≤4 queued image jobs per user; images/day ceiling (2/60/200); prompt ≤2,000 chars; Bronze has no image generation. Canonical matrix row: 03 §3; bounds: 03 §7.


## Device-only images (overrides earlier sections)

Generated bytes go only to a Redis buffer (`img:buf:{id}`, TTL 10 min, ≤8 MB, ≤4 undelivered per user) with a single-use token. They are delivered via `GET /v1/images/{id}/content?token=` and deleted after a full send. Not delivered within the TTL → `expired_undelivered` and the hold is released or the ledger reversed. Storage, thumbnails, CDN, signed URLs and `storage_key/thumb_key/display_key` are removed; only metadata and blurhash are kept. Jobs `image.purge` and `file.gc` no longer apply to images.
