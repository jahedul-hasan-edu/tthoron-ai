# gateway — Implementation Spec

> Folder: `backend/internal/modules/gateway/` · Parent: 01 §4.5, §7.2, §7.7, §11.2 · 00 §6.6 · Backlog: BE-106, BE-107, BE-123, BE-210 · Status: Draft v0.1

## 1. Purpose & boundaries

**Owns:**
- **Exactly two upstream adapters** behind the `Provider` port. Both are OpenAI-compatible chat completions with SSE streaming, built on **one shared client** (`infra/oaicompat`) with a config per upstream. We host and train no models and call no vendor API directly.

  | Upstream | Base URL | Serves | Model id |
  |----------|----------|--------|----------|
  | `openrouter` | `https://openrouter.ai/api/v1` | **Paid tiers**: GPT, Claude, Gemini, and premium open models | OpenRouter slug (`anthropic/…`, `openai/…`) |
  | `huggingface` | `https://router.huggingface.co/v1` (HF Inference Providers, HF token). Scale-up option: dedicated Inference Endpoints. | **Bronze tier** (open-source models), plus embeddings, the moderation classifier, (Bronze has no image generation) | HF repo id |

- **Routing rule:** catalog `models.upstream` ∈ {`openrouter`, `huggingface`}.
  - **Bronze traffic is never routed to OpenRouter.** This is a cost guard, enforced again here after entitlement.
  - Bronze fallback stays within HF models. Paid fallback stays within OpenRouter (OpenRouter `models` fallback list plus our breaker).
  - Paid plans may use HF models if the catalog allows it.
- Translation to and from `pkg/llm` (one table, since both upstreams are OpenAI-compatible).
- Key pool per upstream (optional, for rate headroom), with 429 / `Retry-After` cooldowns.
- Per-(provider, model) slot pools (01 §2.3 step 7, executed on behalf of the Generation Manager).
- Circuit breakers, retries before the first token, the fallback chain, transport tuning and pre-warm.
- Prompt-cache hints, the token estimator, and the spend guard.

**Does NOT own:**
- Credits or holds (`credit`, orchestrated by `generation`).
- Moderation.
- Persistence.
- Prices and model rows (`catalog`).
- Tool execution (`agent`).

## 2. Files to create

```
gateway/
├── module.go                     # New(Deps); Jobs() → spend.guard; implements catalog.TokenEstimator
├── domain/
│   ├── types.go                  # RouteRequest, RouteInfo, ImageRouteRequest, Caps, Priority, APIKey, RateHeaders
│   ├── ports.go                  # Provider, ProviderFactory, KeyPool, SpendCounter, HeaderObserver
│   └── errors.go                 # ProviderError + ErrKind classification
├── app/
│   ├── router.go                 # Router.Stream / Image / Embed (backend/SPEC §5)
│   ├── retrystream.go            # wraps llm.ChatStream: transparent retry before first token, idle watchdog
│   ├── fallback.go               # eligibility + chain walk
│   ├── slots.go                  # semaphore.Weighted per (provider, model), priority wait budgets
│   ├── keypool.go                # headroom scoring, cooldowns
│   ├── breakers.go               # gobreaker v2 registry
│   ├── estimator.go              # TokenEstimator (script-aware)
│   └── spendguard.go             # state machine + Invalidator listener
├── infra/
│   ├── transport.go              # tuned http.Transport per provider + Prewarm
│   ├── oaicompat/   client.go translate.go stream.go   # shared OpenAI-compatible chat/images/embeddings client
│   ├── openrouter/  adapter.go routing.go (models fallback list, provider prefs, data-collection deny) balance.go (credit-balance poll)
│   ├── huggingface/ adapter.go endpoints.go (router vs dedicated Inference Endpoint per model) coldstart.go (503/loading → backoff)
│   ├── headers.go                # 429 / Retry-After / rate-limit headers (both upstreams)
│   ├── spend_redis.go            # INCRBY spend:{provider}:{day}
│   ├── jobs.go                   # spend.guard worker
│   └── metrics.go
└── testdata/                     # recorded SSE fixtures per provider (normal, tools, errors, stalls)
```

## 3. Domain model

```go
type Priority uint8 // PriorityPaid | PriorityFree | PriorityBackground
type RouteRequest struct {
    ModelID string; AllowFallback bool; AllowedTiers []catalog.Tier
    Chat llm.ChatRequest; Priority Priority
    Need catalog.Capabilities          // capabilities a fallback must also have (vision, tools, files…)
}
type RouteInfo struct{ ModelUsed, FallbackFrom, KeyID string; Attempts int; ProviderTTFB time.Duration }
type ImageRouteRequest struct{ ModelID string; Req llm.ImageRequest; Priority Priority }
type APIKey struct{ ID, ProviderID string; Secret []byte; DeclaredRPM, DeclaredTPM int }

type ErrKind uint8 // Retryable | RateLimited | Overloaded | Timeout | ContextTooLong | ContentFiltered | Auth | BadRequest | Unknown
type ProviderError struct{ Provider, Model string; Status int; Kind ErrKind; RetryAfter time.Duration; Code, Msg string }
```

**Breaker state per (provider, model):** `closed → open` (≥ 20 requests in a 30 s window with failure ratio ≥ 50%) `→ half-open` after 15 s (3 probes) `→ closed | open`.
- Failures that count: `Retryable`, `Overloaded`, `Timeout`, connection errors, and mid-stream errors.
- Failures that do **not** count: `BadRequest`, `ContentFiltered`, `ContextTooLong`, `Auth`. Auth pages on-call instead.

**Spend-guard state per provider:**

| State | Condition (spend vs. daily budget) | Effect |
|-------|-------------------------------------|--------|
| `normal` | < 80% | — |
| `alert` | ≥ 80% | Alert once per day |
| `cut` (openrouter) | ≥ 100% | Paid traffic falls back to HF models where the catalog allows, otherwise `overloaded` |
| `cut` (huggingface) | ≥ 100% of the monthly budget | Bronze traffic gets `overloaded` with the "busy" UX. **Never** falls back to OpenRouter. |

**Budgets:** OpenRouter has a **daily** USD budget (day boundary 00:00 Asia/Dhaka). Hugging Face has a **monthly** USD budget. The `balance.go` poller also alerts when the OpenRouter credit balance falls below `OPENROUTER_MIN_BALANCE_USD`. Top up before it reaches zero.

## 4. Ports & contracts

```go
type Provider interface {                       // 01 §4.5 — one instance per (provider, API key)
    ID() string
    Capabilities() Caps
    StreamChat(ctx context.Context, req llm.ChatRequest) (llm.ChatStream, error)
    GenerateImage(ctx context.Context, req llm.ImageRequest) (llm.ImageResult, error)
    Embed(ctx context.Context, req llm.EmbedRequest) (llm.EmbedResult, error)
}
type ProviderFactory interface{ New(key APIKey, t *http.Transport, obs HeaderObserver) (Provider, error) }
type HeaderObserver interface{ Observe(keyID string, h RateHeaders) }   // learned headroom
type SpendCounter interface{ Add(ctx context.Context, provider string, usdMicros int64) error; Today(ctx context.Context) (map[string]int64, error) }
```

- **Exposed:** `Router.Stream / Image / Embed` (backend/SPEC §5), and `catalog.TokenEstimator` (`EstimateText`, `EstimateImage`). Also `EstimateInput(modelID string, req llm.ChatRequest) int`, used by `generation` for hold sizing.
- **Consumed:** `catalog.Service` (`Model`, `Price` for cost), `platform/redis.Invalidator` (topics `catalog`, `spendguard`), and the platform secret loader for keys.
- **Content parts:** adapters read `llm.Part.URL` / `Part.Data` for images and files. The `ContextBuilder` fills these in (see the chat spec). If a provider cannot fetch URLs, the adapter downloads the bytes itself (≤ 10 MB, 5 s timeout) and inlines them as base64.

## 5. Use-cases

### 5.1 `Router.Stream(ctx, RouteRequest)`
1. `m := catalog.Model(ModelID)`. If its effective status is `disabled`, go straight to fallback.
2. **Spend guard:** if the provider's state cuts this priority, go to fallback.
3. **Breaker:** if open, go to fallback.
4. **Slot:** `slots[(provider, model)].Acquire(ctx, 1)` with a wait budget of 2 s (paid) or 1 s (free) via `context.WithTimeout`. On timeout, go to fallback, otherwise return `apperr provider.unavailable`.
5. **Key:** `keypool.Pick(provider, estTokens)`. Choose the highest headroom score (`min(reqRem/reqLim, tokRem/tokLim)`), skipping keys in cooldown. Return `ProviderError{RateLimited}` if all keys are cooling.
6. Call `provider.StreamChat`. Wrap the result in a **`retryStream`**:
   - Before the first content event (`Delta | Reasoning | ToolCall`), a `Retryable | RateLimited | Overloaded | Timeout` error triggers a re-issue. Up to **2 retries**, jittered 100 → 400 ms, switching key on `RateLimited`.
   - After the first content event, errors pass through unchanged. **No mid-stream retry.**
   - An idle watchdog fires 45 s after the last chunk with `ProviderError{Timeout}`.
   - `Close()` releases the slot, records the breaker outcome, and adds spend (from the `Usage` event × `Price.Cost`).
7. Return `RouteInfo{ModelUsed, FallbackFrom, KeyID, Attempts, ProviderTTFB}`.

### 5.2 Fallback (`fallback.go`)
- Allowed only if `AllowFallback` is set.
- Walk `m.FallbackModelIDs` in order. Each candidate must be `enabled`, have `tier ≤ m.tier` and be in `AllowedTiers`, support all `Need` capabilities, and have a closed or half-open breaker.
- Re-enter at step 2 with `FallbackFrom = m.ID`.
- Maximum chain depth is 2.

### 5.3 `Image` / `Embed`
- Same slot, key, breaker, and spend path, without streaming.
- **Embed** batches ≤ `GW_EMBED_BATCH` (96) inputs per call. Larger requests are split and run with ≤ 4 concurrent calls (errgroup).

### 5.4 Translation (`infra/oaicompat/translate.go`, shared by both upstreams)

| `llm` | Chat Completions |
|-------|------------------|
| `System` | `system` message |
| `user` / `assistant` | `user` / `assistant` |
| `tool` | `tool` message (`tool_call_id`) |
| `ToolSpec` | `tools[].function.parameters` |
| Image/file part | `image_url` content part (signed URL or base64 data URL) |

- **Stop reasons:** `stop`→end · `length`→max_tokens · `tool_calls`→tool_use · `content_filter`→content_filter.
- **Usage:** `In = prompt_tokens − prompt_tokens_details.cached_tokens` (if present), `CachedIn` = the cached-token count or 0, `Out = completion_tokens`, `Reasoning = completion_tokens_details.reasoning_tokens` or 0. The request sets `stream_options.include_usage=true`.
- **Cost:** where OpenRouter returns per-request cost (usage accounting), we record it as `provider_cost_usd_micros`. Otherwise cost = usage × catalog price. For HF, cost = billed usage where reported, else the catalog's amortized rate.
- **Stream:** `choices[0].delta.content` → Delta. `delta.reasoning` / `reasoning_content` (if present) → Reasoning state only. `delta.tool_calls[]` are merged by index. The final chunk carries `usage`.
- **Upstream quirks:**
  - OpenRouter can return mid-stream error objects and `: OPENROUTER PROCESSING` comment lines. Treat comments as keep-alives.
  - HF can return 503 with "model loading" while a model cold-starts. Treat this as `Overloaded` with a backoff of `estimated_time` (capped at 20 s), only before the first token.
  - Verify both behaviors against current docs.

### 5.5 Prompt caching (BE-210)
`llm.ChatRequest.CacheBreakpoints` lists message indexes that end a stable prefix. `-1` means the end of `System`.
- **openrouter:** pass cache hints only for models where OpenRouter supports them (e.g. `cache_control` on content parts for Anthropic-family slugs). Otherwise rely on the upstream's automatic prefix caching. Verify per model family in OpenRouter's docs.
- **huggingface:** ignored.

### 5.6 Token estimator (`estimator.go`)
- One heuristic for all models (a per-family tokenizer is an optional refinement):
  `tokens = ceil(latin_chars/3.2 + bengali_runes/1.6 + other_runes/1.0) × 1.15`.
- Images use `catalog.Model.Caps`-specific config (`image_token_estimate`, default 1,600 per image).
- Calibration: on each completed generation, record `est/actual` into `gw_estimate_error_ratio{model,script}`. The factors are config values and are reviewed weekly.

## 6. Transport

N/A. There are no public routes. Admin reads provider health through `admin` (metrics query), and key reload is a secret-manager watch.

## 7. Persistence

No tables. Spend counters live in Redis as `spend:{provider}:{YYYY-MM-DD}` (`INCRBY` µUSD, TTL 3 days). Their durable record is `usage_events.provider_cost_usd_micros`. On Redis loss the guard rebuilds from `SELECT provider, sum(...) FROM usage_events WHERE occurred_at >= day_start GROUP BY provider` (replica).

## 8. Jobs

| Kind | Queue | Schedule | Behavior |
|------|-------|----------|----------|
| `spend.guard` | maintenance | every 1 min | Read `SpendCounter.Today` → compute each provider's state → on change, `Invalidator.Publish("spendguard", provider)` → alert on the `alert` transition (once per day per provider) |

## 9. Concurrency & performance

- **One `http.Transport` per provider:** `ForceAttemptHTTP2`, `MaxIdleConns 1024`, `MaxIdleConnsPerHost 256`, `IdleConnTimeout 90s`, `TLSHandshakeTimeout 5s`, `ResponseHeaderTimeout 60s`, `ExpectContinueTimeout 1s`. All per-key SDK clients of a provider share it.
- **Pre-warm at boot:** `GW_PREWARM_CONNS` parallel `HEAD`/cheap `GET`s per provider host before readiness becomes true.
- **Slot pools:** `semaphore.Weighted` sized from config (initially 64–512, ≤ key-pool RPM/TPM headroom). Wait-time metric per pool.
- **Stream parsing:** `bufio.Reader` line scanning with pooled 32 KB buffers (`sync.Pool`). Deltas are emitted as `string` slices of one reused builder per event. No per-chunk JSON re-marshal beyond the SDK decode.
- **Key-pool state** is sharded per provider with `atomic` counters. Picking a key is O(keys) with no lock on the hot path. Header observations take a short mutex per key.
- **Budget:** Router overhead excluding the network (spend + breaker + slot uncontended + key pick) is < 50 µs.

## 10. Security & abuse

- Keys come only from the secret manager. They are held in memory as `[]byte` and never logged. `ProviderError.Msg` is scrubbed of keys and echoed prompts.
- `UserRef` is sent to providers as `sha256(user_id ‖ pepper)[:16]` for their abuse tracking. It is never the raw ID.
- The spend guard and per-key cooldowns implement BE-AB-14.
- Provider responses are size-capped: the stream event line max is 1 MB; a larger line returns `ProviderError{BadRequest}` and closes the stream.
- Image URLs passed to providers are short-TTL signed URLs (10 min).

## 11. Config

| Key | Default |
|-----|---------|
| `OPENROUTER_BASE_URL` / `OPENROUTER_API_KEYS_SECRET_REF` | `https://openrouter.ai/api/v1` / — |
| `OPENROUTER_DAILY_BUDGET_USD` / `OPENROUTER_MIN_BALANCE_USD` | `500` / `200` |
| `OPENROUTER_APP_TITLE` / `OPENROUTER_HTTP_REFERER` | optional attribution headers |
| `HF_BASE_URL` / `HF_TOKEN_SECRET_REF` | `https://router.huggingface.co/v1` / — |
| `HF_MONTHLY_BUDGET_USD` | `300` |
| `HF_ENDPOINT_URLS` | — (map of model id → dedicated Inference Endpoint URL; optional) |
| `GW_SLOTS_<PROVIDER>_<MODEL>` / `GW_SLOTS_DEFAULT` | — / `128` |
| `GW_SLOT_WAIT_PAID` / `GW_SLOT_WAIT_FREE` | `2s` / `1s` |
| `GW_RETRY_MAX` | `2` |
| `GW_FIRST_BYTE_TIMEOUT` / `GW_IDLE_TIMEOUT` | `60s` / `45s` |
| `GW_BREAKER_MIN_REQ` / `_FAIL_RATIO` / `_OPEN_FOR` / `_PROBES` | `20` / `0.5` / `15s` / `3` |
| `GW_PREWARM_CONNS` | `4` |
| `GW_EMBED_BATCH` | `96` |
| `GW_EST_BENGALI_CHARS_PER_TOKEN` / `GW_EST_LATIN_CHARS_PER_TOKEN` / `GW_EST_SAFETY` | `1.6` / `3.2` / `1.15` |
| `GW_USERREF_PEPPER_SECRET_REF` | — |

## 12. Observability

- **Metrics:**
  - `gw_provider_requests_total{provider,model,outcome}`
  - `gw_provider_ttfb_seconds{provider,model}`
  - `gw_retries_total{provider,reason}`
  - `gw_fallback_total{from,to}`
  - `gw_breaker_state{provider,model}`
  - `gw_key_headroom_ratio{provider,key}`
  - `gw_key_cooldowns_total`
  - `pool_wait_seconds{pool="provider:<p>:<m>"}`
  - `pool_saturation{pool}`
  - `gw_spend_usd{provider}`
  - `gw_spend_state{provider}`
  - `gw_estimate_error_ratio{model,script}`
  - `gw_stream_idle_timeouts_total`
- **Spans:** `gateway.route` with child spans `gateway.slot_wait`, `gateway.provider_call` (event `first_byte`), and `gateway.retry`. Attributes: provider, model, key_id, attempt, fallback_from.
- **Logs:** breaker transitions, key cooldowns, spend-guard transitions. Never prompt content.

## 13. Tests & acceptance checklist

- [ ] Each adapter replays `testdata/` fixtures, covering: plain text, multi-tool calls, reasoning, usage with caching, content filter, malformed line, mid-stream error, 60 s stall. The normalized `llm.Event` sequences are golden-tested.
- [ ] Usage normalization is correct for both upstreams (cached and reasoning cases included). The OpenRouter-reported cost is preferred when present.
- [ ] **A Bronze-priority request can never reach the `openrouter` adapter.** This holds even when the request's `ModelID` points at an OpenRouter model and even under fallback. The request is rejected with `plan.model_not_allowed`.
- [ ] An HF cold-start 503 backs off and retries before the first token. When the budget is exhausted, the request returns `overloaded`.
- [ ] `retryStream` retries only before the first content event. After a delta, an injected error surfaces with no retry.
- [ ] Fallback respects tier, capabilities, `AllowedTiers`, breaker state, and depth 2. `RouteInfo.FallbackFrom` is set.
- [ ] Breaker opens at the configured ratio and ignores 4xx/content-filter errors. Half-open probes behave correctly.
- [ ] The key picker prefers keys with headroom, honors the `retry-after` cooldown, and parses both upstreams' rate-limit headers.
- [ ] Slot wait budget differs by priority. The slot is released on `Close()` in every path (goleak plus a counter assert).
- [ ] Spend-guard thresholds at 80/100/120% change routing for free vs. paid. The guard rebuilds after a Redis flush.
- [ ] Estimator error stays within ±15% on the internal Bangla/English corpus for the reference models.
- [ ] Fuzz: SSE line parser and JSON chunk decoders (`go test -fuzz`), with no panics.
- [ ] Benchmark: Router overhead < 50 µs, and allocations per delta ≤ 2 on the stream path.

**Adding a model:** catalog rows only (`upstream`, `provider_model_id`, tier, prices). No code changes.

**Adding a new upstream** (not planned; for a future direct vendor):
1. `infra/<id>/` adapter implementing `Provider`, reusing `oaicompat` if the vendor is OpenAI-compatible.
2. `ProviderFactory` registration.
3. Header parser, if the provider exposes rate headers.
4. Fixtures and golden tests.
5. Config keys.
6. `providers` and `models` rows with `model_prices`, via admin.
7. Breaker and slot config.

**Zero changes outside `gateway/`.**

## Abuse hardening (from docs/specs/03-abuse-hardening.md)

- OpenRouter credit-balance guard (< 3 days of average spend → L2 for paid); HF monthly budget 100% → Bronze throttled to 50%; per-user anomaly hold (> 5× own 14-day median and > 3σ); test asserts zero Bronze requests reach OpenRouter. Canonical matrix row: 03 §3; bounds: 03 §7.

