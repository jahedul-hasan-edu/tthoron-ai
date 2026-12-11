# :core:domain — Implementation Spec
> Folder: `android/core/domain/` · Parent: 02 §12, 00 §6 · Screens: — · Backlog: APP-001, APP-107 · Status: Draft v0.1

## 1. Purpose & scope
- **Owns:**
  - All repository **interfaces** (android/SPEC §5, verbatim).
  - Cross-feature **use-cases**.
  - `CostEstimator` (implemented here: pure, deterministic).
  - Domain services that are interfaces only: `NetworkMonitor`, `LocalDataWiper`, `WipeHook`, `UndoableDeleter`.
- **Does NOT own:** implementations that touch I/O (`:core:data`), UI state (features), or DTOs.
- Pure Kotlin/JVM. Dependencies: `:core:model`, `:core:common`, `kotlinx-coroutines-core`, `androidx.paging:paging-common` (JVM artifact), `javax.inject`.

## 2. Package & file layout
```
ai.tthoron.core.domain/
  repository/   AuthRepository, CatalogRepository, ConfigRepository, ConversationRepository, MessageRepository, CompareRepository,
                LensStore, WalletRepository, BillingRepository, FileRepository, ImageRepository, AgentRepository, UsageRepository,
                ProfileRepository, SessionRepository, SettingsRepository, ReportRepository, WorkspaceRepository (Phase 3)
  service/      NetworkMonitor, LocalDataWiper, WipeHook, UndoableDeleter, CostEstimator (+ DefaultCostEstimator)
  usecase/      chat/ (SendMessage, Regenerate, AskAnotherModel, SwitchBranch, ResumeStream, CancelGeneration)
                cost/ (EstimateCost)  desk/ (ObserveDesk)  weave/ (StartWeave, KeepLane)  files/ (UploadAttachment)
                images/ (GenerateImage)  billing/ (StartCheckout, PollPayment)  app/ (ObserveAppGate, SignOut)
                trust/ (ReportContent)  lens/ (ResolveDefaultLens)
  model/        DeskData, AppGate, ComposeInput, CheckoutResult (domain-only aggregates)
```

## 3. Public API
The repository interfaces are **exactly** android/SPEC §5. These are additive extensions, allowed under the android/SPEC rules. They are the **consolidated set** every feature spec relies on, and are mirrored in android/SPEC §5:
```kotlin
interface AuthRepository { /* android/SPEC */ suspend fun requestStepUp(): Outcome<OtpChallenge>     // POST /v1/auth/step-up/send
    suspend fun verifyStepUp(challengeId: String, code: String): Outcome<String> }               // POST /v1/auth/step-up/verify → step-up token;
                                                                                                  // :core:data sends it as X-Step-Up-Token on the next sensitive call
interface MessageRepository { /* android/SPEC */ fun activeGeneration(id: ConversationId): Flow<ActiveGeneration?>  // process-death resume
    suspend fun retryPending(localId: String): Outcome<Unit>; suspend fun discardPending(localId: String) }
interface ConversationRepository { /* android/SPEC */ suspend fun setArchived(id: ConversationId, archived: Boolean): Outcome<Unit>
    fun searchLocal(text: String): Flow<List<ConversationSummary>> }                              // FTS over cache
interface FileRepository { /* android/SPEC */ fun paged(query: FileQuery): Flow<PagingData<FileRef>> }
interface ImageRepository { /* android/SPEC */ fun job(generationId: String): Flow<ImageJobState>
    fun conversationImages(id: ConversationId): Flow<List<ImageAsset>>
    suspend fun freshUrl(imageId: String, variant: ImageVariant /* Thumb|Display|Full */): Outcome<String> }  // re-sign expired URLs
interface AgentRepository { /* android/SPEC */ suspend fun setPinned(id: String, pinned: Boolean): Outcome<Unit>
    suspend fun createTestSession(id: String): Outcome<ConversationId> }                          // POST /v1/agents/{id}/preview; hidden from Library
interface BillingRepository { /* android/SPEC */ fun pendingIntents(): Flow<List<PaymentIntent>>
    suspend fun invoicePdfUrl(invoiceId: String): Outcome<String>
    suspend fun verifyPlayPurchase(productId: String, purchaseToken: String): Outcome<PaymentIntent> }  // D-01 only
interface ConfigRepository { /* android/SPEC */ fun isGatewayAvailable(g: PaymentGateway): Boolean }
interface WorkspaceRepository {                                                                   // Phase 3 (BE-301)
    val active: StateFlow<Workspace?>                                  // personal by default
    fun workspaces(): Flow<List<Workspace>>
    suspend fun switchTo(workspaceId: String): Outcome<Unit>          // :core:data re-scopes caches; Desk reloads
    fun members(workspaceId: String): Flow<List<WorkspaceMember>>
    fun invites(workspaceId: String): Flow<List<WorkspaceInvite>>
    suspend fun createInvite(workspaceId: String, role: WorkspaceRole, expiresInHours: Int = 72): Outcome<WorkspaceInvite>
    suspend fun revokeInvite(inviteId: String): Outcome<Unit>
    suspend fun previewInvite(token: String): Outcome<WorkspaceInvite>
    suspend fun acceptInvite(token: String): Outcome<Workspace>
    suspend fun changeRole(workspaceId: String, userId: String, role: WorkspaceRole): Outcome<Unit>
    suspend fun setMemberCap(workspaceId: String, userId: String, monthlyCap: Credits?): Outcome<Unit>
    suspend fun removeMember(workspaceId: String, userId: String): Outcome<Unit>
    suspend fun leave(workspaceId: String): Outcome<Unit> }
interface NetworkMonitor { val isOnline: StateFlow<Boolean>; val onReconnect: Flow<Unit> }
interface WipeHook { suspend fun wipe() }                       // multibound: data, security (keyset reset), app (Coil), notifications
interface LocalDataWiper { suspend fun wipeAll() }              // runs every WipeHook; used by sign-out, AuthReuse, account deletion
interface UndoableDeleter {                                     // implemented in :core:data on an APPLICATION scope (survives VM clear)
    fun schedule(action: UndoAction, ids: List<String>, windowMs: Long = 5_000): UndoHandle }
enum class UndoAction { DeleteConversations, ArchiveConversations, DeleteImages, DeleteFiles, DeleteAgents }
interface UndoHandle { fun undo(): Boolean /* false if already committed */; val committed: Flow<Outcome<Unit>> }
interface CostEstimator { fun estimate(input: EstimateInput, model: ModelInfo, wallet: Wallet): CostEstimate }   // android/SPEC §5
data class ActiveGeneration(val generationId: String, val lastEventId: Long, val messageId: String)
enum class ImageVariant { Thumb, Display, Full }
```
- `UsageRepository.summary(range: UsageRange): Flow<UsageSummary>` (android/SPEC §5). `:core:data` calls `/usage/summary` with `group_by=day` and `group_by=model` in parallel and merges them.

### 3.1 Use-cases (one public `operator fun invoke`, constructor `@Inject`)

| Use-case | Signature | Behavior |
|---|---|---|
| `SendMessageUseCase` | `(input: ComposeInput): Flow<StreamEvent>` | (1) **Pre-check limits** from `ConfigRepository.config.limits`: prompt chars and attachment count. Failure → `Error(Validation)`, no network call. (2) Resolve the lens from `LensStore.lens(key)`. (3) Build `SendRequest(localId = UuidV7.new(), …)`. (4) If `CostEstimator` says `ExceedsBalance` and `min > available`, emit `Error(InsufficientCredits)` locally. The backend also fits `max_output_tokens`, so this is only a pre-check. (5) Delegate to `MessageRepository.send`. |
| `RegenerateUseCase` / `AskAnotherModelUseCase` | `(messageId: String, modelId: ModelId?): Flow<StreamEvent>` | Creates a branch on the server. `AskAnother` also updates `LensStore` for that thread. |
| `SwitchBranchUseCase` | `(conversationId, headMessageId): Outcome<Unit>` | — |
| `ResumeStreamUseCase` | `(generationId, lastEventId): Flow<StreamEvent>` | Backs the "Resume" chip (02 §14 step 5) |
| `CancelGenerationUseCase` | `(generationId): Outcome<Unit>` | — |
| `EstimateCostUseCase` | `(draft: StateFlow<ComposeInput>, lensKey: String): Flow<CostEstimate>` | `combine(draft.debounce(150ms), lensStore.lens(key), catalog.models(), wallet.wallet())`, then `estimator.estimate`. Applies `UserSettings.dismissedCostConfirms` and `confirmExpensive`. |
| `ObserveDeskUseCase` | `(): Flow<DeskData>` | `combine(conversations.recent(6), conversations.pinned(), agents.list(Mine).map{ filter pinned }, wallet.wallet(), profile.me(), network.isOnline)` |
| `StartWeaveUseCase` / `KeepLaneUseCase` | `(WeaveRequest): Flow<StreamEvent>` / `(compareId, lane): Outcome<ConversationId>` | Validates `modelIds.size in 2..entitlement.weaveMax` from catalog plans |
| `UploadAttachmentUseCase` | `(ref: LocalFileRef, purpose): Flow<UploadState>` | Pre-checks mime against `allowedMimes`, `sizeBytes ≤ fileMaxBytes`, and `pageEstimate ≤ fileMaxPages`. Failure → `Failed(PlanLimit(...))` before any upload (02 §18). |
| `GenerateImageUseCase` | `(ImageRequest): Flow<ImageJobState>` | `count in 1..4`. HD requires plan `imageHd`. |
| `StartCheckoutUseCase` | `(purpose, refId, gateway): Outcome<PaymentIntent>` | Rejects gateways hidden by config |
| `PollPaymentUseCase` | `(intentId): Flow<PaymentIntent>` | Polls `BillingRepository.intent` at **1, 2, 3, 5, 5… s, ≤ 60 s total**. Stops on a terminal status. Emits the last state on timeout, so the UI shows "pending" (02 §19). |
| `ObserveAppGateUseCase` | `(currentVersionCode: Int): Flow<AppGate>` | Combines config, authState, profile, and settings.onboardingDone (§4) |
| `SignOutUseCase` | `(everywhere: Boolean): Outcome<Unit>` | `auth.signOut` then `LocalDataWiper.wipeAll()`. The wipe always runs, even if the network call fails. |
| `ReportContentUseCase` | `(target, reason, note): Outcome<Unit>` | Note trimmed to ≤ 500 chars |
| `ResolveDefaultLensUseCase` | `(mode: Mode): LensSelection` | Uses `settings.lastModelId` if it is allowed and available. Otherwise the first unlocked `Available` model supporting `mode`, by `sort` (Lite first for Bronze). |

## 4. State model (domain aggregates)
```kotlin
data class ComposeInput(val conversationId: ConversationId?, val lensKey: String, val text: String,
                        val attachments: ImmutableList<FileRef>, val parentId: String? = null, val agentId: String? = null)
data class DeskData(val recent: ImmutableList<ConversationSummary>, val pinned: ImmutableList<ConversationSummary>,
                    val pinnedAgents: ImmutableList<Agent>, val wallet: Wallet?, val profile: UserProfile?, val online: Boolean)
sealed interface AppGate {
    data object Loading : AppGate; data object Onboarding : AppGate; data object SignedOut : AppGate
    data class Ready(val limited: Boolean) : AppGate
    data class System(val screen: SystemScreen, val until: Instant? = null) : AppGate
}
```
**`AppGate` precedence** (first match wins):
1. `config.minSupportedVersion > versionCode` → `System(ForceUpdate)`.
2. `config.maintenance != null` → `System(Maintenance)`.
3. `authState == Unknown` → `Loading`.
4. `!settings.onboardingDone && SignedOut` → `Onboarding`.
5. `SignedOut` → `SignedOut`.
6. `profile.restriction?.level == "suspended"` → `System(Restricted, until)`.
7. Otherwise `Ready(limited = authState is AuthState.Limited || profile.limitedMode)`. In limited mode the banner shows, but the screen is **not** blocked (02 §9). `SystemScreen.Limited` is only shown when the user taps "Why?" on the banner.

### 4.1 `DefaultCostEstimator` rules (00 §6.2, 02 APP-PAT-04)
```
inTok   = estimateTokens(textChars) + historyTokens + Σ attachments(pages × 600 for docs; 1,100 per image input)
outMax  = input.maxOutputTokens ?: min(model.maxOutputTokens, 4,096)
outMin  = 256                                                   // backend minimum viable output
max     = lanes × ceil(inTok/1000 × inPer1k + outMax/1000 × outPer1k) + imageCount × perImage + Σpages × perPage
min     = lanes × ceil(inTok/1000 × inPer1k + outMin/1000 × outPer1k) + imageCount × perImage + Σpages × perPage
fraction = max.mc / max(1, wallet.available.mc)
level   = if (min > available) ExceedsBalance else if (fraction > 0.25) Notable else Low
requiresConfirm(confirmKey) when: tier == Frontier → "frontier"; lanes ≥ 2 → "weave"; imageCount == 4 or quality == Hd → "image4";
                                 Σpages > 50 → "bigdoc"   (suppressed if key ∈ dismissedCostConfirms or !confirmExpensive)
```
- All arithmetic uses `Long` mc with ceiling division. No floating point, except `fraction`.

## 5. UI composition
N/A.

## 6. Interactions & states
N/A. The use-cases encode business precedence (`AppGate`, pre-checks) so that features stay thin.

## 7. Data & dependencies
- Implementations come from `:core:data`, bound with Hilt `@Binds`.
- Features depend on interfaces and use-cases only, never on `:core:data`.

## 8. Accessibility & localization
N/A. No strings live here. Errors are `AppError` values, mapped to UX in `:core:ui` (`toUx()`).

## 9. Performance
- `EstimateCostUseCase` debounces drafts (150 ms) and uses `distinctUntilChanged`. The estimator is pure and O(attachments).
- `ObserveDeskUseCase` emits from Room-backed flows only (no network on the critical path). This lets the Desk render from cache on cold start (02 §16.1).

## 10. Security & abuse
- Client-side pre-checks (limits, cost, Weave count) are **UX only**. The server re-validates everything (02 §18).
- `SignOutUseCase` always wipes local data, including when offline (APP-SEC-16).

## 11. Analytics
Use-cases never track events; ViewModels do (02 §21). `:core:domain` must not depend on `:core:analytics` (android/SPEC §4). For example, `checkout_pending` is emitted by the wallet ViewModel when `PollPaymentUseCase` completes with `Pending`.

## 12. Tests & acceptance checklist
- [ ] `DefaultCostEstimatorTest`: Lite/Standard/Frontier rates, lanes = 3, image ×4 HD, 120-page doc. Ceil rounding, thresholds 25%, `ExceedsBalance` only when `min > available`, and suppression by `dismissedCostConfirms`.
- [ ] `SendMessageUseCaseTest`: over-limit prompt → `Validation` with no repository call. Insufficient (min > available) → local `InsufficientCredits`. Happy path forwards the repository flow and generates a `localId` that is a UUIDv7.
- [ ] `ObserveAppGateUseCaseTest`: each precedence rule. ForceUpdate beats Maintenance, which beats everything else.
- [ ] `PollPaymentUseCaseTest` (virtual time): schedule 1,2,3,5,5… s. Stops on `Succeeded`/`Failed`. Times out at 60 s with `Pending`.
- [ ] `ResolveDefaultLensUseCaseTest`: a locked or disabled last model falls back correctly per mode.
- [ ] `SignOutUseCaseTest`: the wipe runs when `signOut` returns `Err(Network)`.
- [ ] Every method listed in §3 exists in the module's API dump, and in a matching fake in `:core:testing`.
- [ ] Module is pure JVM (`tthoron.jvm.library`). The API dump is checked in.
