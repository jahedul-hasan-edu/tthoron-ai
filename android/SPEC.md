# Android — Implementation Specs (Kotlin · Jetpack Compose)

> Status: **Draft v0.1** · 2026-11-25 · Parent spec: [`docs/specs/02-mobile-app-spec.md`](../docs/specs/02-mobile-app-spec.md) · API: [`docs/specs/01-backend-spec.md` §6](../docs/specs/01-backend-spec.md#6-api-contract) and [`api/`](../api/SPEC.md)

## 0. Getting started (first UI slice)

What exists now: build-logic convention plugins, `:app`, `:core:{model, domain, data, datastore, navigation, designsystem, ui}`, `:feature:{desk, thread, settings}`. The look follows [`docs/specs/04-mobile-ui-spec.md`](../docs/specs/04-mobile-ui-spec.md). Chat runs on `FakeChatRepository` (simulated streaming) until `:core:network` exists.

1. Install Android Studio (bundles JDK 17+, Android SDK 36, Gradle).
2. *File → Open* the `android/` folder. Studio downloads Gradle 9.1.0 from `gradle/wrapper/gradle-wrapper.properties`. To add the wrapper jar/scripts, run `gradle wrapper` once or let Studio create them.
3. Run the `app` configuration on an emulator or device (API 26+).

Tests: `./gradlew :core:ui:testDebugUnitTest`.

Known gaps versus the module specs: Inter / Noto Sans Bengali / JetBrains Mono and Material Symbols are not bundled yet (system fonts and Material Icons are used). There are no flavors, no Proto DataStore and no Bangla strings, and editing a message doesn't create a branch.

## 1. How these specs work

- `docs/specs/02-*` covers the **what and why**: design language, UX principles, budgets.
- Each Gradle module below has a `SPEC.md` that covers **how**: packages, classes, state, tests, and acceptance criteria.
- **Wireframes**, once they arrive, override **layout only**. Tokens, patterns, states, accessibility, performance, and security still come from the specs.
- **Conflicts:** `docs/specs` wins. Fix both documents in the same PR.

## 2. Spec index

| Module (folder) | Covers | Parent § | Backlog |
|-----------------|--------|----------|---------|
| [`app/`](app/SPEC.md) | Application, MainActivity, NavHost, DI root, manifest, startup, App Links | 02 §5, §12 | APP-001 |
| [`build-logic/`](build-logic/SPEC.md) | Convention plugins, version catalog, flavors, lint/detekt rules (custom rules in the `:lint-rules` module), CI, release | 02 §12.1, §23 | APP-001, APP-002 |
| [`benchmark/`](benchmark/SPEC.md) | Macrobenchmark, Baseline/Startup Profiles, perf gates | 02 §16, §22 | APP-007, APP-122 |
| [`core/common/`](core/common/SPEC.md) | Dispatchers, `Clock`, `UuidV7`, logging facade | 02 §12.2 | APP-001 |
| [`core/model/`](core/model/SPEC.md) | Pure Kotlin domain types (**authoritative field names**), `Outcome`, `StreamEvent`, `AppError` | 02 §12 | APP-001 |
| [`core/domain/`](core/domain/SPEC.md) | Repository interfaces, use-cases (cost estimator, send message, …) | 02 §12 | APP-001 |
| [`core/data/`](core/data/SPEC.md) | Repository implementations, offline-first, outbox, sync, LensStore | 02 §15 | APP-104, APP-106 |
| [`core/network/`](core/network/SPEC.md) | OkHttp, pinning, auth/refresh, generated client, SSE client, error mapping | 02 §13, §14 | APP-005, APP-106 |
| [`core/database/`](core/database/SPEC.md) | Room schema, DAOs, migrations, Paging | 02 §15 | APP-006 |
| [`core/datastore/`](core/datastore/SPEC.md) | Proto DataStore (settings), Tink-encrypted token store | 02 §15, §17 | APP-006 |
| [`core/security/`](core/security/SPEC.md) | Tink/Keystore, `TokenStore` interface, Play Integrity, app-lock controller (lock UI is in `:app`), recents privacy, Google credential | 02 §17 | APP-102, APP-116 |
| [`core/designsystem/`](core/designsystem/SPEC.md) | Kantha tokens, theme, fonts, icons, motion, all `K*` components (primitives only), `exportTokens` task → `kantha-tokens.json` | 02 §3, §8 | APP-003, APP-004 |
| [`core/ui/`](core/ui/SPEC.md) | MVI base, markdown renderer, code highlighter, charts, shared sheets, doc UI (`DocChip`, `DocSummaryCard`), `SecureScreen`/`obscuredTouchGuard`, model→primitive mappers, error UX mapping | 02 §9, §12.2, §16.3 | APP-104, APP-114 |
| [`core/navigation/`](core/navigation/SPEC.md) | Route contracts, `AppNavigator`, deep links | 02 §5 | APP-001 |
| [`core/billing/`](core/billing/SPEC.md) | Custom Tabs payment launcher, Play Billing adapter | 02 §19 | APP-111, APP-112 |
| [`core/notifications/`](core/notifications/SPEC.md) | FCM service, channels, in-context permission, deep-link routing | 02 §20 | APP-205 |
| [`core/analytics/`](core/analytics/SPEC.md) | Event taxonomy, consent gate, batching, crash reporting scrubbing | 02 §21 | APP-117 |
| [`core/testing/`](core/testing/SPEC.md) | Fakes, rules, Roborazzi config, MockWebServer SSE scripts, 60-30-10 coverage tool (`android/tools/color-coverage/`) | 02 §22 | APP-002 |
| [`feature/onboarding/`](feature/onboarding/SPEC.md) | APP-SCR-01, 02 | 02 §7 | APP-101 |
| [`feature/auth/`](feature/auth/SPEC.md) | APP-SCR-03, 04, 05 | 02 §7 | APP-101, APP-102 |
| [`feature/desk/`](feature/desk/SPEC.md) | APP-SCR-06, 29 | 02 §6, §7 | APP-103 |
| [`feature/thread/`](feature/thread/SPEC.md) | APP-SCR-07, 09 · `ThreadRoute` for Chat/Write/Code/Docs/Agent modes · Composer Dock, Stitch Stream, Knots, Cost Halo, Docs Q&A | 02 §6, §7, §14 | APP-104–APP-109 |
| [`feature/lens/`](feature/lens/SPEC.md) | APP-SCR-08 · Model Lens sheet, Tune | 02 §6 | APP-105 |
| [`feature/weave/`](feature/weave/SPEC.md) | APP-SCR-10 | 02 §6 | APP-204 |
| [`feature/image/`](feature/image/SPEC.md) | APP-SCR-11, 12 · `ImageStudioRoute`, `ImageViewerRoute` | 02 §7 | APP-201 |
| [`feature/docs/`](feature/docs/SPEC.md) | APP-SCR-13 · `DocsRoute` (document manager) + `DocPreviewRoute` (page preview) | 02 §7 | APP-202 |
| [`feature/library/`](feature/library/SPEC.md) | APP-SCR-14 | 02 §7 | APP-110, APP-206 |
| [`feature/agents/`](feature/agents/SPEC.md) | APP-SCR-15, 16, 17 | 02 §7 | APP-203 |
| [`feature/wallet/`](feature/wallet/SPEC.md) | APP-SCR-19, 21, 22 + invoices | 02 §7, §19 | APP-111, APP-207 |
| [`feature/plans/`](feature/plans/SPEC.md) | APP-SCR-20 | 02 §7, §19 | APP-111 |
| [`feature/usage/`](feature/usage/SPEC.md) | APP-SCR-18 (You hub), 23 | 02 §7 | APP-113 |
| [`feature/settings/`](feature/settings/SPEC.md) | APP-SCR-24, 25, 26, 30 (renders `SystemRoute`) | 02 §7, §17 | APP-115–APP-119 |
| [`feature/workspace/`](feature/workspace/SPEC.md) | APP-SCR-27 (Phase 3) · `WorkspaceRoute`, `InviteRoute` | 02 §7 | APP-301 |

Supporting (owned by the specs above, no own SPEC): `lint-rules/` (custom Android Lint rules, see build-logic), `tools/color-coverage/` (60-30-10 checker, see core/testing), designsystem `exportTokens` Gradle task.

## 3. Namespaces and conventions

- `applicationId`: `ai.tthoron.app`, with `.dev` and `.staging` suffixes per flavor. Base package `ai.tthoron`. Both are placeholders until the brand is final (D-07).
- **Module namespace:** `ai.tthoron.<core|feature>.<name>`, e.g. `ai.tthoron.feature.thread`.
- **Feature package layout:**

  ```
  ai.tthoron.feature.<name>/
    navigation/  <Name>Navigation.kt   # fun NavGraphBuilder.<name>Screen(navigator: AppNavigator)
    ui/          <Name>Screen.kt (stateful), <Name>Content.kt (stateless, previewable), components/
    <Name>ViewModel.kt, <Name>Contract.kt (UiState, Intent, Effect)
  ```

- Every screen has a stateless `…Content` composable that takes `UiState` + `(Intent) -> Unit`. Previews and Roborazzi tests target it.
- Strings live in `res/values/strings.xml` and `res/values-bn/strings.xml`. Lint fails on hard-coded UI text.

## 4. Dependency rules (enforced by a module-graph check in CI)

```
:app                → every :feature:* and :core:*
:feature:*          → :core:{common, model, domain, ui, designsystem, navigation, analytics}
   exceptions       : :feature:{wallet, plans} → :core:billing
                      :feature:auth → :core:security                   (GoogleCredentialLauncher)
                      :feature:settings → :core:security               (AppLockController.authenticate/configure)
                      :feature:settings → :core:notifications          (channel settings intent)
   NOT needed       : FLAG_SECURE / tapjacking helpers come from :core:ui (SecureScreen, obscuredTouchGuard)
:core:ui            → :core:{common, model, designsystem}
:core:designsystem  → (none besides Compose)                          (primitives only; no :core:model)
:core:security      → :core:{common, model}                           (no UI; declares TokenStore; lock UI lives in :app)
:core:data          → :core:{common, model, domain, network, database, datastore, security, analytics}
:core:network       → :core:{common, model, security}
:core:database      → :core:{common, model}
:core:datastore     → :core:{common, model, security}                 (implements TokenStore)
:core:domain        → :core:{common, model}          (pure Kotlin/JVM, no Android)
:core:model         → :core:common                    (pure Kotlin/JVM; owns Outcome, because Outcome.Err references AppError)
:core:common        → (none)                          (pure Kotlin/JVM)
```

**Features never depend on other features.** Cross-feature UI uses one of three mechanisms:
1. Navigation routes (`:core:navigation`).
2. Shared stateless UI in `:core:ui`: `ReportSheet`, `InsufficientCreditsSheet`, `UpgradeSheet`, `ConfirmCostChip`, `LinkConfirmSheet`, `DocChip`, `DocSummaryCard`, `CitationStitch`, `SecureScreen`, `Modifier.obscuredTouchGuard()`.
3. Shared state stores defined in `:core:domain` and implemented in `:core:data`, e.g. `LensStore`, `UndoableDeleter`.

**Mode routing.** `ThreadRoute` (`:feature:thread`) serves Chat, Write, Code, Docs, and Agent. Docs Q&A happens in the thread.
- Switching the Lens bar to **Image** replace-navigates to `ImageStudioRoute` (`:feature:image`), carrying the draft. Switching away from Image in the Studio replace-navigates back to `ThreadRoute`.
- `:feature:docs` owns `DocsRoute` (document manager; "Ask" → `ThreadRoute(mode = Docs)` with attachments) and `DocPreviewRoute(fileId, page)`. A citation tap in a thread opens `DocPreviewRoute`.

**Design system takes primitives only.** Features convert model types with the `:core:ui` mappers before calling `K*` components: `ModelInfo.toLensCard()`, `LensSelection.toLensBarState()`, `Wallet.toMeterSegments()`, `CostEstimate.toHalo()`, `Capability.toK()`. Every screen root is a `KScreen`. Navigation-dialog sheets (e.g. `LensRoute`) render with `KSheetSurface`.

## 5. Shared contracts (canonical; every module spec must use these names)

```kotlin
// ── :core:common ───────────────────────────────────────────────────────────
enum class AppDispatchers { IO, Default }
@Qualifier @Retention(AnnotationRetention.BINARY) annotation class Dispatcher(val value: AppDispatchers)
interface Clock { fun now(): Instant }   // kotlinx-datetime
object UuidV7 { fun new(): String }

// ── :core:model (selection; full field list is in core/model/SPEC.md and is AUTHORITATIVE) ──
sealed interface Outcome<out T> { data class Ok<T>(val value: T) : Outcome<T>; data class Err(val error: AppError) : Outcome<Nothing> } // ai.tthoron.core.model
@JvmInline value class Credits(val mc: Long)        // millicredits; display = mc / 1000.0
@JvmInline value class Money(val poisha: Long)      // ৳1 = 100
@JvmInline value class ModelId(val value: String)
@JvmInline value class ConversationId(val value: String)
enum class Mode { Chat, Write, Code, Image, Docs, Agent }
enum class Tier { Lite, Standard, Frontier }
data class ModelInfo(val id: ModelId, val name: String, val family: String, val tier: Tier, val modes: Set<Mode>,
                     val capabilities: Set<Capability>, val speed: Int, val quality: Int, val costLevel: Int,
                     val rates: ModelRates, val status: ModelStatus, val locked: Boolean)
data class LensSelection(val modelId: ModelId, val mode: Mode, val tune: Tune = Tune())
sealed interface StreamEvent { val id: Long; val lane: Int
    data class Meta(…generationId, messageId, modelId, hold: Credits, fallbackFrom: ModelId?, parentId: String? /* compare id */) : StreamEvent
    data class Delta(…text: String, replace: Boolean = false /* true → full text so far */) : StreamEvent
    data class Reasoning(…state: String, elapsedMs: Long) : StreamEvent
    data class Tool(…callId: String, name: String, state: ToolState, summary: String?) : StreamEvent
    data class Citation(…n: Int, fileId: String, page: Int?, snippet: String) : StreamEvent
    data class ImageProgress(…imageId: String, progress: Float) : StreamEvent
    data class Usage(…inTokens: Int, outTokens: Int, credits: Credits) : StreamEvent
    data class Error(…error: AppError, retryable: Boolean) : StreamEvent
    data class Done(…status: DoneStatus) : StreamEvent          // Complete | Cancelled | Interrupted
    data class Reconnect(…) : StreamEvent                        // server drain hint
}   // client-synthesized events use id = -1
enum class IntegrityAction(val wire: String) { SignIn("sign_in"), OtpSend("otp_send"), FreeCredit("free_credit"), PaymentIntent("payment_intent"), SessionRefresh("refresh") }
@Serializable enum class SystemScreen { ForceUpdate, Maintenance, Restricted, Limited }
sealed interface AuthState { Unknown; SignedOut; SignedIn(userId, workspaceId); Limited(userId, workspaceId) }
sealed interface AppError { val code: String     // mirrors 01 §6.4
    data object Network; data object Timeout; data class Validation(val fields: Map<String, String>)
    data object AuthExpired; data object AuthReuse; data class Otp(val locked: Boolean, val retryAfterSec: Int?)
    data object IntegrityFailed; data class PlanModelNotAllowed(val requiredPlan: String); data class PlanLimit(val limit: String)
    data class InsufficientCredits(val required: Credits, val available: Credits); data object NotFound
    data class Conflict(val kind: String); data class ModerationBlocked(val category: String?)
    data class RateLimited(val retryAfterSec: Int, val concurrency: Boolean); data object UpdateRequired
    data object Maintenance; data class ProviderUnavailable(val retryable: Boolean); data class Unknown(override val code: String, val message: String?)
}

// ── :core:domain (repository interfaces; Flow = observe from Room, suspend = command) ──
interface AuthRepository { val authState: StateFlow<AuthState>; suspend fun sendOtp(channel: OtpChannel, destination: String): Outcome<OtpChallenge>
    suspend fun verifyOtp(challengeId: String, code: String): Outcome<Unit>; suspend fun signInWithGoogle(idToken: String): Outcome<Unit>
    suspend fun signOut(everywhere: Boolean = false): Outcome<Unit> }
interface CatalogRepository { fun models(): Flow<List<ModelInfo>>; fun plans(): Flow<List<Plan>>; fun products(): Flow<List<Product>>; suspend fun refresh(): Outcome<Unit> }
interface ConfigRepository { val config: StateFlow<ClientConfig>; suspend fun refresh(): Outcome<Unit> }
interface ConversationRepository { fun recent(limit: Int): Flow<List<ConversationSummary>>; fun pinned(): Flow<List<ConversationSummary>>
    fun paged(query: ConversationQuery): Flow<PagingData<ConversationSummary>>; fun observe(id: ConversationId): Flow<Conversation?>
    suspend fun create(mode: Mode, modelId: ModelId, agentId: String? = null): Outcome<ConversationId>
    suspend fun rename(id: ConversationId, title: String): Outcome<Unit>; suspend fun setPinned(id: ConversationId, pinned: Boolean): Outcome<Unit>
    suspend fun delete(id: ConversationId): Outcome<Unit>; suspend fun restore(id: ConversationId): Outcome<Unit> }
interface MessageRepository { fun thread(id: ConversationId): Flow<PagingData<Message>>
    fun send(request: SendRequest): Flow<StreamEvent>             // outbox + idempotency key persisted first
    fun regenerate(messageId: String, modelId: ModelId?): Flow<StreamEvent>
    fun resume(generationId: String, lastEventId: Long): Flow<StreamEvent>
    suspend fun cancel(generationId: String): Outcome<Unit>; suspend fun switchBranch(id: ConversationId, headMessageId: String): Outcome<Unit>
    suspend fun feedback(messageId: String, rating: Int): Outcome<Unit> }
interface CompareRepository { fun weave(request: WeaveRequest): Flow<StreamEvent>; suspend fun keep(compareId: String, lane: Int): Outcome<ConversationId> }
interface LensStore { fun lens(key: String): StateFlow<LensSelection>; fun set(key: String, selection: LensSelection) } // key = conversationId or "new"
interface WalletRepository { fun wallet(): Flow<Wallet>; fun ledger(): Flow<PagingData<LedgerEntry>>; suspend fun refresh(): Outcome<Unit> }
interface BillingRepository { fun subscription(): Flow<Subscription?>; suspend fun createIntent(purpose: PaymentPurpose, refId: String, gateway: PaymentGateway): Outcome<PaymentIntent>
    suspend fun intent(id: String): Outcome<PaymentIntent>; suspend fun changePlan(planId: String): Outcome<Unit>; suspend fun cancel(): Outcome<Unit>
    suspend fun resume(): Outcome<Unit>; fun invoices(): Flow<PagingData<Invoice>> }
interface FileRepository { fun upload(ref: LocalFileRef, purpose: FilePurpose): Flow<UploadState>; fun observe(id: String): Flow<FileRef?>
    fun paged(): Flow<PagingData<FileRef>>; suspend fun delete(id: String): Outcome<Unit> }
interface ImageRepository { fun generate(request: ImageRequest): Flow<ImageJobState>; fun gallery(): Flow<PagingData<ImageAsset>>; suspend fun delete(id: String): Outcome<Unit> }
interface AgentRepository { fun list(scope: AgentScope): Flow<List<Agent>>; fun observe(id: String): Flow<Agent?>; fun tools(): Flow<List<AgentTool>>
    suspend fun save(draft: AgentDraft): Outcome<String>; suspend fun publish(id: String): Outcome<Unit>; suspend fun delete(id: String): Outcome<Unit> }
interface UsageRepository { fun summary(range: UsageRange): Flow<UsageSummary> }   // byDay + byModel + topThreads + totals in one value
interface ProfileRepository { fun me(): Flow<UserProfile?>; suspend fun update(patch: ProfilePatch): Outcome<Unit>
    suspend fun requestExport(): Outcome<Unit>; suspend fun deleteAccount(stepUpCode: String): Outcome<Unit> }
interface SessionRepository { fun sessions(): Flow<List<DeviceSession>>; suspend fun revoke(id: String): Outcome<Unit>; suspend fun revokeAll(): Outcome<Unit> }
interface SettingsRepository { val settings: Flow<UserSettings>; suspend fun update(transform: (UserSettings) -> UserSettings) }
interface ReportRepository { suspend fun report(target: ReportTarget, reason: ReportReason, note: String?): Outcome<Unit> }
interface CostEstimator { fun estimate(input: EstimateInput, model: ModelInfo, wallet: Wallet): CostEstimate } // local, pure
// Additive extensions (consolidated; full signatures in core/domain/SPEC.md §3):
//  AuthRepository.requestStepUp()/verifyStepUp()  → POST /v1/auth/step-up/{send,verify}; token sent as X-Step-Up-Token
//  MessageRepository.activeGeneration(id)/retryPending(localId)/discardPending(localId)
//  ConversationRepository.setArchived(id, archived)/searchLocal(text)
//  FileRepository.paged(query: FileQuery)
//  ImageRepository.job(generationId)/conversationImages(id)/freshUrl(imageId, variant)
//  AgentRepository.setPinned(id, pinned)/createTestSession(id)  → POST /v1/agents/{id}/preview
//  BillingRepository.pendingIntents()/invoicePdfUrl(id)/verifyPlayPurchase(productId, token)
//  ConfigRepository.isGatewayAvailable(gateway)
//  WorkspaceRepository + WorkspaceRole (Phase 3)
interface NetworkMonitor { val isOnline: StateFlow<Boolean>; val onReconnect: Flow<Unit> }
interface UndoableDeleter { fun schedule(action: UndoAction, ids: List<String>, windowMs: Long = 5_000): UndoHandle } // application scope
interface UndoHandle { fun undo(): Boolean; val committed: Flow<Outcome<Unit>> }
interface WipeHook { suspend fun wipe() }; interface LocalDataWiper { suspend fun wipeAll() }

// ── :core:navigation ───────────────────────────────────────────────────────
@Serializable data object AuthGraph; @Serializable data object MainGraph      // nested graphs
@Serializable data object OnboardingRoute;  @Serializable data object SignInRoute
@Serializable data class OtpRoute(val challengeId: String, val destination: String); @Serializable data object ProfileSetupRoute
@Serializable data object DeskRoute;        @Serializable data object SearchRoute
@Serializable data class ThreadRoute(val conversationId: String? = null, val mode: Mode = Mode.Chat, val agentId: String? = null, val draft: String? = null,
                                     val fileIds: List<String> = emptyList())   // pre-attached ready files (Docs hand-off)
@Serializable data class LensRoute(val lensKey: String, val mode: Mode)                  // dialog destination rendered with KSheetSurface
@Serializable data class WeaveRoute(val conversationId: String? = null, val prompt: String)
@Serializable data class ImageStudioRoute(val conversationId: String? = null, val prompt: String? = null, val sourceImageId: String? = null)
@Serializable data class ImageViewerRoute(val imageId: String)
@Serializable data class DocsRoute(val conversationId: String? = null)                   // document manager
@Serializable data class DocPreviewRoute(val fileId: String, val page: Int? = null, val snippet: String? = null /* ≤ 500 chars */) // PdfRenderer page preview, snippet fallback
@Serializable data class LibraryRoute(val tab: LibraryTab = LibraryTab.Threads)
@Serializable data object AgentsRoute; @Serializable data class AgentDetailRoute(val agentId: String); @Serializable data class AgentBuilderRoute(val agentId: String? = null)
@Serializable data object YouRoute; @Serializable data object WalletRoute; @Serializable data class PlansRoute(val source: String)
@Serializable data class CheckoutRoute(val purpose: PaymentPurpose, val refId: String); @Serializable data class PaymentResultRoute(val intentId: String)
@Serializable data object UsageRoute; @Serializable data object SettingsRoute; @Serializable data object SecurityRoute; @Serializable data object PrivacyRoute
@Serializable data object WorkspaceRoute; @Serializable data class InviteRoute(val token: String)   // Phase 3
@Serializable data class SystemRoute(val kind: SystemScreen)                              // rendered by :feature:settings
interface AppNavigator { fun navigate(route: Any, popUpToRoot: Boolean = false); fun back(); fun openExternal(url: String) }

// ── :core:security / :core:datastore / :core:network (infra contracts used by :core:data) ──
interface TokenCipher { fun encrypt(plain: ByteArray, aad: ByteArray): ByteArray; fun decrypt(cipher: ByteArray, aad: ByteArray): ByteArray } // Tink AEAD
interface IntegrityTokenProvider { suspend fun token(action: IntegrityAction, requestHash: String): String? }        // null = unavailable → server decides
object IntegrityHash { fun of(action: IntegrityAction, installId: String, vararg fields: String): String }           // == backend RequestHash
interface TokenStore { suspend fun refreshToken(): String?; suspend fun save(refresh: String); suspend fun clear() }  // DECLARED in :core:security; IMPLEMENTED by :core:datastore (Tink-encrypted)
class AccessTokenHolder                     // :core:network, in-memory only; single-flight refresh via Mutex
suspend fun <T> apiCall(block: suspend () -> T): Outcome<T>   // :core:network; maps IOException/HTTP/problem+json → AppError
interface StreamingApi {                     // :core:network, SSE via okhttp-sse. SINGLE connection: never retries; on loss emits
                                             // Error(Network|Timeout) or Reconnect, then completes. Reattach/backoff is owned by :core:data.
    fun sendMessage(conversationId: String, body: SendMessageBody, idempotencyKey: String): Flow<StreamEvent>
    fun regenerate(messageId: String, modelId: String?, idempotencyKey: String): Flow<StreamEvent>
    fun weave(body: CompareBody, idempotencyKey: String): Flow<StreamEvent>
    fun reattach(generationId: String, lastEventId: Long): Flow<StreamEvent>
}
// Generated REST client from api/openapi.yaml: Retrofit interface `TthoronApi` + DTOs in package ai.tthoron.core.network.api

// ── :core:ui ───────────────────────────────────────────────────────────────
abstract class MviViewModel<S : Any, I : Any, E : Any>(initial: S) : ViewModel() {
    val state: StateFlow<S>; val effects: Flow<E>
    abstract fun onIntent(intent: I)
    protected fun setState(reduce: S.() -> S); protected suspend fun emit(effect: E)
}
fun AppError.toUx(): ErrorUx   // single mapping from 02 §9
@Composable fun SecureScreen(hideOverlays: Boolean = true, content: @Composable () -> Unit)   // FLAG_SECURE (ref-counted)
fun Modifier.obscuredTouchGuard(): Modifier                                                  // tapjacking guard
```

**Activity:** `MainActivity` extends `AppCompatActivity`. It is a `FragmentActivity`, so `BiometricPrompt` works, and it provides the per-app locale backport (`autoStoreLocales` service declared in `:app`).

**Benchmark hooks** (`:benchmark` relies on these):
- Test tags: `desk_list`, `desk_dock` (`:feature:desk`); `thread_list`, `composer_input`, `send_button`, `lens_bar` (`:feature:thread`); `lens_sheet` (`:feature:lens`).
- Trace sections: `stream.render`, `stream.tokenToFrame` (`:feature:thread`); `Markdown.parse` (`:core:ui`).

## 6. `SPEC.md` template (every module)

```
# :<core|feature>:<name> — Implementation Spec
> Folder: `android/…` · Parent: 02 §x · Screens: APP-SCR-… · Backlog: APP-… · Status: Draft v0.1

1. Purpose & scope               — owns / does NOT own
2. Package & file layout         — tree with one-line purpose per file
3. Public API                    — what other modules may use (must match android/SPEC §5)
4. State model                   — UiState / Intent / Effect (features) or data/types (core)
5. UI composition                — screens, K* components used, layout notes (wireframe-agnostic), 60-30-10 roles
6. Interactions & states         — gestures + a11y alternatives; loading/empty/error/offline + special states
7. Data & dependencies           — repositories/use-cases consumed, API endpoints touched
8. Accessibility & localization
9. Performance                   — budgets, recomposition rules, threading
10. Security & abuse             — APP-SEC-xx refs
11. Analytics                    — events from 02 §21
12. Tests & acceptance checklist — unit / UI / screenshot / benchmark items, concrete and checkable
```

Sections that don't apply say "N/A". Specs are **implementation-ready**: concrete class names, state fields, and test cases.
