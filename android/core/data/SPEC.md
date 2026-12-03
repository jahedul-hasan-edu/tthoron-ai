# :core:data — Implementation Spec
> Folder: `android/core/data/` · Parent: 02 §13–§15, 01 §6 · Screens: all (indirect) · Backlog: APP-104, APP-106, APP-110, APP-111 · Status: Draft v0.1

## 1. Purpose & scope
- **Owns:**
  - Implementations of every `:core:domain` repository and service: offline-first sync, outbox, ETag caching, `LensStore`, `LocalDataWiper`, `NetworkMonitor`.
  - **Stream orchestration.** It wraps `:core:network` `StreamingApi`, which is single-connection, with the reattach, resume, and process-death recovery policy from 02 §14.
- **Does NOT own:**
  - HTTP, SSE parsing, pinning, or problem+json mapping (`:core:network`).
  - Schema (`:core:database`).
  - Encryption (`:core:security`).
  - UI.

## 2. Package & file layout
```
ai.tthoron.core.data/
  di/              DataModule (@Binds repos), DispatchersModule, WipeModule (@IntoSet WipeHooks), WorkModule
  repository/      AuthRepositoryImpl, CatalogRepositoryImpl, ConfigRepositoryImpl, ConversationRepositoryImpl, MessageRepositoryImpl,
                   CompareRepositoryImpl, WalletRepositoryImpl, BillingRepositoryImpl, FileRepositoryImpl, ImageRepositoryImpl,
                   AgentRepositoryImpl, UsageRepositoryImpl, ProfileRepositoryImpl, SessionRepositoryImpl, SettingsRepositoryImpl, ReportRepositoryImpl
  stream/          StreamOrchestrator, ReattachPolicy, StreamBuffer, StreamRecovery (process-death)
  paging/          ConversationsRemoteMediator, MessagesRemoteMediator, LedgerRemoteMediator, ImagesRemoteMediator, FilesRemoteMediator
  sync/            OutboxWorker, CachePruneWorker, SnapshotRefresher (ETag), PushTokenSyncWorker
  lens/            LensStoreImpl
  system/          AndroidNetworkMonitor, LocalDataWiperImpl, DatabaseWipeHook, WorkWipeHook
  mapper/          Dto ↔ model, Entity ↔ model (one file per area; pure functions)
  upload/          PresignedUploader (OkHttp PUT with progress, sha256 streaming)
```

## 3. Public API
- Hilt `@Binds` for every interface in `:core:domain` §3.
- No other public types. Workers are registered through `HiltWorkerFactory` (configured in `:app`).

## 4. State model

### 4.1 Offline-first pattern (all list/detail repositories)
```kotlin
fun recent(limit: Int): Flow<List<ConversationSummary>> =
    dao.observeRecent(limit).map { it.map(::toModel) }
        .onStart { refresher.refreshIfStale(Scope.Conversations, maxAge = 60.seconds) }   // fire-and-forget in appScope
        .flowOn(io)
```
- Reads always come from Room. Network results are written to Room, and the UI observes them.
- A refresh failure never errors the flow. The error surfaces once through `ConfigRepository`/banner state, and the offline banner is derived from `NetworkMonitor`.
- `appScope` is a `@Singleton CoroutineScope(SupervisorJob() + io)` provided here. Refreshes outlive ViewModels but are deduplicated per scope with a `Mutex` map (single-flight).

### 4.2 ETag snapshots (catalog, plans, products, config, tools)
- `GET` sends `If-None-Match: snapshot.etag`.
  - `304` → touch `fetchedAt` only.
  - `200` → upsert the JSON and ETag in one transaction.
- **Staleness:**
  - models, plans, products, tools: 1 h, refreshed on app start.
  - config: on start, every 15 min while foregrounded, and immediately after any `426`, `503 maintenance`, or `plan.*` error.
  - wallet: 30 s, and immediately after `usage`/`done` events and payment results.
- `ConfigRepository.config` is a `StateFlow` seeded with `ClientConfig.Default` and then the cached snapshot, so it never blocks startup.

### 4.3 `MessageRepositoryImpl.send` (outbox + stream)
1. In one Room transaction:
   - Insert a user `MessageEntity(localId, status = Pending, pathOrder = next)`.
   - Insert an `OutboxEntity(kind = send, idempotencyKey = localId, payload)`.
   - Update the conversation preview and `lastMessageAt`.
   - If `conversationId == null`: insert a local conversation `id = "local:<localId>"`. It is replaced by the server ID on `Meta`.
2. **If offline:** stop after step 1 and emit `Error(Network, retryable = true)` with `id = -1`. The UI shows the clock glyph. `OutboxWorker` is enqueued.
3. **If online:**
   - `outbox.mark(inflight)`.
   - Call `orchestrator.run(StreamCall.Send(body, key = localId))` (§4.4) and collect it.
   - On `Meta`:
     - bind server IDs (`bindServerId`, conversation re-key)
     - insert an assistant `MessageEntity(status = Streaming, generationId)`
     - upsert `ActiveStreamEntity`
     - delete the outbox row (the server has accepted)
   - On `Delta`, append to `StreamBuffer[generationId]` (in memory) and re-emit to the caller. **`Delta(replace = true)` replaces the buffer** with the event's full text (server gap recovery, 01 §6.3) instead of appending.
   - **Checkpoint** every 2 s: `messageDao.checkpoint(id, buffer.text, lastEventId)` and `activeStreamDao.upsert`.
   - On `Usage`/`Done`, in one transaction: final text, parts, tokens, credits, status; delete `ActiveStreamEntity`; then trigger a wallet refresh.
4. **Errors before `Meta`:**
   - Retryable ones (network, timeout, 503) retry the **same POST with the same key**, ×3 (backoff policy).
   - Non-retryable ones (`InsufficientCredits`, `ModerationBlocked`, `Validation`, `PlanModelNotAllowed`, `RateLimited`) mark the user message `Failed`/`Blocked` with `errorCode` and delete the outbox row. Manual `retryPending` re-inserts the row with the same key.
5. `regenerate`, `weave`, and `resume` reuse the same pipeline with their own `StreamCall` variant. Weave keeps one `StreamBuffer` per `lane`.

### 4.4 `StreamOrchestrator` (owns reattach, 02 §14)
```kotlin
class StreamOrchestrator(api: StreamingApi, net: NetworkMonitor, policy: ReattachPolicy = ReattachPolicy()) {
  fun run(call: StreamCall): Flow<StreamEvent>   // cold; one instance per generation
}
data class ReattachPolicy(val backoff: ExponentialBackoff = ExponentialBackoff(500.milliseconds, 8.seconds, 2.0, 0.2, maxAttempts = 6))
```
- `StreamingApi` is single-connection. It emits `Error(Network | Timeout)` (watchdog 45 s) and `Reconnect`, then completes.
- **Orchestrator loop:**
  - Track `lastEventId = max(id)` over server events (`id ≥ 0`).
  - On `Reconnect`, `Error(Network)`, `Error(Timeout)`, or a flow completing without `Done` **after** `Meta`:
    - call `api.reattach(generationId, lastEventId)`
    - use `retryWithBackoff(policy.backoff, wake = net.onReconnect)`: 0.5 → 1 → 2 → 4 → 8 → 8 s, and an instant retry when the network returns
    - attempts reset to 0 after any successful event
  - Duplicate IDs (`id ≤ lastEventId`) are dropped. This makes replay idempotent.
  - When retries are exhausted: emit `Error(Network, retryable = true)` and leave the message `Interrupted`. The UI shows the "Resume" chip, which calls `ResumeStreamUseCase`.
  - The `Reconnect` event resets backoff to 0 (server drain, 01 §7.8). It is not counted as a failure.
- **Cancellation:**
  - Collector cancellation (the user leaves the screen) **does not** cancel the server generation. Only `cancel(generationId)` does (01 §2.3).
  - The orchestrator stops its connection. `ActiveStreamEntity` remains, so the thread reattaches when reopened.

### 4.5 Process-death recovery (`StreamRecovery`)
- On app start (after auth) and on opening a thread, iterate `activeStreamDao.all()`:
  - Load the message checkpoint (text, `lastEventId`) into `StreamBuffer`.
  - `GET /generations/{id}`:
    - `running` → `orchestrator.run(StreamCall.Reattach(id, lastEventId))` in `appScope` when the thread is visible. Otherwise leave it.
    - `complete`/`cancelled`/`failed` → fetch the final message (`GET …/messages` page 1) and replace the path. Delete the stream row.
    - `404` → mark the message `Interrupted` and delete the row.
- Any `ActiveStreamEntity` older than 15 min (the hold TTL, 00 §6.3) is resolved by a single GET and never reattached.

### 4.6 `OutboxWorker` (WorkManager)
- Unique work `outbox-drain` with `NetworkType.CONNECTED`, expedited (`OutOfQuotaPolicy.RUN_AS_NON_EXPEDITED_WORK_REQUEST`), and exponential backoff of 10 s.
- Drains `outbox.pending()` FIFO per conversation:
  - For `send`, POST and **collect until `Meta` only**. Persist the generation via §4.3 step 3, then close. The generation finishes server-side, and the UI reattaches later.
  - Max 3 attempts per row. After that the row is `failed` and the UI shows retry.
- Runs only while signed in. It is cancelled by `WorkWipeHook`.

### 4.7 `LensStoreImpl`
- `MutableStateFlow` per key, held in a `ConcurrentHashMap`.
- **Initial value:**
  - Conversation key: `ConversationEntity.modelId` + mode.
  - `"new"`: `ResolveDefaultLensUseCase(mode)`.
- `set()` updates the flow, persists `settings.lastModelId`, and for existing conversations writes `conversations.modelId` (local only; the server learns it on the next send).

### 4.8 Other repositories (notable rules)

| Repository | Rules |
|---|---|
| `AuthRepositoryImpl` | `authState`: `Unknown` until `TokenStore` is read. `SignedIn` once a refresh token exists and the profile is cached; `Limited` when the profile reports `limitedMode`. Integrity token via `IntegrityTokenProvider(action, requestHash = IntegrityHash.of(action, installId, canonical fields))` for OtpSend, SignIn, SessionRefresh, FreeCredit, PaymentIntent (the backend `RequestHash` algorithm; see `:core:security` §6.2). `requestStepUp`/`verifyStepUp` call `/v1/auth/step-up/{send,verify}`; the step-up token is held in memory (≤ 5 min) and attached as `X-Step-Up-Token` to the next sensitive call (`DELETE /v1/me`). `AuthReuse` from any call triggers `LocalDataWiper.wipeAll()` and `SignedOut`. |
| `MessageRepositoryImpl` (extras) | `activeGeneration(id)` observes `ActiveStreamEntity` for that conversation. `retryPending`/`discardPending` operate on the outbox row by `localId`. |
| `UndoableDeleterImpl` | `@Singleton` on `appScope`. `schedule(action, ids)` hides rows locally (`pendingDelete`/`pendingArchive` flags), waits `windowMs`, then commits per action (DELETE conversations/images/files/agents, PATCH archived). `undo()` before commit clears the flags and returns true. Commit failures restore the rows and surface through `committed`. |
| `ConversationRepositoryImpl` | `delete` goes through `UndoableDeleter` (5 s window). After the window, `restore` uses `PATCH /conversations/{id}` `{"deleted": false}` (server trash, 7 days). `setArchived` → `PATCH {"archived": …}`. `paged` = Pager + `ConversationsRemoteMediator`. `searchLocal` = FTS, merged with server `q=` results by ID. |
| `BillingRepositoryImpl` | `createIntent` uses a fresh UUIDv7 `Idempotency-Key`, persisted in memory per checkout session so retries reuse it. Never marks success locally. `pendingIntents()` observes cached intents in `Created/Pending/Review`. `invoicePdfUrl` returns a short-lived signed URL (never cached). `verifyPlayPurchase` posts `/billing/play/verify` with the purchase token as the idempotency key (D-01 only). |
| `AgentRepositoryImpl` (extras) | `createTestSession(id)` → `POST /v1/agents/{id}/preview`; the returned conversation is flagged `hidden` in Room so it never appears in Library. `setPinned` is local + `PATCH`. |
| `FileRepositoryImpl` | `upload`: compute size and sha256 by streaming from `ContentResolver` (IO), then `POST /files/uploads` → `PresignedUploader.put` (progress) → `POST /files/{id}/complete` → observe status by polling `GET /files/{id}` (1 s → 5 s backoff, ≤ 5 min) → `Ready`/`Failed`. Images are compressed (≤ 2048 px, JPEG q85) **before** upload when Data Saver is on. |
| `ImageRepositoryImpl` | `generate` posts with `localId` as the key, then follows progress through `StreamOrchestrator` on `StreamingApi.reattach(generationId, 0)` (`ImageProgress` events). `job(generationId)` re-attaches the same way. `conversationImages(id)` observes Room. `freshUrl(imageId, variant)` re-signs when `urlExpiresAt - now < 60 s` (single GET). |
| `WalletRepositoryImpl` | Snapshot + `LedgerRemoteMediator`. Exposes `lowCredit` from the server. |
| `UsageRepositoryImpl` | `summary(range)`: calls `/usage/summary?group_by=day` and `?group_by=model` in parallel and merges them into one `UsageSummary` (byDay, byModel, topThreads, totals). Snapshot per range with 5 min staleness. `stale` = either response stale (degraded L3). |
| `SessionRepositoryImpl` | Network-only (no cache). Revoking the current session runs `SignOutUseCase`. |

### 4.9 `LocalDataWiperImpl`
`wipeAll()` runs every `WipeHook` (`Set<WipeHook>`, multibound) **sequentially and in this order**:
1. `WorkWipeHook`: cancel all unique work.
2. `DatabaseWipeHook`: `clearAllTables()`.
3. `DataStoreWipeHook`.
4. Security keyset reset (`:core:security`).
5. Coil and memory caches (`:app`).
6. Notification cancel (`:core:notifications`).

Each hook's failure is logged and the rest still run.

## 5. UI composition
N/A.

## 6. Interactions & states
State semantics produced here, which features render:

| Situation | Message status | Event emitted |
|---|---|---|
| Queued offline | `Pending` | — |
| Interrupted after retries | `Interrupted` | `Error(Network, retryable = true)` |
| Blocked by moderation | `Blocked` | — |
| Insufficient credits | `Failed` with `errorCode = credits.insufficient` | — |

## 7. Data & dependencies
- `:core:network`: `TthoronApi`, `StreamingApi`, `apiCall`.
- `:core:database`: DAOs.
- `:core:datastore`: settings, device, `TokenStore`.
- `:core:security`: `IntegrityTokenProvider`, `TokenCipher`.
- `:core:analytics`: `stream_ttft_client_ms` and `stream_reattach{success}` measured here.
- `androidx.work`, `androidx.paging`.

## 8. Accessibility & localization
- `Accept-Language` comes from `SettingsRepository.language`, falling back to the system locale (01 §6.1). This makes server strings (maintenance text, restriction notices) arrive localized.

## 9. Performance
- **Streaming hot path:** network parse (IO) → orchestrator (IO) → `StreamBuffer.append` (`StringBuilder`, presized 4 KB) → re-emit. **No Room write per delta.** Checkpoints run every 2 s.
- The UI applies the `sampleFrames` throttle in features. Data emits every event.
- Mappers are allocation-light. Snapshot JSON is decoded once and cached in a `MutableStateFlow`.
- Desk cold start reads only Room (`recent`, `pinned`, wallet/profile snapshots) and must emit its first value in **< 50 ms** on a mid-range device.

## 10. Security & abuse
- **Idempotency keys** (`localId`) are persisted **before** the first network attempt. Process death or retries can never double-charge (02 §13).
- Integrity tokens are requested only on the APP-SEC-04 actions, never per message.
- The wipe runs on `AuthReuse`, sign-out, and deletion (APP-SEC-16).
- No prompt or output text is passed to logs or analytics (APP-SEC-18).

## 11. Analytics
| Event | Measured as |
|---|---|
| `stream_ttft_client_ms` | Time from send to the first `Delta` |
| `stream_reattach{success}` | One per reattach cycle |
| `message_send{mode, model_tier}` | Sent on outbox acceptance (`Meta`) |
| `checkout_*` | Emitted by ViewModels, not here |

## 12. Tests & acceptance checklist
- [ ] `StreamOrchestratorTest` with `FakeStreamingApi` scripts:
  - drop after event 3, then reattach with `Last-Event-ID = 3`
  - duplicate IDs dropped
  - 6 failures, then `Error(retryable)`
  - `net.onReconnect` short-circuits backoff
  - `Reconnect` resets attempts
  - collector cancel does **not** call `cancel()`
- [ ] `MessageRepositoryImplTest` (Room in-memory + MockWebServer SSE DSL):
  - offline send queues a `Pending` row and an outbox row
  - online send binds the server ID on `Meta`
  - checkpoint fires every 2 s (virtual time)
  - `Done` writes final text and usage atomically
  - 402 before `Meta` → `Failed` with no outbox row
- [ ] `StreamRecoveryTest`: running → reattach from checkpoint. Complete → path replaced. 404 → `Interrupted`. Older than 15 min → GET-only.
- [ ] `OutboxWorkerTest` (WorkManager test helpers): drains FIFO per conversation, reuses the idempotency key, stops at `Meta`.
- [ ] `SnapshotRefresherTest`: 304 touches only `fetchedAt`. 200 replaces JSON and ETag. Concurrent refreshes are single-flight.
- [ ] `ConversationRepositoryImplTest`: delete → undo within 5 s cancels the network delete.
- [ ] `LocalDataWiperImplTest`: hook order. A failing hook does not stop the others.
- [ ] Benchmark hook: first emission of the Desk flow is < 50 ms (`:benchmark` trace section `desk.firstEmission`).

## Device-only images (overrides earlier sections)

Adds `LocalImageStore`: compress (≤2048 px, q≈80, ≤1.5 MB), write to `filesDir/images/<conv>/<localRef>.webp`, index, `reattach_images` on send, and a generated-image download with sha256 verify and a WorkManager fallback. Registers a WipeHook.
