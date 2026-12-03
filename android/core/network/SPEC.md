# :core:network — Implementation Spec

> Folder: `android/core/network/` · Parent: 02 §13, §14, §17 (APP-SEC-03, 16) · API: 01 §6 · Backlog: APP-005, APP-106 · Status: Draft v0.1

## 1. Purpose & scope

**Owns:**
- The single `OkHttpClient` and its variants, TLS and pinning, and header interceptors.
- `AccessTokenHolder` and the single-flight refresh `Authenticator`.
- `apiCall` plus the problem+json → `AppError` mapping.
- The retry policy for idempotent calls.
- The generated REST client (`TthoronApi`).
- `StreamingApi` (SSE over okhttp-sse) with the heartbeat watchdog.
- `NetworkSignals` (global sign-out, update-required, and maintenance signals).

**Does NOT own:**
- **Reattach and backoff orchestration for streams.** That is owned by `:core:data` (`MessageRepository`). `StreamingApi` is **single-connection only**.
- Token persistence (`TokenStore` implementation is in `:core:datastore`).
- Integrity token creation (`:core:security`).
- Caching in Room.

**Dependencies:** `:core:common`, `:core:model`, `:core:security`, OkHttp, okhttp-sse, Retrofit, kotlinx.serialization, the Retrofit kotlinx converter.

## 2. Package & file layout

```
ai.tthoron.core.network/
  di/          NetworkModule.kt (Hilt: Json, OkHttpClient base/sse/refresh, Retrofit, TthoronApi, StreamingApi)
  client/      OkHttpFactory.kt, Pinning.kt (PinSet from BuildConfig), ClientInfoProvider.kt
  interceptor/ ClientHeadersInterceptor.kt, AuthInterceptor.kt, RetryInterceptor.kt, SseActivityTracker.kt (network interceptor)
  auth/        AccessTokenHolder.kt, TokenRefreshAuthenticator.kt, RefreshApi.kt (raw call, no authenticator)
  error/       ApiCall.kt (apiCall), ProblemJson.kt (DTO), ProblemMapper.kt, RetryAfter.kt
  sse/         StreamingApiImpl.kt, SseEventParser.kt, SseWireDtos.kt, HeartbeatWatchdog.kt
  signal/      NetworkSignals.kt
  api/         (GENERATED — do not edit) TthoronApi.kt, model/*.kt
res/xml/       network_security_config.xml
openapi-generator config: ../../build-logic/… task `:core:network:openApiGenerate`
```

## 3. Public API

```kotlin
// canonical (android/README §5)
class AccessTokenHolder @Inject constructor(...) {
    fun peek(): AccessToken?                                  // in-memory only; never persisted
    fun set(token: AccessToken)                               // after sign-in / refresh
    suspend fun refresh(failedToken: String?): RefreshResult  // single-flight (Mutex); skips if token already rotated
    fun clear()
}
suspend fun <T> apiCall(block: suspend () -> T): Outcome<T>
interface StreamingApi {
    fun sendMessage(conversationId: String, body: SendMessageBody, idempotencyKey: String): Flow<StreamEvent>
    fun regenerate(messageId: String, modelId: String?, idempotencyKey: String): Flow<StreamEvent>
    fun weave(body: CompareBody, idempotencyKey: String): Flow<StreamEvent>
    fun reattach(generationId: String, lastEventId: Long): Flow<StreamEvent>
}
// generated: interface TthoronApi (Retrofit, suspend funs) + DTOs in ai.tthoron.core.network.api(.model)

// additions
data class AccessToken(val value: String, val expiresAt: Instant)
sealed interface RefreshResult { data class Refreshed(val token: AccessToken) : RefreshResult
    data class SignedOut(val reason: SignOutReason) : RefreshResult; data object TransientFailure : RefreshResult }
interface ClientInfoProvider { val appVersion: String; suspend fun deviceId(): String; fun languageTag(): String }   // impl in :core:data
sealed interface NetworkSignal { data class SignedOut(val reason: SignOutReason) : NetworkSignal
    data object UpdateRequired : NetworkSignal; data object Maintenance : NetworkSignal; data object IntegrityLimited : NetworkSignal }
interface NetworkSignals { val events: SharedFlow<NetworkSignal> }   // :core:data wipes on SignedOut; :app routes Update/Maintenance
object ProblemMapper { fun from(status: Int, problem: ProblemJson?, retryAfterSec: Int?): AppError; fun fromCode(code: String, meta: JsonObject?): AppError }
@Qualifier annotation class SseClient; @Qualifier annotation class RefreshClient
```

- `SendMessageBody` and `CompareBody` are the generated DTOs for the request bodies of `POST /conversations/{id}/messages` and `POST /compare`.
- `regenerate` posts `{model_id}` to `/messages/{id}/regenerate`.

## 4. State model

### 4.1 OkHttp clients (one connection pool, three variants via `newBuilder()`)

| Setting | `base` (REST) | `@SseClient` | `@RefreshClient` |
|---|---|---|---|
| Protocols | HTTP/2, HTTP/1.1 | same | same |
| connect / read / write / call | 10 s / 30 s / 30 s / 60 s | 10 s / **0** / 30 s / **0** | 10 s / 15 s / 15 s / 20 s |
| Interceptors (app) | ClientHeaders → Auth → Retry → (debug) Logging | ClientHeaders → Auth | ClientHeaders |
| Network interceptors | — | `SseActivityTracker` | — |
| Authenticator | `TokenRefreshAuthenticator` | same | **none** (prevents recursion) |
| `retryOnConnectionFailure` | true | **false** (data layer reattaches) | false |
| Cache | 10 MB `Cache` (ETag for `/models`, `/plans`, `/products`, `/config`) | none | none |
| `CertificatePinner` | ✓ | ✓ | ✓ |

- `ConnectionPool(5, 5, MINUTES)`.
- `Dispatcher.maxRequestsPerHost = 10`.
- Base URL comes from `BuildConfig.API_BASE_URL` per flavor.
- Debug logging: `HttpLoggingInterceptor(HEADERS)` with `redactHeader("Authorization")` and `redactHeader("X-Integrity-Token")`. **Never** in release.

### 4.2 JSON

```kotlin
Json { ignoreUnknownKeys = true; explicitNulls = false; coerceInputValues = true; encodeDefaults = true; isLenient = false }
```

### 4.3 Headers (`ClientHeadersInterceptor`)

| Header | Value |
|--------|-------|
| `X-App-Version` | `appVersion` |
| `X-Device-Id` | `deviceId()` (app-scoped UUIDv7 from `:core:datastore`) |
| `Accept-Language` | `languageTag()`: `bn-BD` / `en` |
| `X-Request-Id` | UUIDv7 per call |
| `Idempotency-Key` | Not set here. Callers set it explicitly (generated param or `StreamingApi` argument). Required on money and generation POSTs (01 §6.1). |
| `X-Integrity-Token` | Not set here. Passed per call by `:core:data` on designated operations (see `:core:security`). |

## 5. UI composition

N/A.

## 6. Interactions & states

### 6.1 Auth flow
1. **`AuthInterceptor`:**
   - Adds `Authorization: Bearer <peek()>`.
   - If `expiresAt - now < 60 s`, it calls `refresh(null)` proactively, blocking on the OkHttp thread through `runBlocking`. This is allowed off the main thread.
   - Auth endpoints (`/auth/*`) are skipped.
2. **`TokenRefreshAuthenticator.authenticate(route, response)`:**
   - Gives up (`null`) after 2 attempts (`priorResponse` count).
   - Peeks the body (`peekBody(4096)`) and parses the problem code. **`auth.reuse_detected` triggers an immediate `SignedOut`** with no refresh attempt.
   - If the request's bearer ≠ `peek()`, it retries with the current token (another call already refreshed it).
   - Otherwise it calls `runBlocking { holder.refresh(failedToken) }`. `Refreshed` retries with the new bearer. `SignedOut` and `TransientFailure` return `null`.
3. **`AccessTokenHolder.refresh`:**
   - Runs under a `Mutex`. If `peek().value != failedToken`, it returns the current token without a network call (single flight).
   - Otherwise it reads `TokenStore.refreshToken()`, calls `POST /auth/refresh` on `@RefreshClient`, saves the new refresh token, and sets the access token.
   - **401/`auth.invalid`/`auth.reuse_detected`:** `TokenStore.clear()`, `clear()`, emit `NetworkSignal.SignedOut`, return `SignedOut`.
   - **IOException or 5xx:** `TransientFailure`. The user stays signed in.
   - **Integrity on refresh:** the request includes `X-Integrity-Token` at most **once per 24 h** (the timestamp is kept in memory and in `TokenStore` metadata), matching the backend's 24 h verdict cache. The action is `IntegrityAction` SessionRefresh.

### 6.2 Error mapping (`apiCall`, `ProblemMapper`, 01 §6.4)

```kotlin
suspend fun <T> apiCall(block: suspend () -> T): Outcome<T> = try { Outcome.Ok(block()) }
  catch (e: CancellationException) { throw e }
  catch (e: HttpException) { Outcome.Err(ProblemMapper.from(e.code(), e.response()?.errorBody()?.parseProblem(), e.response()?.headers()?.retryAfter())) }
  catch (e: SocketTimeoutException) { Outcome.Err(AppError.Timeout) }
  catch (e: IOException) { Outcome.Err(AppError.Network) }
  catch (e: SerializationException) { Outcome.Err(AppError.Unknown("client.decode", null)) }
```

| `code` (problem+json) | HTTP | → `AppError` | Side signal |
|---|---|---|---|
| `validation.failed` | 400 | `Validation(fields from meta.errors)` | — |
| `auth.invalid`, `auth.expired` | 401 | `AuthExpired` | (the authenticator already tried) |
| `auth.reuse_detected` | 401 | `AuthReuse` | `SignedOut(Reuse)` |
| `auth.otp_invalid` / `auth.otp_locked` | 400 / 429 | `Otp(locked = false/true, retryAfterSec)` | — |
| `integrity.failed` | 403 | `IntegrityFailed` | `IntegrityLimited` |
| `plan.model_not_allowed` / `plan.limit_exceeded` | 403 | `PlanModelNotAllowed(meta.required_plan)` / `PlanLimit(meta.limit)` | — |
| `credits.insufficient` | 402 | `InsufficientCredits(Credits(required_mc), Credits(available_mc))` | — |
| `not_found` | 404 | `NotFound` | — |
| `conflict.idempotency` / `conflict.state` | 409 | `Conflict(kind)` | — |
| `moderation.blocked` | 422 | `ModerationBlocked(meta.category)` | — |
| `rate_limited` / `concurrency_limited` | 429 | `RateLimited(Retry-After ?: 5, concurrency)` | — |
| `app.update_required` | 426 | `UpdateRequired` | `UpdateRequired` |
| `provider.unavailable` / `provider.timeout` / `overloaded` | 503 | `ProviderUnavailable(retryable = true)` | — |
| `maintenance` | 503 | `Maintenance` | `Maintenance` |
| anything else / non-JSON body | any | `Unknown(code ?: "http.$status", title)` | — |

### 6.3 Retry policy (`RetryInterceptor`, base client only)

- **Eligible:** `GET`/`HEAD`, or any request carrying `Idempotency-Key`.
- **Retry on:** `IOException` before the response, 408, 429, 502, 503, 504.
- **Never retry:** other 4xx, or streaming calls.
- At most **2 retries**. Backoff is `min(2^n × 400 ms, 4 s) ± 30%` jitter. `Retry-After` is honored when it is ≤ 10 s; above that, the call fails fast with the mapped error.
- Cancellation stops retries immediately.

### 6.4 Streaming (`StreamingApiImpl`)

1. Build the request as `POST` (or `GET` for reattach) with a JSON body (a repeatable `RequestBody` from bytes), `Accept: text/event-stream`, `Idempotency-Key`, and for `reattach`, `Last-Event-ID: <lastEventId>`.
2. `callbackFlow` + `EventSources.createFactory(sseClient).newEventSource(request, listener)`.
3. **`onOpen`:** verify `Content-Type` starts with `text/event-stream`; otherwise fail as `Unknown("sse.content_type")`.
4. **`onEvent(id, type, data)`:** `SseEventParser.parse(id, type, data)` runs on the OkHttp reader thread (off main) and produces a `StreamEvent`. Delivery uses `channel.trySendBlocking(event)`, so a slow collector applies **backpressure to the socket**. Deltas are never dropped.
5. **`onFailure(t, response)`:**
   - If there is a response with a problem+json body (pre-stream 4xx/5xx, e.g. 402), emit `StreamEvent.Error(ProblemMapper…, retryable)` and close.
   - Otherwise emit `Error(AppError.Network, retryable = true)` and close.
6. **`Done`** closes the channel after emitting. **`Reconnect`** (server drain) is emitted, then the channel closes.
   - **Single connection only.** `StreamingApi` never retries or reattaches by itself. Every loss ends with exactly one terminal emission (`Error(Network | Timeout, retryable = true)` or `Reconnect`) and then completes. Reattach and backoff are owned by `:core:data` (02 §14).
7. **`awaitClose { eventSource.cancel() }`.** Cancelling the collector cancels the HTTP call. The server keeps generating (by design).
8. **401 on open:** the shared Authenticator refreshes and replays (the body is repeatable and the idempotency key is unchanged).

**Heartbeat watchdog:** `SseActivityTracker` (a network interceptor) wraps `text/event-stream` bodies in a `ForwardingSource` that stamps `lastByteAt` on every read. This covers `: hb` comments, which okhttp-sse does not surface. `HeartbeatWatchdog` checks every 5 s. After **45 s with no bytes** it emits `Error(AppError.Timeout, retryable = true)`, cancels the source, and closes.

**Parser (01 §6.3).** Every event carries `id` (the SSE id; **`-1` for client-synthesized events** such as network loss or the watchdog) and `lane` (default 0):

| SSE `event` | Wire fields | → `StreamEvent` |
|---|---|---|
| `meta` | generation_id, message_id, model_id, hold_mc, fallback_from?, parent_id?, lane? | `Meta(generationId, messageId, ModelId, Credits(hold_mc), fallbackFrom?, parentId?)` |
| `delta` | t, replace? | `Delta(text, replace = replace ?: false)` |
| `reasoning` | state, elapsed_ms | `Reasoning(state, elapsedMs)` |
| `tool` | call_id, name, state, summary? | `Tool(callId, name, ToolState, summary)` |
| `citation` | n, file_id, page?, snippet | `Citation(n, fileId, page, snippet)` |
| `image` | image_id, progress | `ImageProgress(imageId, progress)` |
| `usage` | in, out, credits_mc | `Usage(inTokens, outTokens, Credits(credits_mc))` |
| `error` | code, retryable, …meta | `Error(ProblemMapper.fromCode(code, meta), retryable)` |
| `done` | status | `Done(DoneStatus)` |
| `reconnect` | — | `Reconnect` |
| unknown | — | ignored (forward compatible), counted in debug |

## 7. Data & dependencies

- **Consumes:**
  - `TokenStore` (interface declared in `:core:security`, implemented in `:core:datastore`).
  - `IntegrityTokenProvider` (`:core:security`), for refresh only.
  - `ClientInfoProvider` (implemented in `:core:data`).
  - `Clock`.
- **Endpoints:** all of 01 §6.2 through generated `TthoronApi`. SSE endpoints go through `StreamingApi`: `POST /conversations/{id}/messages`, `POST /messages/{id}/regenerate`, `POST /compare`, `GET /generations/{id}/stream`.
- **Generated client:**
  - openapi-generator `kotlin`, `library = jvm-retrofit2`, `serializationLibrary = kotlinx_serialization`, `useCoroutines = true`, `packageName = ai.tthoron.core.network.api`, `modelPackage = …api.model`.
  - The OpenAPI normalizer rule `SET_TAGS_FOR_ALL_OPERATIONS=Tthoron` produces a **single `TthoronApi`** interface.
  - Generated sources are excluded from lint and detekt. Regeneration runs in CI, and drift fails the build (`api/SPEC.md`).

## 8. Accessibility & localization

`Accept-Language` always reflects the per-app locale, so server-side strings (blocked reasons, invoice text) come back localized.

## 9. Performance

- One connection pool and HTTP/2 multiplexing. REST and SSE share a TCP connection per host.
- Gzip responses are handled transparently. Requests are not gzipped (bodies are small).
- SSE parsing happens on the reader thread. JSON per event decodes with pre-built serializers (no reflection). A pooled `StringBuilder` is not needed because okhttp-sse delivers each data string whole.
- **Budget:** event receipt → `Flow` emission ≤ 2 ms p95. Total ≤ 50 ms to render including UI sampling (02 §16.1).
- Cold-start cost: the `OkHttpClient` is built lazily on the first network use, not during `Application.onCreate` (App Startup is not used for this).

## 10. Security & abuse

- **APP-SEC-03:**
  - `network_security_config.xml` sets `cleartextTrafficPermitted="false"`.
  - Release builds trust **system CAs only**. Debug builds add `<debug-overrides>` with user CAs.
- **Pinning:** `CertificatePinner` for `API_HOST` with **≥ 2 SPKI pins**: `sha256/<current intermediate CA SPKI>` and `sha256/<backup key, not yet issued>`. Pins live in `BuildConfig.PINS` per flavor.
  - A build-time guard fails `release` builds if `PIN_SET_REVIEW_DATE` is < 90 days away.
  - At runtime, a pin failure produces `AppError.Network` plus a non-fatal log of the hostname only.
- **Pin rotation runbook:**
  1. Generate the backup key or CSR ≥ 120 days ahead.
  2. Ship an app version pinning {current, backup} ≥ 60 days before rotation.
  3. Monitor version adoption ≥ 95% via `/config` `min_supported_version`.
  4. Rotate the server certificate to the backup.
  5. Ship {backup, next-backup}.
  6. Raise `min_supported_version` to force stragglers.
- **APP-SEC-16:** `auth.reuse_detected` triggers `SignedOut`, which `:core:data` uses to wipe Room, DataStore, caches, and the Tink keyset immediately.
- The access token is never written to disk, logs, or crash reports. The refresh token only passes through `TokenStore`.
- No secrets in `BuildConfig` apart from public pins and URLs.

## 11. Analytics

N/A directly. `:core:data` emits `stream_ttft_client_ms` and `stream_reattach` using timings from `StreamEvent.Meta` and the first `Delta`.

## 12. Tests & acceptance checklist

- [ ] **Single-flight refresh:** 20 parallel calls receive 401 and exactly **1** `/auth/refresh` request is made (MockWebServer). All 20 then succeed.
- [ ] `auth.reuse_detected` → no refresh attempt, `NetworkSignal.SignedOut(Reuse)` emitted, `TokenStore.clear()` called.
- [ ] Refresh on IOException → `TransientFailure`, the user is not signed out, and the original call fails with `Network`.
- [ ] Every row of §6.2 is mapped correctly (parameterized test with recorded problem+json bodies). `Retry-After` is parsed as both seconds and HTTP-date.
- [ ] `RetryInterceptor` retries a GET on 503 twice, does not retry a POST without `Idempotency-Key`, and does retry a POST with a key.
- [ ] SSE scripted streams (`:core:testing` `SseScripts`): normal, fragmented chunks, malformed JSON (dropped and counted), unknown event, `lane` multiplex, pre-stream 402, mid-stream TCP reset, `done`, `reconnect`.
- [ ] The watchdog fires at 45 s ± 5 s with no bytes (emitting `Error(Timeout)` with `id = -1`) and **does not** fire when only `: hb` comments arrive every 15 s.
- [ ] A dropped connection produces exactly one terminal event and completes the flow. No second request is made by `StreamingApi`.
- [ ] `delta` with `"replace": true` parses to `Delta(replace = true)`. `meta.parent_id` parses to `Meta.parentId`.
- [ ] Backpressure: a collector sleeping 50 ms per event receives every delta in order. No loss.
- [ ] Cancelling the collector cancels the OkHttp call within 100 ms.
- [ ] Pinning test with a mismatched certificate (MockWebServer + HeldCertificate) fails with `AppError.Network`.
- [ ] Release `network_security_config` rejects cleartext and user CAs (instrumented test).
- [ ] Regenerating from `api/openapi.yaml` yields no diff in CI. `TthoronApi` is the single generated interface.

## Device-only images (overrides earlier sections)

Multipart send for messages with image parts. `GET /images/{id}/content?token=` uses a streaming download straight to file.
