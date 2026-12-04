# 01 · Backend Specification — Go (Gin) + PostgreSQL

> Status: **Draft v0.1** · 2026-11-25 · Business rules come from [00 Product](00-product-spec.md). The client is specified in [02 Mobile App](02-mobile-app-spec.md).

---

## 1. Scope

**In scope:**
- The public API for the Android app (and a future web client).
- The streaming gateway to AI providers.
- Credits, billing, and payments.
- Background jobs.
- The admin API.

**Out of scope:** the marketing site and the analytics warehouse (this spec covers only the export from it). The admin web console is in scope: the web app serves it at `/admin` as a lazily loaded part of the same React app, talking only to `/admin/v1` (see `backend/internal/modules/admin/SPEC.md`).

**Design priorities, in order:**
1. Correctness of money and credits.
2. Security and anti-abuse.
3. Latency.
4. Throughput.
5. Cost.

---

## 2. Architecture

### 2.1 Style
A **modular monolith** with hexagonal modules. One Go module produces three binaries:

| Binary | Role |
|--------|------|
| `api` | HTTP API, SSE streaming, in-process generation manager (chat must stay in-process for latency) |
| `worker` | River job workers: images, document ingestion, payments reconciliation, renewals, rollups, sweepers |
| `migrate` | Schema migrations (run as a pre-deploy job) |

Why a monolith: in-process calls keep latency low and operations stay simple, while module seams stay clean. The streaming gateway is the first candidate for extraction if profiling ever justifies it (BE-307).

### 2.2 Topology

```
Android app ──HTTPS (HTTP/2, TLS 1.3, SPKI-pinned)──► Edge: CDN/WAF + L7 LB (idle timeout ≥ 300 s for SSE)
                                                          │
                          ┌───────────────────────────────┴──────────────────────────────┐
                          ▼                                                              ▼
                   api × N (stateless)                                             worker × M
          ┌─────────────┼──────────────────┐                                  │
          │             │                  ▼                                  │
          │             │      Provider Gateway (in-proc) ─► OpenRouter (paid: GPT, Claude, Gemini… by slug)
          │             │                                 └► Hugging Face Inference (free: open-source models; embeddings; safety classifier)
          │             ▼                                                     │
          │     Redis / Valkey: rate limits, concurrency slots, session denylist, OTP, stream fan-out (Streams), cache invalidation
          ▼                                                                   ▼
   PostgreSQL primary (+pgvector, pg_trgm) ──► read replica (analytics/history reads) ◄── River job tables live here too
          │
   Object storage (S3-compatible, private buckets, presigned URLs) ── CDN (signed URLs) for generated images
```

### 2.3 Chat generation lifecycle (hot path)

```
POST /v1/conversations/{id}/messages   (Accept: text/event-stream, Idempotency-Key)
 1  Middleware: request-id → recover → ingress limiter → JWT verify (local, EdDSA) → body limit
 2  ONE Redis round-trip (Lua): session-denylist check + GCRA rate limits (user, ip, route) + per-user concurrency slot
 3  Entitlements from in-process cache (model tier allowed? input size within plan?)
 4  Load context: recent messages (keyset, single indexed query) + cached summary
 5  DB tx#1 (short): insert user message + assistant placeholder(status=streaming) + generation row + credit hold
 6  Respond 200 + SSE headers; send `meta` event
 7  Generation Manager (detached ctx: context.WithoutCancel) acquires provider-pool slot (bounded wait)
 8  In parallel: provider stream starts AND moderation pre-check runs ("speculative moderation");
    tokens are buffered until the verdict arrives, then flushed — TTFT ≈ max(provider TTFT, moderation), not the sum
 9  Stream: provider chunks → normalized events → per-generation ring buffer → (a) SSE writer, coalesced ≤ 20 ms
    (b) Redis Stream gen:{id} batched every 50 ms (for reattach from any instance)
10  Finish: DB tx#2 (short): finalize assistant message, capture hold, ledger entry, usage_event
11  Release provider slot + user concurrency slot; send `usage` + `done`
```

**Invariants:**
- **No DB transaction is ever open during a provider, gateway, or Redis network call.**
- Client disconnect does **not** cancel the generation. The client can reattach. Only an explicit cancel stops it.

### 2.4 Tech stack

| Concern | Choice | Notes |
|---------|--------|-------|
| Language | Go (latest stable, ≥ 1.26) | **PGO** enabled with a profile from production |
| HTTP | Gin via `gin.New()` (never `gin.Default()`) on `net/http` | Custom middleware chain, `SetTrustedProxies` set explicitly |
| JSON | Gin build tag `sonic` (amd64) or `go_json` | Chosen by benchmark (BE-STD-14) |
| Database | PostgreSQL 17+ (**18 preferred**: native `uuidv7()`, async I/O) | Extensions: `pgvector ≥ 0.8`, `pg_trgm`, `pg_stat_statements`, `citext` |
| Driver/pool | `pgx/v5` + `pgxpool` | One pool shared by GORM (`stdlib.OpenDBFromPool`) and River |
| ORM | **GORM v2** (`gorm.io/driver/postgres` on the pgx pool) | Rules in §8.2–8.4 |
| Migrations | `goose`, SQL files | Expand/contract, `CREATE INDEX CONCURRENTLY` |
| Jobs | **River** (Postgres-native, transactional enqueue) | Separate queues with bounded workers |
| Cache, limits, fan-out | Redis 7 / Valkey 8 | `go-redis/v9`, `redis_rate` (GCRA), Lua scripts |
| In-process cache | `otter` (or `ristretto`) + `singleflight` | Catalog, plans, entitlements |
| Object storage | S3-compatible (R2 / S3 / Supabase Storage) | Presigned PUT/GET only |
| AI upstreams | **OpenRouter** for paid tiers and **Hugging Face Inference Providers** for the Bronze tier (open-source models). Both are OpenAI-compatible and share one thin SSE client. | We build and host **no** models and integrate no vendor APIs directly. Everything sits behind the `Provider` port. |
| Validation | `go-playground/validator` (Gin binding) + domain validators | |
| Auth | `golang-jwt/jwt/v5` (EdDSA), opaque refresh tokens | |
| Resilience | `sony/gobreaker/v2`, `x/sync/semaphore`, `x/sync/errgroup`, `x/sync/singleflight` | |
| IDs | UUIDv7 (`google/uuid` `NewV7`) | Time-ordered keys keep B-tree inserts compact |
| Observability | `log/slog` (JSON), OpenTelemetry (`otelgin`, GORM OTel plugin), Prometheus, **Grafana Pyroscope** | |
| Testing | `testify`, `testcontainers-go`, `goleak`, `rapid`, `k6` | |
| Supply chain | `golangci-lint`, `gosec`, `govulncheck`, Trivy, Syft (SBOM), cosign | |
| Runtime | Distroless, non-root, read-only rootfs | Kubernetes or a managed container platform. `api` is static (`CGO_ENABLED=0`); the `worker` links libvips (CGO) and runs on `distroless/cc`, with `clamd` and document-extractor sidecars plus an egress proxy for agent tools (deploy SPEC). |

### 2.5 Repository layout

```
backend/
├── cmd/{api,worker,migrate}/main.go        # wiring only; no business logic
├── api/                                     # → symlink/copy of /api/openapi.yaml + codegen config
├── internal/
│   ├── app/                                 # composition root, lifecycle, graceful shutdown
│   ├── config/                              # typed config, validated at boot
│   ├── platform/                            # infrastructure adapters (no business rules)
│   │   ├── db/          (pgxpool, gorm, tx manager, explicit replica routing)
│   │   ├── redis/       (client, lua scripts, streams)
│   │   ├── queue/       (river setup, job registry)
│   │   ├── storage/     (s3 presign, put/get)
│   │   ├── httpx/       (server, middleware, sse writer, problem+json)
│   │   ├── integrity/   (Play Integrity verifier)
│   │   ├── guard/       (one-RTT Lua admission: rate limits, concurrency slots, denylist; ingress limiter; shedding)
│   │   ├── messaging/   (sms, email, push adapters)
│   │   └── observability/ (slog, metrics, otel, pyroscope, pprof admin server)
│   ├── modules/
│   │   └── <module>/                        # auth, user, workspace, catalog, gateway, generation, chat,
│   │       ├── domain/    entities, value objects, domain errors, ports (interfaces)   # image, document, agent,
│   │       ├── app/       use-cases (services), orchestrates ports                      # entitlement, subscription,
│   │       ├── infra/     GORM repositories, external adapters                          # payment, credit, usage,
│   │       └── transport/ Gin handlers, DTOs, route registration                         # moderation, file, notification,
│   └── pkg/                                  # shared kernel: ids, money, credits, cursor, clock,       # remoteconfig, admin
│                                             # apperr, principal, llm (normalized provider types)
├── migrations/                               # goose SQL
├── test/{integration,load(k6),fixtures,fakeprovider}/
└── deploy/{docker,helm}/
```

---

## 3. Clean code standards

| ID | Rule |
|----|------|
| BE-STD-01 | **Dependency rule:** `transport → app → domain ← infra`. `domain` imports nothing from Gin, GORM, Redis, or SDKs. A linter (depguard) enforces this. |
| BE-STD-02 | Interfaces are **defined by the consumer** (in `domain`) and kept small (1–3 methods). Constructor injection only. No package-level mutable state, except the metrics registry. |
| BE-STD-03 | `context.Context` is the first parameter on every I/O call. No `context.Background()` in request paths. Detached work uses `context.WithoutCancel(ctx)` plus its own deadline. |
| BE-STD-04 | Errors: wrap with `%w`. Domain errors are typed (`ErrInsufficientCredits{Required, Available}`). Mapping to HTTP happens in one place (`httpx/problem`). Never `panic` for control flow. |
| BE-STD-05 | Handlers stay thin: bind → validate → call one use-case → map response. No SQL in handlers or use-cases. |
| BE-STD-06 | GORM models live in `infra` and map to domain entities. Mapping is explicit (no reflection mappers). |
| BE-STD-07 | Money and credits use the `int64` value types `money.Poisha` and `credits.MC`. Floats are banned (lint rule). |
| BE-STD-08 | Time comes from an injected `Clock`. Store `timestamptz` in UTC. Asia/Dhaka applies only at the edges (resets, invoices). |
| BE-STD-09 | Every goroutine has an owner, a cancellation path, and panic recovery (§7.1). Bare `go func()` in request paths fails review. |
| BE-STD-10 | Config is typed and validated at boot (fail fast). Secrets are never logged. Every option has a documented default. |
| BE-STD-11 | Naming: packages are singular nouns. No `util`/`common` packages. Files are ≤ ~400 lines. Functions are ≤ ~60 lines unless justified. |
| BE-STD-12 | Lint gate (`golangci-lint`): `govet`, `staticcheck`, `errcheck`, `gosec`, `revive`, `gocritic`, `bodyclose`, `sqlclosecheck`, `noctx`, `contextcheck`, `depguard`, `prealloc`, `perfsprint`. |
| BE-STD-13 | Tests are table-driven. Repositories are tested against real Postgres (testcontainers). `-race` is always on in CI. `goleak` runs in every package with goroutines. |
| BE-STD-14 | Performance changes need a benchmark (`go test -bench`, `benchstat`) or a profile diff in the PR. |
| BE-STD-15 | **Definition of done (endpoint):** in OpenAPI, authz test, rate-limit class assigned, metrics and trace spans, error codes documented, load-tested if on a hot path. |

---

## 4. Modules (itemized)

### 4.1 `auth` — identity and sessions (BE-AUTH)
- **Methods:**
  - **Phone OTP** (SMS, `+880` only at launch). This is a toll-fraud guard.
  - **Google Sign-In**: verify the ID token against Google JWKS. ID tokens from Android Credential Manager carry our **server (web) OAuth client ID** as `aud` (the Android client ID appears as `azp`), so `GOOGLE_OAUTH_CLIENT_IDS` must include the web client ID.
  - **Email OTP** as a fallback.
  - Passkeys in Phase 3.
- **OTP:**
  - 6 digits, TTL 5 min, ≤ 5 attempts.
  - Stored in Redis as `HMAC-SHA256(code, pepper)`, compared in constant time.
  - Responses are uniform, so they never reveal whether an account exists.
  - Send limits are in §10.
- **Access token:**
  - JWT signed with **EdDSA (Ed25519)**, TTL 15 min.
  - Claims: `sub, sid, did, wid, rt, typ, iat, exp, aud, iss, jti`. `sid` is the **session family ID**, stable across refreshes. `did` = device ID, `rt` = risk tier, `typ` = `access`.
  - `kid`-based rotation with 2 active keys.
  - Verification is local, with no DB hit.
- **Refresh token:**
  - 256-bit random, stored as SHA-256.
  - **Rotated on every use** and bound to `device_id`.
  - **Reuse detection** revokes the whole token family and raises a security alert.
  - Sliding TTL 30 days, absolute TTL 90 days.
- **Revocation:** revoked `sid`s go into a Redis denylist until the access token's `exp`. The check happens in the same Lua round-trip as rate limiting.
- **Step-up:** delete account, change phone, BYOK, and payout-like admin actions require an OTP no older than 5 minutes. The client obtains a short-lived, single-use step-up token (`/auth/step-up/send` + `/auth/step-up/verify`) and sends it as `X-Step-Up-Token`; without it the API returns `auth.step_up_required` (401).
- **Device limits:** sessions per plan are capped (00 §5). Signing in on a new device beyond the cap revokes the oldest session, after user confirmation.

### 4.2 `user` / `device` (BE-USR)
- Profile (name, locale, theme), soft delete, and an account deletion job (hard-delete ≤ 30 days, objects purged, ledger anonymised but retained for accounting).
- Each device stores its install ID, app version, model, push token, last Play Integrity verdict, and `risk_tier` (`trusted | standard | limited`).
- Data export job: produces a ZIP of JSON and Markdown in object storage and sends a signed link by push and in-app.

### 4.3 `workspace` (BE-WS)
- **Every user gets a personal workspace at signup.** The wallet, subscription, files, and agents belong to a workspace, not to a user, so Teams (Phase 3) needs no data migration.
- Roles: `owner | admin | member`. Invites use single-use, expiring, hashed tokens.

### 4.4 `catalog` — models and pricing (BE-CAT)
- `models` is data-driven: provider, provider model ID, tier, modes, capabilities (`vision, files, tools, reasoning, image_out, bangla_quality`), context window, max output, status, sort, fallback chain.
- **No model ID is hard-coded in code.** Adding a model is a catalog row plus a pricing row.
- Prices are versioned (`model_prices`). `GET /v1/models` is served from an in-process cache with an `ETag` (it is about 10 KB and changes rarely).
- Kill switch per model or provider (status `disabled`/`degraded`) propagates via Redis pub/sub in under 2 seconds.

### 4.5 `gateway` — provider integrations (BE-GW)
```go
// domain/ports.go (sketch)
type Provider interface {
    ID() string
    Capabilities() Caps
    StreamChat(ctx context.Context, req ChatRequest) (ChatStream, error)
    GenerateImage(ctx context.Context, req ImageRequest) (ImageResult, error)
    Embed(ctx context.Context, req EmbedRequest) (EmbedResult, error)
}
type ChatStream interface {
    Recv() (Event, error) // Event{Kind: Delta|Reasoning|ToolCall|Citation|Usage|Done}
    Close() error
}
```
- **Two upstream adapters** share one OpenAI-compatible streaming client, each with its own config:
  - **`openrouter`** serves the **paid tiers**: chat, code, vision, and image-capable premium models. `provider_model_id` = the OpenRouter slug (e.g. `anthropic/…`, `openai/…`, `google/…`).
  - **`huggingface`** serves the **Bronze tier**: open-source models through HF Inference Providers (`https://router.huggingface.co/v1`, HF token), with dedicated Inference Endpoints as the scale-up path. `provider_model_id` = the HF repo id. HF also serves the **embedding model** (all tiers), and the **moderation classifier**. Bronze has no image generation.
- **Routing rule:** `models.upstream` ∈ {`openrouter`, `huggingface`}.
  - Bronze traffic is **never** routed to OpenRouter. Entitlement enforces this, and the gateway checks it again.
  - Bronze fallback stays within HF. Paid fallback stays within OpenRouter, with HF allowed only where the catalog permits.
- **Recommended Bronze lineup** (validate with the Bangla and English eval before launch; catalog rows only, never in code):
  - Chat: an 8B-class Llama 3.x instruct, a 7B-class Qwen2.5/Qwen3 instruct, and a small Gemma instruct.
  - Embeddings: a multilingual e5/bge model.
  - Moderation: a Llama Guard–class safety model.
  - Images: none (Bronze excludes image generation).
- **OpenRouter request features** we use:
  - the fallback list `models`
  - `provider` routing preferences, including disallowing data collection / preferring zero-retention endpoints
  - cache hints where the model supports them
  - **Verify the current field names in OpenRouter's docs.**
- **Catalog sync:** the `catalog.sync` job pulls OpenRouter's models endpoint (prices, context length, modalities). Changes land as *pending* and an admin reviews them before enabling. HF models are added manually. Their cost basis is HF's billed usage, or the dedicated endpoint's hourly cost amortized over expected tokens. Credit rates for both follow 00 §6.2.
- **Cost:** taken from the upstream's returned usage/cost data when present, otherwise computed from the catalog price.
- **HF rate limits and cold starts:** 429 or a 503 "loading" response puts the request in a short Bronze-tier queue with backoff before the first token. If it still fails, the app shows the "busy" UX (`overloaded`).
- **Normalized format:** roles `system|user|assistant|tool`, and parts `text|image|file|tool_call|tool_result`. Adapters translate tool schemas, stop reasons, and usage (including cached and reasoning tokens).
- **Key pools (optional):** one or more keys per upstream (OpenRouter keys, HF tokens). Honor 429 and `Retry-After` cooldowns.
- **Transport:**
  - One tuned `http.Transport` per provider: HTTP/2, `MaxIdleConnsPerHost=256`, `IdleConnTimeout=90s`, `TLSHandshakeTimeout=5s`, `ResponseHeaderTimeout=60s`.
  - Connections are **pre-warmed at boot**.
- **Resilience:**
  - Circuit breaker per (provider, model).
  - Retries (max 2, jittered exponential) **only before the first token** and only for retryable codes.
  - Fallback to the catalog's `fallback_model_ids`, same tier or cheaper. It is announced in the `meta` event (`fallback_from`), and users can disable it per account.
- **Prompt caching** is used where the provider supports it (stable prefix: system preamble + agent instructions + document context). The cached-token price is passed through to `cached_in_rate`.
- **Token estimation** for holds: a local tokenizer where available, otherwise `ceil(chars / 3.2) × 1.15`. Settlement always uses provider-reported usage.
- **Adding a provider** means implementing the adapter, registering it, and adding catalog rows. Zero changes elsewhere.

### 4.6 `generation` — execution and streaming (BE-GEN)
- The **Generation Manager** owns all live generations in a sharded map (`[64]shard{mu, map}`). It tracks generation ID → cancel func, ring buffer, and subscribers.
- **Lifecycle:** `queued → running → complete | cancelled | failed | interrupted`.
- **Reattach:** `GET /v1/generations/{id}/stream` with `Last-Event-ID`. If the generation is local, replay from the ring buffer. If it is remote, `XRANGE` and then `XREAD BLOCK` on the Redis Stream `gen:{id}`. Streams use `MAXLEN ~2000` and expire 10 minutes after `done`.
- **Cancel:** `POST /v1/generations/{id}/cancel` stops the provider stream and settles the tokens delivered so far.
- **Weave** runs N lanes as N generations under a parent (the compare id). Events are multiplexed on one SSE stream with a `lane` field; each lane's `meta` carries `parent_id`. Each lane has its own hold and its own concurrency slot. Lanes are persisted as **sibling assistant messages under one user message**; retrying one lane is a normal `regenerate` on that lane's message.
- **External generations** (image jobs, document ingestion) get a `generations` row via `CreateExternalTx`/`FinishExternalTx` and publish the same events to `gen:{id}`, so reattach works for them too.

### 4.7 `chat` — threads and messages (BE-CHAT)
- Conversations: CRUD, pin, archive, soft delete with a 7-day trash, title search (trigram), and an optional agent binding.
- **Branching:** each message has a `parent_id`. Regenerate, edit, and "ask another model" create sibling branches. The active path is stored as `conversations.head_message_id`.
- **Context assembly:**
  1. System preamble (platform safety and formatting).
  2. Agent instructions, if any.
  3. Rolling summary.
  4. Last N messages that fit `min(plan max input, model window) − reserved output`.
  5. Attachments.
  - The summary is refreshed asynchronously with a Lite model when the un-summarized history exceeds 60% of the budget.
- **Auto-title:** an async job uses a Lite model after the first exchange. It costs the user nothing; the platform absorbs it.
- Message `content` uses TOAST with `lz4` compression. Large structured parts (citations, tool traces) go in `parts jsonb`.

### 4.8 `image` — generation (BE-IMG)
- Async River job (queue `images`, priority by plan): hold → provider → stream bytes to object storage → WebP thumbnail + **blurhash** → `images` row → settle → push and SSE progress.
- Safety: prompt moderation before the call. Provider filters apply. **Open-source models get an output safety classifier**, because they lack built-in filters.
- Outputs are re-encoded with metadata stripped. Provenance (C2PA or watermark) is kept where the provider supplies it. Images are served through **signed CDN URLs (TTL 15 min)**.

### 4.8a `video` — generation (BE-VID, Phase 2, Gold only)
- Same async pattern as `image`: River queue `videos` (priority by plan), hold for the full clip before the job runs → OpenRouter (or a direct video upstream behind the `Provider` port) → poll the upstream job → download → settle → push and SSE progress.
- **Entitlement:** `VideoPerDay > 0` only on Gold and Team. Bronze and Silver get `plan.feature_not_included{feature:"video"}`.
- Limits: clip ≤ 10 s, ≤ 1080p, ≤ 2 queued video jobs per user. The hold covers duration × `video_rate_mc`; failures before output release the hold in full.
- Safety: prompt moderation before the call, image-input moderation for image→video, output frame sampling through the image classifier.
- Storage follows 00 §14: the clip is held server-side ≤ 10 minutes for one device download, then deleted; an undownloaded clip is refunded.

### 4.9 `document` — analysis and RAG (BE-DOC)
- **Pipeline:**
  1. Presigned upload.
  2. `file.scan`: magic-byte sniff, size check, ClamAV.
  3. `doc.extract`: a sandboxed extractor sidecar with CPU, memory, and time limits and a decompression-bomb guard.
  4. Chunking: structure-aware, ~800 tokens, 15% overlap, page spans kept.
  5. Embedding in batches.
  6. `document_chunks` stored as `halfvec` with an HNSW index.
- **Routing:**
  - Small docs (≤ the plan's page limit and ≤ 30% of the model window) on models with native PDF/file support are sent **whole**. This is better quality and needs no RAG.
  - Otherwise, **hybrid retrieval** runs: pgvector cosine + Postgres full-text, fused with RRF, top-k = 8. It uses `hnsw.iterative_scan` so filtered queries still return k rows.
- **Citations** come back as `citation` SSE events (`file_id`, page, snippet).
- **Billing:** ingestion is charged per page (`page_rate`). Queries are normal chat.
- **Types:** PDF, DOCX, TXT, MD, CSV in Phase 2. XLSX and image OCR via vision models in Phase 2b.

### 4.10 `agent` — custom agents (BE-AGT)
- **Agent:** name, avatar glyph, description, instructions (≤ 8k chars), model (+ fallback), tools, knowledge files, starters, params, visibility (`private | workspace | public`), and **immutable versions**. Conversations pin the version.
- **Tool loop:** max 8 steps, ≤ 3 parallel tool calls, per-step timeout 20 s, **total credit budget per run** (default 3× a single reply estimate), and a hard 120 s wall clock.
- **Tools v1:** `knowledge_search`, `web_search` (via a search API, charged per call), `url_fetch` (SSRF-guarded, §9.2), `image_generate`, `calculator`, `datetime`. **No code execution in v1.**
- **Prompt-injection posture:**
  - Tool outputs are wrapped and labeled as untrusted data.
  - Tools are least-privilege and scoped to the caller's workspace.
  - No v1 tool has side effects outside the platform.
- **Public agents** (Phase 3) pass automated moderation and human review before listing.

### 4.11 `entitlement` (BE-ENT)
- Computes effective limits: plan entitlements + workspace overrides + risk-tier restrictions + active strikes.
- Cached in-process (TTL 60 s) and invalidated via Redis pub/sub on any change. **Zero DB reads in the hot path.**

### 4.12 `subscription` (BE-SUB)
- **States:** `active → past_due (grace 3 d) → expired`, plus `cancel_at_period_end`.
- **Period start:** a plan-credit grant expiring at period end, plus a ledger entry.
- **Renewal:**
  - `subscription.renew` charges the stored agreement where the gateway supports it.
  - Otherwise `subscription.remind` sends reminders at T-3d, T-1d, and T0.
- **Upgrade:** immediate, prorated charge, top-up grant of the credit difference.
- **Downgrade:** at period end.
- **Bronze daily allowance:** a lazy grant created on the first request of the day (Asia/Dhaka), not a cron that fans out to all users.

### 4.13 `payment` — BDT gateways (BE-PAY)
- **Adapter port:** `CreatePayment`, `Execute/Verify`, `Query`, `Refund`, `ParseWebhook`, and `Capabilities{recurring, refund_partial}`.
- **Implementations:** `bkash`, `sslcommerz`, `nagad`, and `playbilling` (conditional on D-01).
- **Flow:**
  1. `POST /v1/payments/intents` with Idempotency-Key. The intent row is created in a tx, the gateway call happens **outside** the tx, then the row is updated with `gateway_ref`.
  2. The response returns `checkout_url`.
  3. The app opens a Custom Tab. The gateway redirects to an App Link.
  4. The app polls the intent.
  5. The backend **verifies server-to-server** (execute/validate/query) and through webhook/IPN, whichever arrives first.
  6. A single idempotent fulfilment tx runs.
- **Minimum wallet purchase: ৳5** (500 poisha). `POST /v1/payments/intents` with `purpose=topup` accepts a pack `product_id` **or** a custom `amount_poisha` that is a whole taka ≥ 500 and ≤ the per-intent max; smaller amounts return `validation.amount_below_minimum`. Credits for a custom amount = amount × base rate (10 credits per ৳1), no bonus.
- **Fee capture:** each succeeded intent stores `gateway_fee_poisha` from the gateway response or settlement report, so the margin job (00 §6.2) can charge the SSLCommerz/bKash/Nagad fee per transaction.
- **Fulfilment tx:** `intent → succeeded` (conditional update `WHERE status IN ('pending','created')`), then a grant, ledger entry, subscription activation, and invoice number. Exactly-once is guaranteed by unique `(gateway, gateway_ref)` and `ledger.idempotency_key`.
- **Checks:**
  - Amount, currency, and merchant must match the intent.
  - Webhooks are verified by signature or validation API plus an IP allowlist.
  - Raw payloads are stored in `payment_events`.
- **Reconciliation:**
  - Every 5 min, query `pending` intents older than 2 min.
  - Daily, match against gateway settlement reports. Mismatches go to the finance queue.
- **Refunds and chargebacks:** a ledger reversal of the unused credits. A chargeback suspends paid features until reviewed.
- **Intent statuses:** `created → pending → succeeded | failed | cancelled | expired`, plus `review` (amount/merchant mismatch or fraud hold), `refunded`, `partially_refunded`, `disputed`.
- **Invoice numbers** come from one DB function, `app.next_invoice_number(fy)`, called inside the fulfil tx (gap-free per Bangladesh fiscal year, July–June).

### 4.14 `credit` — wallet, grants, holds, ledger (BE-CRD)
- **Wallet row invariants**, enforced by DB `CHECK` constraints:
  - `balance_mc ≥ 0`
  - `0 ≤ held_mc ≤ balance_mc`
  - `available = balance − held`
- **Ledger** is append-only (no `UPDATE`/`DELETE` grants for the app role). Each entry stores `balance_after_mc`. `idempotency_key` is unique.
- **Grants** are consumed in the order from 00 §6.4, by earliest `expires_at`. Each debit updates the affected grants inside the settle tx.
- **Jobs:**
  - `holds.sweep` every 30 s releases expired holds.
  - `credits.expire` runs hourly.
  - `ledger.reconcile` runs nightly and verifies `Σ ledger = balance` and `Σ active holds = held` per wallet. Drift raises a P1 alert.
- **Hold expiry** is caller-set: generation passes the model's max duration + 5 min; unset defaults to 15 min (`CREDIT_HOLD_TTL_DEFAULT`).
- **Settle semantics:** `ActualMC = 0` releases the hold with **no** ledger entry; a replayed settle returns `AlreadySettled` and the caller skips usage recording. `Reserve`/`Release` join the caller's transaction if one is open.
- **Hot-wallet scale path** (team wallets, Phase 3): if lock wait p99 exceeds 5 ms, split into N sub-wallet shards (BE-302).
- Transactions are in §5.5.

### 4.15 `usage` (BE-USE)
- `usage_events` gets one row per generation, inserted **inside the settle tx** so it stays consistent with the ledger. It is partitioned monthly.
- `usage.rollup` runs every 5 min and upserts incrementally from a watermark into `usage_daily`. App charts read only `usage_daily` (from the replica).
- A margin view joins provider cost (USD micros) against credits charged, per model per day. It reports every 00 §6.2 cost component separately: gateway fee (`payment_intents.gateway_fee_poisha`), OpenRouter credit-purchase fee and FX/bank charges (from `fx_rates`), infra overhead per credit (`infra_costs`, monthly), and upstream generation cost.

### 4.16 `moderation` / trust and safety (BE-TNS)
- **Input:** a local fast filter (patterns + blocklists) runs inline. An open safety-classifier model (Llama Guard–class) **on Hugging Face** (300 ms budget) runs **speculatively in parallel** with the generation (§2.3 step 8).
  - Bronze and `limited`-risk users run **sequentially**, which costs some latency but is safer.
- **Output:** a streaming classifier on accumulated text every ~400 tokens for OSS models. Hosted providers' own filters are respected.
- **Images:** prompt check before the call, and an output classifier for OSS image models.
- **Actions:** `allow | warn | block`. Every non-allow action writes `moderation_events`. The strike ladder is in 00 §8.
- `POST /v1/reports` feeds a review queue in the admin API.
- **Health domain (00 §3 guardrails):** a health classifier label routes replies through a system-prompt policy (education only; no diagnosis, prescription, or dosing) and appends the "not medical advice" notice. Emergency-intent hits (self-harm, overdose, chest pain, and similar) return the fixed emergency response (999) without calling the provider, at zero charge.

### 4.17 `file` (BE-FILE)
- Uploads go **directly to object storage** through a presigned PUT, with a content-length-range and type in the policy. The API never proxies file bytes, which saves memory and bandwidth.
- `complete` → `scanning → processing → ready | rejected | failed`. Dedupe by `(workspace_id, sha256)`.
- Images are re-encoded (EXIF stripped, ≤ 2048 px) before they are sent to providers.

### 4.18 `notification` (BE-NOT)
- FCM HTTP v1 from the worker.
- **Types:** `job_done`, `payment_result`, `low_credits`, `renewal_reminder`, `security_alert` (new device, refresh reuse).
- Quiet hours (23:00–08:00 Asia/Dhaka) apply to non-critical types.
- Dead tokens are pruned on `UNREGISTERED`.

### 4.19 `remoteconfig` (BE-CFG)
- `GET /v1/config` returns:
  - Feature flags (percentage, plan, and app-version rules).
  - `min_supported_version` (force update).
  - `maintenance`.
  - Pinning metadata.
  - Limits that the UI pre-checks.
- Served from in-process cache with an ETag.

### 4.20 `admin` (BE-ADM)
- `/admin/v1` sits on a **separate listener/port**, reachable only via VPN or zero-trust proxy (`ADMIN_ALLOWED_CIDRS`). It uses OIDC SSO plus mandatory MFA. Until an IdP exists, sign-in is email OTP followed by an authenticator app (TOTP, RFC 6238), enrolled on first sign-in.
- **Roles:** `support | finance | trust_safety | catalog | superadmin`.
- **Capabilities:** user search and suspend, credit adjust (**dual control above a threshold**), refunds, catalog and pricing (dual approval), kill switches, abuse queue, feature flags, and the audit log viewer.
- Every admin action writes `audit_logs` (append-only, monthly partitions).

---

## 5. Data model

### 5.1 Conventions
- PKs are `uuid` v7, generated in the app (or by `uuidv7()` on PG18). Monetary and credit values are `bigint` (`*_poisha`, `*_mc`). All timestamps are `timestamptz`.
- Enums are `text` + `CHECK` constraints, which are easier to evolve than PG enums.
- Soft delete (`deleted_at`) applies only where users can undo. Hot-path indexes are **partial** on `deleted_at IS NULL`.
- Tables live in the schema **`app`**, not `public` (see §8.9).

### 5.2 Tables (abridged DDL)

```sql
-- identity
users(id uuid pk, display_name text, email citext unique, phone_e164 text unique, locale text default 'en',
      status text check (status in ('active','restricted','suspended','deleted')), risk_tier text default 'standard',
      created_at timestamptz, updated_at timestamptz, deleted_at timestamptz)
auth_identities(id uuid pk, user_id uuid fk, provider text, subject text, unique(provider, subject))
devices(id uuid pk, user_id uuid fk, install_id text, platform text, app_version text, model text,
        push_token text, integrity jsonb, integrity_checked_at timestamptz, last_seen_at timestamptz,
        unique(user_id, install_id))
sessions(id uuid pk, user_id uuid, device_id uuid, family_id uuid, refresh_hash bytea unique,
         expires_at timestamptz, absolute_expires_at timestamptz, revoked_at timestamptz, replaced_by uuid,
         ip inet, created_at timestamptz)

-- tenancy
workspaces(id uuid pk, kind text check (kind in ('personal','team')), name text, owner_id uuid, created_at timestamptz)
workspace_members(workspace_id uuid, user_id uuid, role text, created_at timestamptz, primary key(workspace_id, user_id))

-- catalog
providers(id text pk, name text, status text, config jsonb)
models(id text pk, provider_id text fk, provider_model_id text, display_name text, tier text, modes text[],
       capabilities jsonb, context_window int, max_output int, status text, sort int, fallback_model_ids text[])
model_prices(id uuid pk, model_id text fk, effective_from timestamptz, in_mc_per_1k bigint, cached_in_mc_per_1k bigint,
             out_mc_per_1k bigint, image_mc bigint, page_mc bigint, tool_mc bigint, provider_cost jsonb,
             unique(model_id, effective_from))

-- plans & billing
plans(id text pk, name text, price_poisha bigint, period text, monthly_credits_mc bigint, entitlements jsonb, active bool, version int)
products(id text pk, kind text, price_poisha bigint, credits_mc bigint, validity_days int, active bool)
subscriptions(id uuid pk, workspace_id uuid, plan_id text, status text, current_period_start timestamptz,
              current_period_end timestamptz, cancel_at_period_end bool, gateway text, agreement_ref text, created_at timestamptz)
payment_intents(id uuid pk, workspace_id uuid, user_id uuid, purpose text, ref_id text, amount_poisha bigint,
                currency char(3) default 'BDT', gateway text, gateway_ref text, status text, idempotency_key text,
                expires_at timestamptz, created_at timestamptz, updated_at timestamptz,
                unique(gateway, gateway_ref), unique(user_id, idempotency_key))
payment_events(id uuid pk, gateway text, gateway_event_id text, intent_id uuid, kind text, payload jsonb,
               verified bool, received_at timestamptz, unique(gateway, gateway_event_id))
invoices(id uuid pk, workspace_id uuid, intent_id uuid unique, number text unique, amount_poisha bigint,
         vat_poisha bigint, issued_at timestamptz, pdf_key text)

-- credits
credit_wallets(id uuid pk, workspace_id uuid unique, balance_mc bigint not null default 0, held_mc bigint not null default 0,
               updated_at timestamptz, check (balance_mc >= 0), check (held_mc >= 0 and held_mc <= balance_mc))
credit_grants(id uuid pk, wallet_id uuid, source text, amount_mc bigint, remaining_mc bigint, expires_at timestamptz,
              ref_id text, created_at timestamptz, check (remaining_mc >= 0))
credit_holds(id uuid pk, wallet_id uuid, generation_id uuid unique, amount_mc bigint, price_id uuid,
             status text check (status in ('active','captured','released','expired')), expires_at timestamptz, created_at timestamptz)
credit_ledger(id uuid pk, wallet_id uuid, kind text, amount_mc bigint, balance_after_mc bigint, ref_type text,
              ref_id uuid, idempotency_key text unique, actor_id uuid, created_at timestamptz)

-- chat
conversations(id uuid pk, workspace_id uuid, user_id uuid, agent_version_id uuid, title text, mode text, model_id text,
              head_message_id uuid, pinned bool default false, archived bool default false, summary text,
              summary_upto_id uuid, last_message_at timestamptz, created_at timestamptz, deleted_at timestamptz)
messages(id uuid pk, conversation_id uuid, parent_id uuid, role text, content text compression lz4, parts jsonb,
         model_id text, status text, generation_id uuid, in_tokens int, out_tokens int, credits_mc bigint, created_at timestamptz)
generations(id uuid pk, workspace_id uuid, user_id uuid, parent_id uuid, kind text, lane smallint, model_id text, status text,
            hold_id uuid, error_code text, fallback_from text, started_at timestamptz, first_token_at timestamptz, finished_at timestamptz)

-- files, docs, images, agents
files(id uuid pk, workspace_id uuid, user_id uuid, purpose text, name text, mime text, size_bytes bigint, sha256 bytea,
      storage_key text, status text, pages int, error text, created_at timestamptz, deleted_at timestamptz)
document_chunks(id uuid pk, file_id uuid, workspace_id uuid, ord int, page_from int, page_to int, content text,
                tsv tsvector generated always as (to_tsvector('simple', content)) stored, embedding halfvec(1536))
images(id uuid pk, workspace_id uuid, user_id uuid, generation_id uuid, prompt text, model_id text, width int, height int,
       storage_key text, thumb_key text, blurhash text, safety jsonb, created_at timestamptz, deleted_at timestamptz)
agents(id uuid pk, workspace_id uuid, owner_id uuid, name text, description text, avatar text, visibility text,
       current_version_id uuid, status text, created_at timestamptz, updated_at timestamptz)
agent_versions(id uuid pk, agent_id uuid, version int, instructions text, model_id text, tools jsonb,
               knowledge_file_ids uuid[], params jsonb, starters text[], created_at timestamptz, unique(agent_id, version))

-- usage, trust, ops
usage_events(id uuid, occurred_at timestamptz, workspace_id uuid, user_id uuid, generation_id uuid, model_id text,
             provider text, mode text, in_tokens int, cached_in_tokens int, out_tokens int, reasoning_tokens int,
             images smallint, pages int, credits_mc bigint, provider_cost_usd_micros bigint, ttft_ms int, latency_ms int,
             status text, fallback_from text, app_version text, primary key (occurred_at, id)) partition by range (occurred_at)
usage_daily(workspace_id uuid, user_id uuid, day date, model_id text, mode text, requests int, in_tokens bigint,
            out_tokens bigint, images int, credits_mc bigint, primary key (workspace_id, user_id, day, model_id, mode))
moderation_events(id uuid pk, user_id uuid, generation_id uuid, stage text, categories jsonb, action text, created_at timestamptz)
user_strikes(user_id uuid pk, count int, last_at timestamptz, restricted_until timestamptz)
abuse_reports(id uuid pk, reporter_id uuid, target_type text, target_id uuid, reason text, status text, created_at timestamptz)
audit_logs(id uuid, created_at timestamptz, actor_type text, actor_id uuid, action text, target_type text, target_id text,
           ip inet, meta jsonb, primary key (created_at, id)) partition by range (created_at)
idempotency_keys(user_id uuid, key text, route text, request_hash bytea, status int, response bytea,
                 expires_at timestamptz, primary key (user_id, key))
feature_flags(key text pk, rules jsonb, updated_at timestamptz)
fx_rates(day date pk, usd_bdt numeric(12,4), effective_usd_bdt numeric(12,4), openrouter_fee_pct numeric(5,2))   -- effective = mid-market + exchange spread + bank charges
infra_costs(month date pk, storage_vm_bdt_poisha bigint)
```

### 5.3 Index catalogue (hot paths)

| Table | Index | Serves |
|-------|-------|--------|
| conversations | `(user_id, last_message_at DESC) WHERE deleted_at IS NULL AND NOT archived` | Desk / library list (keyset) |
| conversations | `(user_id) WHERE pinned AND deleted_at IS NULL` | Pinned row |
| conversations | `GIN (title gin_trgm_ops)` | Search |
| messages | `(conversation_id, id DESC)` (UUIDv7 ⇒ time order) | History pages, context load |
| messages | `(parent_id)` | Branch switching |
| sessions | `(user_id) WHERE revoked_at IS NULL`, `(family_id)` | Device list, reuse revoke |
| credit_ledger | `(wallet_id, id DESC)` | Wallet ledger page |
| credit_grants | `(wallet_id, expires_at) WHERE remaining_mc > 0` | Consumption order |
| credit_holds | `(expires_at) WHERE status = 'active'` | Sweeper |
| generations | `(user_id) WHERE status IN ('queued','running')` | Concurrency audit, reattach |
| payment_intents | `(status, created_at) WHERE status IN ('created','pending')` | Reconciliation |
| files | `(workspace_id, sha256, purpose)` unique where not deleted | Dedupe |
| document_chunks | `HNSW (embedding halfvec_cosine_ops) WITH (m=16, ef_construction=64)`, `GIN (tsv)`, `(file_id, ord)` | Retrieval |
| images | `(user_id, id DESC) WHERE deleted_at IS NULL` | Gallery |
| usage_events | per partition: `BRIN (occurred_at)`, `(user_id, occurred_at DESC)` | Usage list, rollups |
| abuse/moderation | `(user_id, created_at DESC)` | Review queue |

**Rules:**
- Every new query on a hot path ships with its `EXPLAIN (ANALYZE, BUFFERS)` in the PR.
- Unused indexes, per `pg_stat_user_indexes` over 30 days, are reviewed every quarter.

### 5.4 Partitioning and retention

| Table | Partitioning | Retention |
|-------|--------------|-----------|
| usage_events | Monthly range | 24 months, then aggregates only |
| audit_logs | Monthly range | 36 months (legal confirm) |
| generations | — (small, operational) | 90 days (job prunes) |
| moderation_events | — | 24 months |
| messages | Unpartitioned at launch. Scale path: hash-partition on `conversation_id` at ~500M rows. | Bronze: 90 days. Paid: until the user deletes. |

Partitions are created **3 months ahead** by a maintenance job. Old partitions are detached and dropped, never `DELETE`d.

### 5.5 Critical transactions

```sql
-- HOLD (tx#1, READ COMMITTED). Lock order everywhere: wallet → grants → holds (deadlock-free).
SELECT balance_mc, held_mc FROM app.credit_wallets WHERE id = $w FOR UPDATE;
-- app: available = balance - held; fit max_output_tokens to available or fail 402
INSERT INTO app.credit_holds (id, wallet_id, generation_id, amount_mc, price_id, status, expires_at)
VALUES ($h, $w, $g, $est, $price, 'active', now() + $ttl);  -- caller-set: model max duration + 5 min; default 15 min
UPDATE app.credit_wallets SET held_mc = held_mc + $est, updated_at = now() WHERE id = $w;

-- SETTLE (tx#2). Idempotent: the conditional UPDATE must affect exactly 1 row, else no-op.
SELECT balance_mc, held_mc FROM app.credit_wallets WHERE id = $w FOR UPDATE;
UPDATE app.credit_holds SET status = 'captured' WHERE id = $h AND status = 'active';   -- rowcount 0 ⇒ already settled
-- app: actual = min(actual, hold.amount)  (platform absorbs overage)
-- app: debit grants in consumption order (UPDATE credit_grants SET remaining_mc = … ) 
INSERT INTO app.credit_ledger (..., kind, amount_mc, balance_after_mc, idempotency_key) VALUES (..., 'debit', -$actual, $bal - $actual, 'settle:' || $g);
UPDATE app.credit_wallets SET balance_mc = balance_mc - $actual, held_mc = held_mc - $hold_amount WHERE id = $w;
INSERT INTO app.usage_events (...) VALUES (...);
UPDATE app.messages SET content = $c, status = 'complete', in_tokens = …, out_tokens = …, credits_mc = $actual WHERE id = $m;
```

- On deadlock or serialization failure (`40P01`, `40001`): retry up to 3 times with jitter.
- If settle ultimately fails, the hold stays `active`. A `settle.retry` job re-drives it from the persisted generation result. It is never silently lost.

---

## 6. API contract

### 6.1 Conventions
- **Base:** `https://api.<domain>/v1`. JSON (`application/json`). Streaming uses `text/event-stream`. Breaking changes go to `/v2`. Additive changes are allowed in v1, and clients ignore unknown fields.
- **Spec-first:** `api/openapi.yaml` (OpenAPI 3.1). `oapi-codegen` generates Gin server interfaces and the Kotlin client is generated from the same file. CI fails on drift.
- **Request headers:**

  | Header | Purpose |
  |--------|---------|
  | `Authorization: Bearer <jwt>` | Auth |
  | `Idempotency-Key` | **Required** on all money and generation POSTs |
  | `X-Request-Id` | Echoed back |
  | `X-App-Version` | Client version |
  | `X-Device-Id` | Device binding |
  | `Accept-Language` | `en` / `bn` |
  | `X-Integrity-Token` | On designated endpoints |

- **Errors:** RFC 9457 `application/problem+json`:
  ```json
  {"type":"https://docs.<domain>/errors/credits.insufficient","title":"Not enough credits","status":402,
   "code":"credits.insufficient","detail":"…","required_mc":45000,"available_mc":12000,"request_id":"…"}
  ```
- **Pagination:** keyset only. `?limit=30&cursor=<opaque>` returns `{items, next_cursor}`. `OFFSET` is never used.
- **Idempotency:** generation sends use a Redis key with a 24 h TTL. Payments and credit admin use the Postgres `idempotency_keys` table. A replay with the same key returns the stored response. The same key with a different body returns `409 conflict.idempotency`.
- **Rate-limit headers:** `RateLimit-Policy`, `RateLimit`, and `Retry-After` on 429/503.
- **Caching:** `ETag` + `If-None-Match` on catalog and config. Authenticated responses send `Cache-Control: no-store`.
- **Compression:** gzip/br for JSON responses > 1 KB. **Never on SSE.**
- **Authorization failure** on resources returns **404**, not 403, to prevent enumeration.

### 6.2 Endpoint catalogue

| Method | Path | Rate class | Idem. | Notes |
|--------|------|-----------|-------|-------|
| **Auth** ||||
| POST | `/auth/otp/send` | auth-otp | – | `{channel:sms\|email, destination}` + integrity token. Uniform 202. |
| POST | `/auth/otp/verify` | auth | – | `{challenge_id, code, device}` → tokens |
| POST | `/auth/google` | auth | – | `{id_token, device}` + integrity token |
| POST | `/auth/refresh` | auth | – | Rotation and reuse detection |
| POST | `/auth/logout` | write | – | Revokes the current session |
| POST | `/auth/step-up/send` · `/auth/step-up/verify` | auth-otp / auth | – | Returns a short-lived single-use step-up token, sent as `X-Step-Up-Token` on sensitive routes |
| POST | `/auth/restore` | auth | – | Cancels a pending account deletion during the 30-day window |
| **Me and devices** ||||
| GET / PATCH | `/me` | read / write | – | Profile and preferences |
| DELETE | `/me` | write | ✓ | `X-Step-Up-Token` required. Schedules deletion. |
| POST | `/me/export` | write | ✓ | Async export |
| GET | `/me/sessions` · DELETE `/me/sessions/{id}` · POST `/me/sessions/revoke-all` | read / write | – | |
| PUT | `/devices/current/push-token` | write | – | |
| **Catalog and config** ||||
| GET | `/config` · `/models` · `/plans` · `/products` | read | – | ETag-cached. `/config` is `AuthOptional`. |
| POST | `/estimate` | read | – | Owned by `catalog`. `{model_id, mode, input_tokens?, attachments?, n?}` → `{min_mc, max_mc}` |
| **Conversations** ||||
| GET / POST | `/conversations` | read / write | POST ✓ | `?cursor&limit&q&pinned&archived` |
| GET / PATCH / DELETE | `/conversations/{id}` | read / write | – | Soft delete. Restore within 7 days via `PATCH {"deleted": false}`. |
| GET | `/conversations/{id}/messages` | read | – | Keyset, newest first, follows the head path |
| POST | `/conversations/{id}/messages` | gen | ✓ | **SSE response.** `{content, parts, model_id, mode, parent_id?, attachments[]}` |
| POST | `/messages/{id}/regenerate` | gen | ✓ | `{model_id?}`. Creates a branch. SSE. |
| POST | `/messages/{id}/feedback` | write | – | `{rating:-1\|1, reason?}` |
| PUT | `/conversations/{id}/head` | write | – | Switch branch |
| POST | `/compare` | gen | ✓ | Weave: `{conversation_id?, content, model_ids[2..3]}`. Multiplexed SSE. Lanes are stored as sibling assistant messages under one user message. |
| POST | `/compare/{id}/keep` | write | – | `{lane}` moves the head to that lane. Retry one lane via `POST /messages/{laneMessageId}/regenerate`. |
| **Generations** ||||
| GET | `/generations/{id}` | read | – | Status |
| GET | `/generations/{id}/stream` | read | – | Reattach. Supports `Last-Event-ID`. |
| POST | `/generations/{id}/cancel` | write | – | |
| **Images** ||||
| POST | `/images/generations` | gen | ✓ | `{prompt, model_id, size, n≤4, style?, quality?, conversation_id?, source_image_id?}` → 202 `{generation_id}`. Progress via the stream endpoint. |
| GET / DELETE | `/images`, `/images/{id}` | read / write | – | Signed URLs in the response |
| **Files and documents** ||||
| POST | `/files/uploads` | upload | ✓ | `{name, mime, size, sha256, purpose}` → `{file_id, put_url, headers, expires_at}` |
| POST | `/files/{id}/complete` | upload | – | Starts scan and ingest |
| GET / DELETE | `/files`, `/files/{id}` | read / write | – | Status: `pending\|uploaded\|scanning\|processing\|ready\|rejected\|failed` |
| **Agents** ||||
| GET / POST | `/agents` | read / write | POST ✓ | `?scope=mine\|workspace\|featured` |
| GET / PATCH / DELETE | `/agents/{id}` | read / write | – | PATCH requires `If-Match: <draft_rev>` |
| POST | `/agents/{id}/preview` | write | ✓ | Creates a preview version for the builder's live test |
| POST | `/agents/{id}/publish` | write | ✓ | Creates an immutable version |
| GET | `/agent-tools` | read | – | Tool catalogue |
| **Billing and credits** ||||
| GET | `/billing/subscription` | read | – | |
| POST | `/billing/subscription/change` · `/cancel` · `/resume` | pay | ✓ | |
| POST | `/payments/intents` | pay | ✓ | `{purpose:topup\|subscription, ref_id, gateway}` → `{intent_id, checkout_url}` |
| GET | `/payments/intents/{id}` | read | – | Triggers server verification if pending |
| POST | `/billing/play/verify` | pay | ✓ | Conditional on D-01 |
| GET | `/billing/invoices` · `/billing/invoices/{id}` | read | – | Signed PDF URL |
| POST | `/billing/promo/redeem` | pay | ✓ | Phase 2 |
| GET | `/credits/wallet` · `/credits/ledger` | read | – | Buckets with expiry, keyset ledger |
| GET | `/usage/summary?range=7d\|30d\|90d&group_by=day\|model\|mode` · `/usage/events` | read | – | Served from the replica |
| **Trust and telemetry** ||||
| POST | `/reports` | write | – | Report output, agent, or user |
| POST | `/events` | events | – | Batched client analytics (≤ 50 per batch) |
| GET | `/notifications` · POST `/notifications/read` | read / write | – | In-app inbox (Phase 2) |
| **Workspaces** (Phase 3) ||||
| GET / POST | `/workspaces` · `/workspaces/{id}/members` · `/workspaces/{id}/invites` | read / write | POST ✓ | Roles and caps: workspace SPEC |
| POST | `/invites/{token}/accept` | write | – | Single-use hashed token |
| **Webhooks** (separate router, no JWT) ||||
| POST | `/webhooks/payments/{gateway}` | webhook | – | Signature/validation + IP allowlist |
| POST | `/webhooks/google-play` | webhook | – | RTDN via Pub/Sub push (D-01) |
| POST | `/webhooks/sms/{vendor}` | webhook | – | SMS delivery reports (owned by auth) |
| **Outside `/v1`** ||||
| GET | `/pay/return` | auth | – | App Link fallback page (AuthNone). Query params are hints only; enqueues `payment.verify`. |
| **Admin** (`ADMIN_ADDR`, separate listener) ||||
| * | `/admin/v1/*` | — | — | Full catalogue in `backend/internal/modules/admin/SPEC.md` (moderation routes mounted there too) |
| **Ops** (`OPS_ADDR`, internal port only) ||||
| GET | `/healthz` · `/readyz` · `/metrics` · `/debug/pprof/*` | – | – | Never exposed publicly |

### 6.3 SSE protocol

```
event: meta      id: 1   data: {"generation_id":"…","message_id":"…","model_id":"…","hold_mc":45000,"fallback_from":null,"lane":0,"parent_id":null}
event: delta     id: 2   data: {"t":"Hello"}                                   # coalesced text chunk
event: delta     id: n   data: {"t":"<full text so far>","replace":true}       # only on reattach when the gap is no longer retained
event: reasoning id: n   data: {"state":"thinking","elapsed_ms":1800}          # optional; no raw chain-of-thought
event: tool      id: n   data: {"call_id":"…","name":"web_search","state":"running|done","summary":"…"}
event: citation  id: n   data: {"n":1,"file_id":"…","file_name":"…","page":4,"page_to":5,"snippet":"…"}
event: image     id: n   data: {"image_id":"…","progress":0.6,"thumb_url":"…","blurhash":"…","width":1024,"height":1024}
event: usage     id: n   data: {"in":1234,"out":456,"credits_mc":5120}
event: error     id: n   data: {"code":"provider.unavailable","retryable":true}
event: done      id: n   data: {"status":"complete|cancelled|interrupted"}
: hb                                                                           # heartbeat comment every 15 s
```

- IDs increase monotonically per generation and are used for `Last-Event-ID` replay.
- **`delta.replace = true`** means "replace the whole text with `t`". It is sent only when a reattach gap is no longer retained anywhere; clients must handle it.
- Weave adds `lane` to every event. Each lane's `meta` carries `parent_id` (= the compare id) and that lane's `message_id`.
- A `reconnect` event (no data) is sent during server drain; the client reattaches with `Last-Event-ID`.
- External generations (image jobs, document ingestion) publish the same events, so `/generations/{id}/stream` works for them too.
- `X-Accel-Buffering: no`. `Content-Type: text/event-stream`. Flush after each coalesced write.

### 6.4 Error codes

| Code | HTTP | Retry | Client UX (see 02 §9) |
|------|------|-------|---------------------|
| `validation.failed` | 400 | no | Field errors |
| `auth.invalid` / `auth.expired` / `auth.reuse_detected` | 401 | refresh / re-auth | Silent refresh, or sign out |
| `auth.otp_invalid` / `auth.otp_locked` | 400 / 429 | after cooldown | OTP field state |
| `auth.step_up_required` | 401 | after step-up | Step-up OTP sheet |
| `integrity.failed` | 403 | no | Limited mode |
| `account.suspended` | 403 | no | Restricted screen (with `until`) |
| `plan.model_not_allowed` / `plan.limit_exceeded` | 403 | no | Upgrade sheet |
| `credits.insufficient` | 402 | no | Top-up / upgrade / cheaper lens |
| `payment.failed` | 402 | no | Payment result: failed, try another method |
| `not_found` | 404 | no | — |
| `conflict.idempotency` / `conflict.state` | 409 | no | — |
| `moderation.blocked` | 422 | no | Blocked card |
| `rate_limited` / `concurrency_limited` | 429 | `Retry-After` | Cooldown ring |
| `app.update_required` | 426 | no | Force update |
| `provider.unavailable` / `provider.timeout` / `overloaded` | 503 | yes | Retry / other lens |
| `maintenance` | 503 | yes | Maintenance screen |
| `internal` | 500 | no | Generic error (message never exposed) |

`conflict.state` carries a `reason` meta key (e.g., `device_cap`, `account_pending_deletion`, `team_owner`, `last_owner`, `export_recent`).

### 6.5 Rate-limit classes *(initial values; tune from data)*

| Class | Keys | Limit |
|-------|------|-------|
| `auth-otp` | phone · device · IP | 3 / 15 min and 10 / day per phone · 5 / h per device · 20 / h per IP. Exponential cooldown. |
| `auth` | IP · device | 30 / min · 10 / min |
| `read` | user | 120 / min, burst 40 |
| `write` | user | 60 / min, burst 20 |
| `gen` | user (plan) + IP | Plan RPM (00 §5) + concurrency slots. IP 120 / min. |
| `upload` | user | Bronze 5 / h · paid 30 / h, plus plan byte quotas |
| `pay` | user | 10 intents / h, ≤ 5 pending |
| `events` | device | 6 batches / min |
| `webhook` | source IP | Allowlist + 300 / min |
| `search` | user | 20 / min. Applies to any request with `q`. `q` must be 2–64 chars, ≤ 8 terms, trigram similarity only, `statement_timeout` 500 ms. |
| `stream` | user · generation | 30 reattaches / min per user · ≤ 2 concurrent attaches per generation · ≤ 6 open SSE per user · ≤ 50 per IP |
| `estimate` | user | 30 / min (pure CPU, no upstream call) |
| `public` | IP | 60 / min (`/config` unauthenticated, `/pay/return`) |
| `admin` | admin user | 120 / min. Bulk and export endpoints 5 / min. Dual control for sensitive actions. |

**Daily ceilings** (apply even with balance; tune from data; enforced in the guard as 24 h sliding counters):

| Ceiling | Bronze | Silver | Gold |
|---------|------|---------|-----|
| Generations / day | 150 | 1,500 | 4,000 |
| Credits spent / day | allowance | 40% of the monthly grant | 40% of the monthly grant |
| Images / day | 0 (not included) | 60 | 200 |
| Video clips / day | 0 (not included) | 0 (not included) | 10 |
| Uploads / day | 2 | 50 | 150 |
| Payment intents / day | 20 (wallet top-ups) | 20 | 20 |

Workspace-wide caps (Team) = per-seat value × seats. Exceeding a ceiling returns `plan.limit_exceeded` with `limit` set and resets on a rolling basis. Full abuse matrix: [03-abuse-hardening.md](03-abuse-hardening.md).

Implementation:
- **GCRA in Redis**, evaluated together with the concurrency slot and session denylist in **one Lua call** (one round trip).
- Concurrency slots are sorted-set leases with a 15-minute TTL, refreshed by heartbeat, so crashed instances leak nothing.

---

## 7. Concurrency, throughput, and backpressure

### 7.1 Goroutine model and ownership rules
1. **Request goroutines** come from `net/http`. Handlers never spawn untracked goroutines.
2. **Generation goroutines** are owned by the Generation Manager, started through a supervisor that recovers panics and decrements gauges. Each generation runs exactly: 1 provider-reader goroutine, plus 1 writer goroutine **per attached client**, plus 1 batched Redis publisher.
3. **Background loops** (sweepers, flushers, cache invalidation listeners) run under one `errgroup` tied to the app lifecycle context.
4. **Workers** are River queues with fixed `MaxWorkers`.
5. Enforced by `goleak` in tests and a `go_goroutines` alert (> 3× baseline per active stream count).

### 7.2 Bounded pools

| Pool | Bound (per instance, initial) | Queue | When full |
|------|-------------------------------|-------|-----------|
| Ingress in-flight (non-SSE) | 2,000 | — | 503 `overloaded` + `Retry-After: 1` |
| Active SSE streams | 6,000 | — | 503 (LB retries on another instance) |
| Provider slots per (provider, model) | Derived from key-pool TPM/RPM (e.g., 64–512) | Wait ≤ 2 s (paid), ≤ 1 s (free) | Fallback model, else 503 `provider.unavailable` |
| Moderation calls | 256 | Wait ≤ 300 ms | Fall back to local filter + sequential post-check |
| Embedding batches | 16 | Bounded channel 1,024 | Job retries with backoff |
| River `default` / `images` / `docs` / `maintenance` | 64 / 32 / `NumCPU` (CPU-bound) / 4 | DB-backed | Jobs wait (durable) |
| Per-client SSE send buffer | 256 events | — | **Drop the slow client** (it can reattach). Never block the generation. |
| Client analytics ingest | Channel 10k, batched `COPY` every 1 s or 1k rows | — | Drop with a counter (analytics is lossy by design) |

### 7.3 Backpressure chain
`edge WAF` → `ingress limiter` → `per-user GCRA + concurrency` → `provider slot (bounded wait)` → `per-client buffer`. Each stage **rejects early and cheaply** rather than queuing without bound. Every rejection carries `Retry-After` and is counted per reason.

### 7.4 Load shedding and priority
Priority classes: `critical` (auth refresh, webhooks, payment verify) > `paid-gen` > `free-gen` > `background`.

The admission controller watches four signals:
- p99 event-loop lag (`runtime/metrics` `/sched/latencies:seconds`)
- heap vs. `GOMEMLIMIT`
- DB pool acquire wait
- provider slot saturation

It **sheds the lowest class first**. Degradation levels are in §11.

### 7.5 Streaming fan-out
- In-process: a ring buffer per generation, about 2,000 events, ~32 KB typical.
- Writers coalesce deltas up to **20 ms or 1 KB**, whichever comes first, using one `bufio.Writer` from a `sync.Pool` per connection.
- Cross-instance: Redis Streams with publishes batched every 50 ms. This gives reattach on any instance with no sticky sessions.

### 7.6 Memory optimization
- `GOMEMLIMIT` = 85% of the container limit, with `GOGC` tuned from profiles (start at 100). Container memory is sized so that 10k idle streams use < 1 GB.
- `sync.Pool` for SSE encoders, `bufio` readers/writers, and provider-chunk buffers. Avoid `[]byte↔string` churn in hot loops. Pre-size `strings.Builder` from `max_output_tokens`.
- `http.MaxBytesReader`: 256 KB for JSON bodies. Files never pass through the API.
- Stream-parse provider responses (`bufio.Reader` line scanning). Never buffer a whole response just to forward it.
- Large result sets use row iteration (`Rows()`), not `Find` into giant slices. All list endpoints have `limit ≤ 100`.

### 7.7 HTTP server and client tuning
- **Server:**
  - `ReadHeaderTimeout 5s`, `ReadTimeout 30s` (non-SSE), `IdleTimeout 120s`, `MaxHeaderBytes 16 KB`.
  - Per-route deadlines via middleware: CRUD 5 s, estimate 2 s. Generation is bounded by the model's max duration (default 10 min).
  - SSE routes clear the write deadline using `http.ResponseController`.
- **TLS** terminates at the edge. Edge→origin uses HTTP/2 (h2c inside a private network, or TLS) with keep-alive.
- **Gin:** release mode, `gin.New()`, explicit `SetTrustedProxies` (only edge CIDRs) so `ClientIP()` cannot be spoofed, and `ContextWithFallback` enabled.

### 7.8 Graceful shutdown
On `SIGTERM`:
1. `/readyz` fails.
2. Wait 10 s for the LB to deregister.
3. Stop accepting connections.
4. Finish non-SSE requests (≤ 15 s).
5. Send each SSE client `event: reconnect`. Clients reattach elsewhere and replay from Redis.
6. Running generations continue for up to 90 s.
7. Any still running at the deadline are marked `interrupted`. Partial output is settled, and `error{retryable}` is emitted.
8. Flush batches, close pools.

`terminationGracePeriodSeconds: 120`.

---

## 8. PostgreSQL performance

### 8.1 Pool topology and sizing
- **One `pgxpool` per process.** GORM gets it through `stdlib.OpenDBFromPool(pool)` and River uses it natively, so there are no duplicate pools.
- **Per-instance sizing:** `max_conns = min(2 × vCPU + 2, floor(DB_CONN_BUDGET / instance_count))`. For example, 2 vCPU gives 6 for the API and 8 for the worker.
  - `min_conns = 2`
  - `max_conn_lifetime = 45 min ± 10% jitter`
  - `max_conn_idle_time = 5 min`
  - `health_check_period = 30 s`
- **Database budget:** `max_connections` stays modest (≈ 200). When instance count × pool size approaches it, put a pooler (PgBouncer ≥ 1.21 / Supavisor) in front. See §8.9 for prepared-statement implications.
- **Alerts:** pool acquire wait p99 > 5 ms, or `acquired / max` > 80% for 5 min.

### 8.2 GORM configuration
```go
gorm.Config{
    SkipDefaultTransaction: true,          // no implicit tx per write
    PrepareStmt:            cfg.DirectConn, // true on direct/session connections; false behind transaction poolers (§8.9)
    Logger:                 slowLogger(100*time.Millisecond, /*no params in prod*/ true),
    NowFunc:                clock.NowUTC,
    CreateBatchSize:        500,
    TranslateError:         true,          // map unique-violations to gorm.ErrDuplicatedKey
}
```
- `AutoMigrate` is **forbidden** outside tests. The schema comes only from goose SQL migrations.
- Plugins: OpenTelemetry tracing. Replica routing is **explicit** (`Handles.Read(ctx, ReadReplicaOK)`, §8.7), not GORM `dbresolver` auto-splitting, which would send every SELECT outside a transaction to the replica.

### 8.3 Query rules
- Always use `db.WithContext(ctx)`.
- Hot paths use explicit `Select(...)` columns. No `SELECT *`. No `Preload` without a limit.
- **Keyset pagination only:** `WHERE (conversation_id = ? AND id < ?) ORDER BY id DESC LIMIT ?`.
- Writes use `clause.Returning{}` to avoid read-after-write round trips. Upserts and idempotency use `clause.OnConflict`. Row locks use `clause.Locking{Strength: "UPDATE"}`.
- Bulk inserts use `CreateInBatches`. High-volume analytics use `pgx.CopyFrom` (bypassing GORM, documented exception).
- **N+1 is banned.** It is caught by a test helper that counts queries per request on key endpoints.
- Complex reporting queries may use `db.Raw` with named, reviewed SQL kept in `infra/queries/*.sql`.

### 8.4 Transaction rules
1. Transactions are **short and network-free**. No provider, gateway, Redis, or S3 calls inside them.
2. Use `READ COMMITTED` + explicit row locks, with fixed lock order (wallet → grants → holds → ledger).
3. Retry `40001`/`40P01` up to 3 times with jitter, through one `TxManager.WithTx(ctx, fn)` helper.
4. Role-level guards:
   - `statement_timeout`: api 3 s, worker 60 s.
   - `lock_timeout` 2 s.
   - `idle_in_transaction_session_timeout` 10 s.
5. Jobs are enqueued **inside the same tx** as the state change (River `InsertTx`). This is a transactional outbox with no dual-write bugs.

### 8.5 Indexing strategy
- Partial indexes for hot subsets (active, not deleted). Composite indexes match the `WHERE` + `ORDER BY` of keyset queries. Lookup-heavy lists use covering `INCLUDE` columns.
- BRIN for append-only time columns on partitions. GIN for trigram and full-text. HNSW for vectors with `ef_search` tuned per query (40–100).
- `pg_stat_statements` top-20 is reviewed weekly. Any query > 5 ms p95 on a hot path is a bug.

### 8.6 Partitioning, vacuum, bloat
- Partitions are as in §5.4.
- Per-table autovacuum for high-churn tables (`credit_holds`, `sessions`, `credit_wallets`, `generations`): `autovacuum_vacuum_scale_factor = 0.02`, `autovacuum_analyze_scale_factor = 0.01`.
- `fillfactor = 85` on `credit_wallets` and `conversations` to enable HOT updates.
- Bloat is monitored, with `pg_repack` available.

### 8.7 Read replicas
- **Routing is explicit**: a repository opts in per query with `Handles.Read(ctx, ReadReplicaOK)`; everything else (and everything inside a transaction) uses the primary. GORM `dbresolver` auto-splitting is not used.
- Routed to the replica: usage summaries, ledger and history pages older than 60 s, admin search.
- **Read-your-writes:** a user's reads go to the primary for 5 s after any write by that user (a Redis flag with TTL, set by `Handles.MarkWrite`, which httpx calls after a successful write).
- Replication lag > 2 s routes everything to the primary and raises an alert.

### 8.8 Migrations
- **Expand → migrate → contract** across at least two deploys. `CREATE INDEX CONCURRENTLY` runs in non-transactional goose migrations. Large backfills run as batched River jobs.
- Migrations are reviewed with a lock-impact note.
- CI runs `up → down → up` against a scratch database.

### 8.9 Supabase-specific requirements (if Postgres is hosted on Supabase)
- **Disable the auto-generated Data API (PostgREST) for app tables, or keep tables out of exposed schemas.** Use schema `app`, revoke all privileges from `anon`/`authenticated`, and enable RLS with no policies (deny-all) as defense in depth. Our Go API is the only data path.
- Long-lived API servers connect **directly** or through the **session-mode** pooler, with `PrepareStmt=true` and pgx statement cache.
- Behind a **transaction-mode** pooler, set pgx `default_query_exec_mode=exec` (or `simple_protocol`) and `PrepareStmt=false`, unless the pooler explicitly supports protocol-level prepared statements.
- River needs `LISTEN/NOTIFY` for low-latency job pickup. Over a transaction-mode pooler, run it in poll-only mode.
- Use a dedicated DB role for the API, separate from the Supabase `postgres` superuser. Least privilege.

---

## 9. Security

### 9.1 Threat model (top concerns)
1. Credit and money theft (double-spend, replay, forged payment callbacks).
2. Account takeover (OTP abuse, token theft).
3. Bronze-tier farming and API proxy reselling.
4. BOLA/IDOR on threads, files, and agents.
5. Prompt injection through documents and tools into data exfiltration.
6. SSRF via agent tools.
7. Malicious uploads.
8. Provider key leakage.
9. Insider misuse.

### 9.2 Controls mapped to OWASP API Security Top 10 (2023)

| Risk | Controls |
|------|----------|
| API1 BOLA | Every repository method takes `(workspace_id, actor)` and scopes its SQL. Unauthorized returns 404. An authz matrix test covers every endpoint × role × foreign-tenant case. |
| API2 Broken auth | EdDSA short-lived JWT, rotating refresh with reuse detection, device binding, OTP limits, step-up for sensitive operations |
| API3 Property-level authz | Explicit response DTOs (never serialize GORM models). Explicit allowlists for PATCH fields. |
| API4 Resource consumption | §6.5 limits, body caps, plan caps, holds, max tokens/steps/timeouts, upload quotas, global spend guard |
| API5 Function-level authz | Admin API on a separate listener + SSO/MFA + RBAC middleware. Route registration requires a declared permission. |
| API6 Sensitive business flows | Integrity tokens on signup, OTP, free-credit, and payment; velocity rules; one free grant per phone and device |
| API7 SSRF | `url_fetch` only allows `https` on ports 80/443. DNS is resolved **and the IP pinned**. Private, loopback, link-local, CGNAT, and metadata ranges are denied, and checks are repeated on every redirect (max 3). Limits: 2 MB, 10 s. Egress goes through a proxy. |
| API8 Misconfiguration | Hardened defaults, no debug routes publicly, CORS only for the admin origin, security headers at the edge, config validation at boot |
| API9 Inventory | OpenAPI is the single inventory. Unknown routes return 404. Deprecated endpoints have sunset headers. |
| API10 Unsafe consumption | Provider and gateway responses are schema-validated with size caps. Webhooks are verified. Tool outputs are treated as untrusted. |

### 9.3 Secrets and keys
- Provider keys, gateway credentials, the JWT signing keys, and the OTP pepper live in a **secret manager**. They are loaded at boot and hot-reloaded on rotation. They are never in env files in production or in images.
- BYOK keys and other user secrets use **envelope encryption** (KMS-wrapped DEK, AES-256-GCM). Plaintext never reaches logs.
- Rotation:
  - JWT keys: 90 days.
  - Provider keys: 90 days or on any suspicion.
  - Automated detection of leaked keys in the repo (secret scanning in CI).

### 9.4 Data protection and privacy
- TLS 1.2+ end to end. Database and object storage encrypted at rest. Private buckets only.
- **Prompts and outputs are never logged.** Logs carry IDs and sizes only, and user IDs are pseudonymized in analytics exports.
- Provider zero/limited-retention options are used where offered. Model-training opt-out is set on every provider account.
- Retention: Bronze history 90 days, paid until deleted. Account deletion completes in ≤ 30 days. Backups expire within 35 days.

### 9.5 Supply chain and runtime hardening
- Dependencies are pinned. Renovate is set to weekly. `govulncheck` gates CI. An SBOM (Syft) is attached to every image. Images are signed with cosign and verified at deploy.
- Containers are distroless, non-root, read-only rootfs, drop ALL capabilities, with seccomp `RuntimeDefault`. Network policies limit egress to providers, gateways, DB, Redis, and storage.
- External pentest before launch, then yearly and on major changes.

---

## 10. Anti-abuse controls (itemized)

| ID | Abuse vector | Controls |
|----|--------------|----------|
| BE-AB-01 | Free-allowance farming (multi-account) | Bronze grant only after phone OTP and a passing integrity verdict. One grant per phone, per device (integrity device-recall if available, plus install-ID heuristics), and per payment instrument. Signup velocity per IP/ASN/device. Disposable-email blocklist. |
| BE-AB-02 | Reselling our API as a cheap proxy | Integrity verdict bound to the session (re-checked on refresh and risky actions, **not per message**, to respect Play Integrity quotas). Bronze tier requires a `trusted` device. Anomaly detection on uniform timing, 24×7 activity, and non-app header fingerprints. |
| BE-AB-03 | Account sharing | Device caps per plan, concurrency slots, impossible-travel and IP-churn detection → step-up OTP |
| BE-AB-04 | Cost bombs (huge prompts, long outputs, agent loops) | Plan input caps, `max_output_tokens` fitted to balance, holds, tool-step, budget, and wall-clock caps, per-model max duration |
| BE-AB-05 | Concurrency flooding | Per-user slots (Lua), per-IP gen limit, Weave counts N slots |
| BE-AB-06 | OTP / SMS pumping (toll fraud) | `+880` only, per-phone, device, and IP limits, integrity required, SMS spend alarms, provider-side geo-lock |
| BE-AB-07 | Payment fraud and replay | Server-to-server verification only, amount, currency, and merchant match, unique gateway refs, idempotent fulfilment, ≤ 5 pending intents, chargeback → suspension and clawback |
| BE-AB-08 | Promo and referral abuse | Codes hashed and rate-limited. One per user, phone, and device. Referral reward only after the referee's first paid purchase that clears a 7-day hold. |
| BE-AB-09 | Harmful content generation | Speculative moderation, OSS output classifier, strike ladder, reports queue, zero-tolerance escalation |
| BE-AB-10 | Prompt injection via docs or tools | Untrusted-data wrapping, least-privilege tools, no cross-tenant retrieval (workspace filter enforced in SQL), no side-effect tools in v1 |
| BE-AB-11 | Upload abuse (malware, bombs, storage farming) | Type sniffing, ClamAV, sandboxed extraction limits, per-plan byte and page quotas, Bronze retention 90 days |
| BE-AB-12 | Enumeration and scraping | Uniform auth responses, 404-on-unauthorized, non-sequential IDs, keyset cursors that are opaque and HMAC-signed |
| BE-AB-13 | L7 DDoS and slowloris | Edge WAF and bot management, per-IP limits, strict server timeouts, ingress limiter |
| BE-AB-14 | Runaway provider spend | Per-provider daily USD budget with 80% alert and 100% Bronze-tier cut-off. Per-user daily anomaly (z-score vs. history) → hold for review. |
| BE-AB-15 | Insider misuse | Admin SSO+MFA, RBAC, dual control on credits, refunds, and pricing, immutable audit log, quarterly access review |

---

## 11. Resilience and graceful degradation

### 11.1 Degradation ladder

| Level | Trigger | Behavior |
|-------|---------|----------|
| L0 | Normal | — |
| L1 | Provider/model breaker open | Route to the fallback model (announced via `meta.fallback_from`). Lens shows the model as "degraded". |
| L2 | Load: shedding `free-gen` | Bronze tier limited to Lite models with a queue (≤ 1 s wait). Weave is paused for Bronze. |
| L3 | DB replica lag or primary pressure | Usage charts serve cached data with a "stale" flag. History reads go to the primary with smaller pages. Background jobs are paused. |
| L4 | Redis down | Per-instance in-memory limiter (conservative: half the limits). Concurrency enforced locally. Reattach disabled; clients retry the send with the same idempotency key. |
| L5 | Severe incident | `maintenance` flag: read-only history, generation off, payments queue verification only |

### 11.2 Dependency failure matrix

| Dependency | Timeout | Retry | Breaker | Fallback |
|------------|---------|-------|---------|----------|
| AI provider | First byte 60 s; idle between chunks 45 s | ≤ 2, before first token only | Per (provider, model) | Fallback chain |
| Moderation API | 300 ms | 0 | ✓ | Local filter + async post-check |
| Postgres | Statement 3 s (api) | Tx retry on 40001/40P01 | — | L3 |
| Redis | 50 ms | 1 | ✓ | L4 |
| Object storage | 5 s (presign is local) | 2 | ✓ | Uploads disabled, banner |
| SMS gateway | 5 s | Failover to the secondary provider | ✓ | Email OTP |
| Payment gateway | 15 s | Query-based, idempotent | Per gateway | Hide the method in the picker (via `/config`) |
| FCM | 10 s | Job retries | — | In-app inbox only |

---

## 12. Observability and continuous profiling

- **Logs:** `slog` JSON with `trace_id`, `request_id`, route, status, latency, and a pseudonymous `uid`. Success logs sampled at 10%. **No prompt or response content, OTPs, or tokens.**
- **Metrics (Prometheus):**
  - **HTTP:** RED per route.
  - **Generation:** `gen_ttft_seconds{provider,model}`, `gen_gateway_overhead_seconds`, `gen_tokens_per_second`, `gen_active`, `gen_fallback_total`.
  - **Streaming:** `sse_clients`, `sse_dropped_slow_total`, `sse_coalesce_bytes`.
  - **Pools:** `pool_wait_seconds{pool}`, `pool_saturation{pool}`.
  - **DB:** `db_pool_acquire_wait_seconds`, `db_tx_duration_seconds`.
  - **Credits:** `credits_holds_active`, `ledger_drift_mc`.
  - **Payments:** `payment_success_ratio{gateway}`.
  - **Moderation:** `moderation_action_total`.
  - **Runtime:** goroutines, heap, GC pauses, scheduler latency (`runtime/metrics`).
- **Tracing:** OpenTelemetry with spans for middleware, Redis, DB (GORM plugin), provider calls (with TTFT event), and jobs. Tail-sampling keeps 100% of errors and slow traces, 5% of others.
- **Continuous profiling:** the **Grafana Pyroscope** Go SDK is always on in production (CPU, alloc, inuse, goroutine, mutex, block; mutex/block sampled at low rates). Profiles are labeled by route and pool.
  - **PGO:** a weekly job merges production CPU profiles into `default.pgo`, which is committed and used by builds.
  - **Regression gate:** staging k6 runs compare profiles and p95 against the previous release.
- **Dashboards:** API golden signals, streaming, providers (latency/errors/cost), DB, credits and payments, abuse.
- **Alerts:** SLO burn rates (2 h / 6 h windows), ledger drift, payment success drop, spend guard, replica lag, and pool saturation.

---

## 13. Performance budgets and SLOs

| Metric | Target | Validated by |
|--------|--------|--------------|
| Non-AI endpoints (server time) | p50 < 15 ms · p95 < 50 ms · p99 < 120 ms | k6 + metrics |
| Gateway overhead on TTFT (request received → first token flushed, minus provider TTFT) | p95 < 40 ms | `gen_gateway_overhead_seconds` |
| Chunk delivery (provider chunk → client flush) | p95 < 30 ms | Tracing event |
| Hot DB queries | p95 < 5 ms · pool acquire p99 < 2 ms | pg_stat_statements, pool metrics |
| Capacity per instance (2 vCPU / 4 GB) | ≥ 3,000 RPS cached GETs · ≥ 5,000 concurrent SSE streams · < 64 KB per idle stream | Nightly k6 against the fake provider |
| Payment → credits visible | p95 < 10 s after the gateway confirms | Metric |
| Availability | 99.9% API / month | SLO burn |

> These targets must be **validated by load test** before launch (BE-124). The fake provider (BE-009) makes load tests free and deterministic: configurable TTFT, tokens per second, error rate, and stall injection.

---

## 14. Testing strategy

| Layer | What | Tools |
|-------|------|-------|
| Unit | Domain rules (pricing math, consumption order, entitlements), table-driven | `testing`, testify |
| Property | Ledger invariants under random op sequences (Σ ledger = balance, held ≤ balance) | `rapid` |
| Concurrency | 200 parallel holds and settles on one wallet: never negative, no double capture, no deadlock | `-race`, testcontainers |
| Repository | Every query against real Postgres 17/18 + pgvector | testcontainers-go |
| Contract | Handlers match OpenAPI. Generated Kotlin client compiles against the spec. | oapi-codegen, schemathesis (fuzz) |
| Provider adapters | Recorded SSE fixtures replayed via `httptest`, covering malformed chunks, stalls, mid-stream errors | Go fuzzing on SSE parsers |
| Payments | Gateway sandboxes plus simulated webhook races (webhook before or after redirect, duplicates) | Integration suite |
| Security | Authz matrix (every endpoint × role × foreign tenant), SSRF suite, upload bombs | Custom + ZAP baseline |
| Load and soak | 1 h soak at 2× launch peak. Spike tests for shedding behavior. | k6, Pyroscope diff |
| Chaos | Kill Redis, add DB latency, open provider breakers in staging | Toxiproxy |

---

## 15. CI/CD, environments, configuration

- **Pipeline (GitHub Actions):**
  1. lint
  2. unit + `-race`
  3. integration (testcontainers)
  4. `govulncheck`
  5. OpenAPI drift check
  6. build with PGO
  7. distroless image
  8. Trivy
  9. SBOM
  10. cosign sign
  11. deploy to staging
  12. migrations (expand)
  13. smoke + k6 short
  14. **canary 10%** with automatic rollback on SLO regression
  15. 100%
- **Environments:**
  - `local`: docker compose with Postgres + pgvector, Redis, MinIO, fake provider, mail/SMS sinks.
  - `dev`, `staging` (production-like, gateway sandboxes), `prod`.
- **Key configuration** (env + secret manager):

| Key | Example / default |
|-----|-------------------|
| `APP_ENV`, `HTTP_ADDR` | `prod`, `:8080` |
| `ADMIN_ADDR` (admin API only), `ADMIN_ENABLED` | `:9090`, `false` |
| `OPS_ADDR` (`/healthz`, `/readyz`, `/metrics`, `/debug/pprof`) | `:9091` |
| `DB_DSN`, `DB_MAX_CONNS`, `DB_DIRECT_CONN`, `DB_REPLICA_DSN` | —, `6`, `true`, — |
| `REDIS_URL` | — |
| `S3_ENDPOINT`, `S3_BUCKET_*`, `CDN_SIGNING_KEY` | — |
| `JWT_ACTIVE_KID`, `JWT_KEYS_SECRET_REF` | — |
| `OPENROUTER_BASE_URL`, `OPENROUTER_API_KEYS_SECRET_REF`, `OPENROUTER_DAILY_BUDGET_USD`, `OPENROUTER_MIN_BALANCE_USD`, `OPENROUTER_APP_TITLE`, `OPENROUTER_HTTP_REFERER` | `https://openrouter.ai/api/v1`, —, `500`, `200`, optional attribution headers |
| `HF_BASE_URL`, `HF_TOKEN_SECRET_REF`, `HF_MONTHLY_BUDGET_USD`, `HF_ENDPOINT_URLS` | `https://router.huggingface.co/v1`, —, `300`, optional map of dedicated endpoints |
| `PLAY_INTEGRITY_*`, `GOOGLE_OAUTH_CLIENT_IDS` (must include the **web** client ID, §4.1) | — |
| `CURSOR_KEYS_SECRET_REF` | — (HMAC keys for opaque cursors, rotatable) |
| `VAT_RATE_BP` | `1500` (15%, verify D-04) |
| `CREDIT_HOLD_TTL_DEFAULT` | `15m` (callers normally pass model max duration + 5 min) |
| `CHAT_UTILITY_MODEL_ID` | — (Lite model for titles and summaries) |
| `CLAMD_ADDR`, `DOC_EXTRACTOR_URL` | worker sidecars (`127.0.0.1:3310`, `http://127.0.0.1:7080`) |
| `EGRESS_PROXY_URL` | — (agent `url_fetch` / `web_search` egress) |
| `PAY_BKASH_*`, `PAY_SSLCZ_*`, `PAY_NAGAD_*` | sandbox/prod |
| `SMS_PRIMARY`, `SMS_SECONDARY` | — |
| `GOMEMLIMIT`, `GOGC` | 85% of the limit, `100` |
| `PYROSCOPE_URL`, `OTEL_EXPORTER_OTLP_ENDPOINT` | — |

---

## 16. Compliance checklist (verify with counsel and finance)

- [ ] Bangladesh personal-data protection law: current status, consent, cross-border transfer (servers outside BD), breach notification (D-03).
- [ ] Bangladesh Bank and payment-gateway merchant rules. Refund timelines.
- [ ] VAT registration and rate on digital services. Invoice format and numbering (D-04).
- [ ] Provider terms: resale and wrapping permitted, regional availability for BD users, usage-policy pass-through (D-02).
- [ ] Mandatory reporting obligations for illegal content (zero-tolerance categories).
- [ ] Google Play: payments policy (D-01), user data and Data safety, account deletion, AI-generated content policy.

---

## 17. Delivery backlog (itemized)

### Phase 0 — Foundation
| ID | Item | P |
|----|------|---|
| BE-001 | Repo scaffold, Taskfile, docker-compose (pg+pgvector, redis, minio, fake provider) | P0 |
| BE-002 | Typed config + secret manager loader, validated at boot | P0 |
| BE-003 | HTTP server, middleware chain (request-id, recover, slog, OTel, timeouts, body limit, trusted proxies, ingress limiter) | P0 |
| BE-004 | pgxpool + GORM + TxManager (join semantics) + River + explicit replica routing | P0 |
| BE-005 | goose migrations + baseline schema (`app` schema, roles, grants) | P0 |
| BE-006 | Observability: metrics, tracing, Pyroscope, internal pprof/admin listener | P0 |
| BE-007 | problem+json mapping, validator, error code registry | P0 |
| BE-008 | OpenAPI 3.1 skeleton + oapi-codegen (Gin) + CI drift check | P0 |
| BE-009 | Fake provider (OpenAI-compatible SSE; TTFT/TPS/error/stall knobs) | P0 |
| BE-010 | CI/CD pipeline incl. PGO build, image signing, canary | P0 |

### Phase 1 — Core launch
| ID | Item | P |
|----|------|---|
| BE-101 | Auth: phone OTP (dual SMS adapters), Google sign-in, email OTP, refresh rotation + reuse detection, sessions, step-up | P0 |
| BE-102 | Play Integrity verification, device risk tiers | P0 |
| BE-103 | Users, devices, personal workspace bootstrap, profile | P0 |
| BE-104 | Rate limiting + concurrency + denylist (single Lua), local fallback limiter | P0 |
| BE-105 | Catalog + versioned pricing + `/models` `/plans` `/products` `/config` with ETag + kill switches | P0 |
| BE-106 | Provider adapters: OpenAI, Anthropic, Gemini, OpenAI-compatible (OSS) | P0 |
| BE-107 | Key pools, header-learned rate buckets, breakers, fallback routing, connection pre-warm | P0 |
| BE-108 | Generation Manager, SSE writer (coalescing), Redis Streams reattach, cancel, graceful drain | P0 |
| BE-109 | Conversations and messages, keyset pagination, branching/head, trash and undo, search | P0 |
| BE-110 | Context assembly (token budget, rolling summary job), auto-title job | P0 |
| BE-111 | Vision attachments (image input) | P1 |
| BE-112 | Moderation (local + speculative provider), strike ladder, `/reports` | P0 |
| BE-113 | Wallet, grants, holds, ledger, settle-retry, sweeper, expiry, nightly reconciliation | P0 |
| BE-114 | Entitlements service with pub/sub invalidation | P0 |
| BE-115 | Subscriptions lifecycle (activate, remind, renew-if-supported, grace, expire, upgrade/downgrade) + free daily allowance | P0 |
| BE-116 | Payments: bKash (P0), SSLCommerz (P0), Nagad (P1); webhooks; reconciliation; refunds | P0 |
| BE-117 | Invoices (sequential numbering, VAT line, PDF) | P1 |
| BE-118 | Usage events (in settle tx), rollups, `/usage/summary`, margin view | P0 |
| BE-119 | Files: presigned upload, sniff + ClamAV scan, image re-encode | P0 |
| BE-120 | `/config`: flags, force update, maintenance | P0 |
| BE-121 | Account deletion + data export jobs | P0 |
| BE-122 | Admin API v1 (users, credits with dual control, catalog/pricing, kill switches, refunds, abuse queue, audit) | P0 |
| BE-123 | Global provider spend guard + per-user anomaly holds | P0 |
| BE-124 | Load, soak, and chaos suites; SLO gates in CI | P0 |
| BE-125 | Security review + external pentest + fixes | P0 |
| BE-126 | Google Play Billing adapter + RTDN (conditional on D-01) | P0* |

### Phase 2 — Creation suite
| ID | Item | P |
|----|------|---|
| BE-201 | Image generation jobs, storage, thumbnails, blurhash, signed CDN URLs, OSS output classifier | P0 |
| BE-202 | Document pipeline: extractor sidecar, chunking, embeddings, pgvector HNSW, hybrid retrieval (RRF), citations | P0 |
| BE-203 | Native-file routing for capable models (whole-doc mode) | P1 |
| BE-204 | Custom agents: CRUD, immutable versions, tool loop with budgets, tools v1 | P0 |
| BE-205 | SSRF-safe `url_fetch` + `web_search` tool via egress proxy | P1 |
| BE-206 | Weave multiplexed streaming + keep-lane | P1 |
| BE-207 | Push notifications (FCM) + quiet hours | P1 |
| BE-208 | Promo codes and referrals with fraud rules | P2 |
| BE-209 | Auto lens (router: cheapest capable model by task class) | P2 |
| BE-210 | Provider prompt caching for stable prefixes + cached-token pricing | P1 |

### Phase 3 — Teams and scale
| ID | Item | P |
|----|------|---|
| BE-301 | Team workspaces: invites, roles, pooled wallet, member caps, per-member limits | P1 |
| BE-302 | Wallet sharding for hot team wallets | P2 |
| BE-303 | Agent sharing + public gallery with review workflow | P2 |
| BE-304 | BYOK (envelope-encrypted, platform fee pricing) | P2 |
| BE-305 | Public read-only share links for threads | P2 |
| BE-306 | Web client support (CORS, cookie-session variant, CSRF) | P2 |
| BE-307 | Extract the streaming gateway into its own deployable (only if profiling justifies it) | P2 |

---

## 18. Open decisions (backend)

| ID | Question | Recommendation |
|----|----------|----------------|
| BE-D1 | GORM vs. Ent/Bun | **GORM** (mandated ORM, largest ecosystem). Hot-path SQL kept explicit. Revisit only if profiles show ORM overhead > 5% CPU. |
| BE-D2 | Managed Postgres: Supabase vs. RDS/Cloud SQL | Either works. If Supabase: §8.9 is mandatory. |
| BE-D3 | Kubernetes vs. a managed container platform | Start managed if the team is small. The LB **must** support long-lived SSE (≥ 300 s idle). |
| BE-D4 | Document extractor: self-hosted (Tika/unstructured) vs. provider-native only | Hybrid (§4.9) |
| BE-D5 | Embedding model and dimension | Pick by Bangla+English retrieval eval. `halfvec(1536)` is a placeholder. |

---

## 19. Device-only images (overrides §4.8, §4.17, §5.2, §6.2, §6.3 where they conflict)

**Rule:** chat images (vision input and generated output) never touch object storage. Documents are unchanged.

### 19.1 Vision input (user-sent images)
- `POST /v1/conversations/{id}/messages` also accepts **`multipart/form-data`**: a `json` part (the normal body) plus up to **3** `image` parts.
  - Each image is **≤ 1.5 MB** and **≤ 2048 px** on its longest side (the client compresses first).
  - This route's body limit is **6 MB**. Every other route stays at 256 KB.
  - Rate class `gen` applies, plus a **daily image-input ceiling** (see 03).
- **Processing happens in memory only:**
  1. Sniff magic bytes (JPEG, PNG, or WebP only).
  2. Check the dimensions and pixel count **before decode** (≤ 2048×2048; decompression-bomb guard).
  3. Re-encode with EXIF stripped.
  4. Run moderation: the local filter plus the Hugging Face safety model.
  5. Send to the upstream as a `data:` URL (`llm.Part{Kind: Image, Data, MIME}`).
  6. **Discard the bytes.** No `files` row is written and nothing goes to S3. The `image_input` file purpose and its presigned upload are **removed**.
- **What the message stores** is a placeholder part `{kind:"image", local_ref, sha256, width, height, mime, bytes}`, with no pixels.
- **Later turns:**
  - The client sends `reattach_images: [{local_ref, bytes}]` for images that are still within the context window. The server verifies that `sha256` matches the stored placeholder; on a mismatch it returns `400 validation.failed` (`image_mismatch`), which prevents swapping images.
  - Otherwise, the server uses a **caption** created on the first turn instead of the image. The caption comes from a cheap Hugging Face or Lite model, its cost is absorbed by the platform, and it is stored in `messages.parts[].caption`.

### 19.2 Generated images
- `image.generate` puts the result bytes in a **Redis buffer**:
  - Key `img:buf:{image_id}`, TTL **10 min**, maximum size **8 MB** per image.
  - Plus a single-use download token, `img:tok:{token}` → `image_id`.
- The SSE `image` event carries `{image_id, download_token, sha256, width, height, blurhash, bytes}`.
- **`GET /v1/images/{id}/content?token=`** requires auth and must be called by the owning user.
  - The token is **single-use**: an atomic `GETDEL` of the token, then the buffer is streamed and **deleted after a full send**.
  - Replay, a wrong user, or an expired token returns 404.
  - Rate class `read`.
- **Never downloaded within the TTL:** the generation becomes `expired_undelivered` and the hold is **released (refunded)**, or the ledger is reversed if the hold was already captured.
- The `images` table keeps **metadata only**: prompt, model, width, height, sha256, blurhash, safety, status. The `storage_key`, `thumb_key` and `display_key` columns are **dropped**. There are no thumbnails, no CDN, no signed URLs, and the `media` bucket is no longer used for images.

### 19.3 Moderation evidence
Zero-tolerance hits store **only a perceptual hash, SHA-256 and metadata** in `moderation_evidence`, never pixels. Whether we must preserve the actual content is a legal question (00 D-12).
