# :core:model — Implementation Spec
> Folder: `android/core/model/` · Parent: 02 §12, 01 §6.3–§6.4 · Screens: all (types only) · Backlog: APP-001 · Status: Draft v0.1

## 1. Purpose & scope
- **Owns:** every app-wide data type. This module is **authoritative for field names**: features, data, network mappers, and tests all use these types. It also owns `AppError`, `StreamEvent`, and `Outcome` (see §3 note).
- **Does NOT own:** DTOs (generated in `:core:network`), Room entities (`:core:database`), UI models (`*Ui` types live in features).
- Pure Kotlin/JVM. **No Android or Compose dependencies.**

## 2. Package & file layout
```
ai.tthoron.core.model/
  Outcome.kt            Outcome<T> + map/flatMap/onOk/onErr/getOrNull/getOrElse
  Ids.kt                Credits, Money, ModelId, ConversationId value classes + arithmetic/format-free helpers
  AppError.kt           sealed AppError + AppErrorCodes (backend code table §4.12)
  stream/StreamEvent.kt StreamEvent, ToolState, DoneStatus
  catalog/              Mode, Tier, Capability, ModelStatus, ModelRates, ModelInfo, Tune, LensSelection
  chat/                 Conversation, ConversationSummary, ConversationQuery, Message, MessagePart, MessageRole,
                        MessageStatus, BranchInfo, SendRequest, WeaveRequest
  cost/                 EstimateInput, AttachmentEstimate, CostEstimate, CostLevel
  billing/              Plan, PlanEntitlements, BillingPeriod, Product, ProductKind, Subscription, SubscriptionStatus,
                        PaymentPurpose, PaymentGateway, PaymentIntent, PaymentStatus, Invoice, BillingMode
  credits/              Wallet, CreditBucket, CreditSource (= CreditBucketKind), LedgerEntry, LedgerKind
  files/                FileRef, FileStatus, FilePurpose, FileQuery, LocalFileRef, UploadState
  images/               ImageRequest, AspectRatio, ImageQuality, ImageJobState, ImageAsset, ImageStylePreset
  agents/               Agent, AgentDraft, AgentGlyph, AgentTool, AgentScope, AgentVisibility, AgentStatus
  usage/                UsageSummary, UsageTotals, DayBucket, ModelShare, ThreadSpend, UsageRange, UsageGroup
  user/                 UserProfile, ProfilePatch, Restriction, ExportStatus, DeviceSession, UserSettings, AppLockPref, LockTimeout,
                        ThemeMode, AppLanguage, DataSaverMode, LensLayout
  workspace/            Workspace, WorkspaceMember, WorkspaceRole, WorkspaceInvite (Phase 3)
  trust/                ReportTarget, ReportReason
  config/               ClientConfig, ClientLimits, DocLimits, AgentLimits, ClientUrls, MaintenanceInfo
  auth/                 AuthState, OtpChannel, OtpChallenge, IntegrityAction
  nav/                  SystemScreen, LibraryTab
```
- Dependencies: `kotlinx-datetime` (`Instant`, `LocalDate`), `kotlinx-collections-immutable`, `kotlinx-serialization-core` (annotations only, for route enums), and `:core:common`.

## 3. Public API
Everything here is public. The android/SPEC §5 names are used verbatim.

> **Contract note:** `Outcome` is declared **in this module** (`ai.tthoron.core.model.Outcome`), not in `:core:common`. The reason: `Outcome.Err` references `AppError`, and the graph is `model → common`, so declaring it in common would create a cycle. Its name and shape are unchanged.

```kotlin
sealed interface Outcome<out T> {
    data class Ok<T>(val value: T) : Outcome<T>
    data class Err(val error: AppError) : Outcome<Nothing>
}
inline fun <T, R> Outcome<T>.map(f: (T) -> R): Outcome<R>
inline fun <T, R> Outcome<T>.flatMap(f: (T) -> Outcome<R>): Outcome<R>
inline fun <T> Outcome<T>.onOk(f: (T) -> Unit): Outcome<T>;  inline fun <T> Outcome<T>.onErr(f: (AppError) -> Unit): Outcome<T>
fun <T> Outcome<T>.getOrNull(): T?
```

## 4. State model (types)

### 4.1 Value classes
```kotlin
@JvmInline value class Credits(val mc: Long) : Comparable<Credits> {
    operator fun plus(o: Credits) = Credits(mc + o.mc); operator fun minus(o: Credits) = Credits(mc - o.mc)
    val whole: Double get() = mc / 1000.0          // display only; never used for arithmetic
    companion object { val ZERO = Credits(0); fun ofCredits(c: Long) = Credits(c * 1000) }
}
@JvmInline value class Money(val poisha: Long)      // ৳1 = 100; formatting lives in :core:ui (lakh grouping for bn)
@JvmInline value class ModelId(val value: String)
@JvmInline value class ConversationId(val value: String)
```

### 4.2 Catalog and lens
```kotlin
@Serializable enum class Mode { Chat, Write, Code, Image, Docs, Agent }
enum class Tier { Lite, Standard, Frontier }
enum class Capability { Vision, Files, Code, Reasoning, Tools, ImageOut, Bangla }
enum class ModelStatus { Available, Degraded, Disabled }
data class ModelRates(val priceId: String, val inPer1k: Credits, val cachedInPer1k: Credits, val outPer1k: Credits,
                      val perImage: Credits?, val perPage: Credits?, val perToolCall: Credits?)
data class ModelInfo(val id: ModelId, val name: String, val family: String, val tier: Tier, val modes: ImmutableSet<Mode>,
                     val capabilities: ImmutableSet<Capability>, val speed: Int /*1..5*/, val quality: Int /*1..5*/, val costLevel: Int /*1..4*/,
                     val rates: ModelRates, val status: ModelStatus, val locked: Boolean, val requiredPlanId: String?,
                     val contextWindow: Int, val maxOutputTokens: Int, val sort: Int)
enum class ReplyLength { Short, Medium, Long }            // Tune "length" control → maxOutputTokens bands (lens maps)
data class Tune(val temperature: Float? = null, val length: ReplyLength? = null, val maxOutputTokens: Int? = null,
                val customInstructions: String? = null)
data class LensSelection(val modelId: ModelId, val mode: Mode, val tune: Tune = Tune())
```

### 4.3 Chat
```kotlin
data class ConversationSummary(val id: ConversationId, val title: String?, val mode: Mode, val modelId: ModelId?, val agentId: String?,
                               val pinned: Boolean, val preview: String, val lastMessageAt: Instant, val hasPendingSend: Boolean)
data class Conversation(val id: ConversationId, val title: String?, val mode: Mode, val modelId: ModelId?, val agentId: String?,
                        val headMessageId: String?, val pinned: Boolean, val archived: Boolean, val createdAt: Instant, val lastMessageAt: Instant)
data class ConversationQuery(val text: String? = null, val modes: ImmutableSet<Mode> = persistentSetOf(),
                             val modelIds: ImmutableSet<ModelId> = persistentSetOf(), val pinnedOnly: Boolean = false, val archived: Boolean = false)
enum class MessageRole { User, Assistant }
enum class MessageStatus { Pending, Streaming, Complete, Failed, Cancelled, Interrupted, Blocked }
data class BranchInfo(val index: Int, val count: Int, val siblingIds: ImmutableList<String>)
data class Message(val id: String, val localId: String?, val conversationId: ConversationId, val parentId: String?, val role: MessageRole,
                   val text: String, val parts: ImmutableList<MessagePart>, val modelId: ModelId?, val fallbackFrom: ModelId?,
                   val status: MessageStatus, val generationId: String?, val lastEventId: Long, val credits: Credits?,
                   val inTokens: Int?, val outTokens: Int?, val branch: BranchInfo?, val error: AppError?, val createdAt: Instant)
sealed interface MessagePart {
    data class Image(val imageId: String?, val fileId: String?, val url: String?, val width: Int, val height: Int, val blurhash: String?) : MessagePart
    data class File(val file: FileRef) : MessagePart
    data class Citation(val n: Int, val fileId: String, val page: Int?, val snippet: String) : MessagePart
    data class ToolStep(val callId: String, val name: String, val state: ToolState, val summary: String?) : MessagePart
    data class Reasoning(val elapsedMs: Long) : MessagePart
}
data class SendRequest(val localId: String /* UuidV7; doubles as Idempotency-Key */, val conversationId: ConversationId?,
                       val text: String, val lens: LensSelection, val parentId: String?, val attachmentFileIds: ImmutableList<String>,
                       val agentId: String?, val writePreset: String? = null /* Write mode preset id */)
// Image generation never goes through SendRequest: it uses ImageRequest from :feature:image (ImageStudioRoute).
data class WeaveRequest(val localId: String, val conversationId: ConversationId?, val text: String,
                        val modelIds: ImmutableList<ModelId> /* size 2..3 */, val mode: Mode, val attachmentFileIds: ImmutableList<String>)
```

### 4.4 Streaming (`ai.tthoron.core.model.stream`) — mirrors 01 §6.3
```kotlin
enum class ToolState { Running, Done, Failed }
enum class DoneStatus { Complete, Cancelled, Interrupted }
sealed interface StreamEvent { val id: Long; val lane: Int
    data class Meta(override val id: Long, override val lane: Int = 0, val generationId: String, val messageId: String,
                    val modelId: ModelId, val hold: Credits, val fallbackFrom: ModelId?,
                    val parentId: String? /* Weave compare id; null otherwise */) : StreamEvent
    data class Delta(override val id: Long, override val lane: Int = 0, val text: String,
                     val replace: Boolean = false /* true → text is the FULL text so far; data layer replaces its buffer */) : StreamEvent
    data class Reasoning(override val id: Long, override val lane: Int = 0, val state: String, val elapsedMs: Long) : StreamEvent
    data class Tool(override val id: Long, override val lane: Int = 0, val callId: String, val name: String, val state: ToolState, val summary: String?) : StreamEvent
    data class Citation(override val id: Long, override val lane: Int = 0, val n: Int, val fileId: String, val page: Int?, val snippet: String) : StreamEvent
    data class ImageProgress(override val id: Long, override val lane: Int = 0, val imageId: String, val progress: Float) : StreamEvent
    data class Usage(override val id: Long, override val lane: Int = 0, val inTokens: Int, val outTokens: Int, val credits: Credits) : StreamEvent
    data class Error(override val id: Long, override val lane: Int = 0, val error: AppError, val retryable: Boolean) : StreamEvent
    data class Done(override val id: Long, override val lane: Int = 0, val status: DoneStatus) : StreamEvent
    data class Reconnect(override val id: Long = -1, override val lane: Int = 0) : StreamEvent   // server drain hint (01 §7.8)
}
```
- Client-synthesized events (network loss, watchdog) use `id = -1`. Only server events advance `lastEventId`.
- `Delta.replace = true` is sent after a reattach gap the server no longer retains (01 §6.3). Consumers replace their buffered text instead of appending.

### 4.5 Cost
```kotlin
data class AttachmentEstimate(val kind: FilePurpose, val pages: Int?, val bytes: Long)
data class EstimateInput(val textChars: Int, val historyTokens: Int, val attachments: ImmutableList<AttachmentEstimate>, val mode: Mode,
                         val imageCount: Int = 0, val imageQuality: ImageQuality? = null, val maxOutputTokens: Int? = null, val lanes: Int = 1)
enum class CostLevel { Low, Notable /* >25% of available */, ExceedsBalance }
data class CostEstimate(val min: Credits, val max: Credits, val fractionOfAvailable: Float /*0..1+, of max*/, val level: CostLevel,
                        val requiresConfirm: Boolean, val confirmKey: String? /* e.g. "frontier", "weave", "image4", "bigdoc" */)
```

### 4.6 Billing and credits
```kotlin
enum class BillingPeriod { Month }
data class PlanEntitlements(val tiers: ImmutableSet<Tier>, val maxConcurrent: Int, val genRpm: Int, val maxInputTokens: Int,
                            val imagesPerDay: Int?, val imageHd: Boolean, val fileMaxBytes: Long, val fileMaxPages: Int, val docsPerDay: Int?,
                            val agentCap: Int, val weaveMax: Int /*0 = none*/, val deviceCap: Int, val historyRetentionDays: Int? /*null = unlimited*/)
data class Plan(val id: String, val name: String, val price: Money, val period: BillingPeriod, val monthlyCredits: Credits,
                val dailyCredits: Credits?, val entitlements: PlanEntitlements, val isCurrent: Boolean, val sort: Int) {
    val tiers: ImmutableSet<Tier> get() = entitlements.tiers   // used to find the cheapest plan unlocking a model
}
enum class ProductKind { TopUp }
data class Product(val id: String, val kind: ProductKind, val price: Money, val credits: Credits, val validityDays: Int, val bonusPercent: Int)
enum class SubscriptionStatus { Active, PastDue, Expired }
data class Subscription(val id: String, val planId: String, val status: SubscriptionStatus, val currentPeriodStart: Instant,
                        val currentPeriodEnd: Instant, val cancelAtPeriodEnd: Boolean, val autoRenew: Boolean,
                        val gateway: PaymentGateway?, val graceEndsAt: Instant?, val scheduledPlanId: String?)
@Serializable enum class PaymentPurpose { TopUp, Subscription }
enum class PaymentGateway { Bkash, Nagad, SslCommerz, GooglePlay }
enum class BillingMode { Gateways, PlayBilling }          // from ClientConfig; decided by D-01
enum class PaymentStatus { Created, Pending, Review /* gateway/fraud review; UI = Pending */, Succeeded, Failed, Cancelled, Expired,
                           Refunded, PartiallyRefunded }
data class PaymentIntent(val id: String, val purpose: PaymentPurpose, val refId: String, val amount: Money, val vat: Money?,
                         val credits: Credits? /* top-ups: credits granted on success */, val gateway: PaymentGateway,
                         val status: PaymentStatus, val checkoutUrl: String?, val failureCode: String?,
                         val createdAt: Instant, val expiresAt: Instant?)
data class Invoice(val id: String, val number: String, val amount: Money, val vat: Money, val description: String, val issuedAt: Instant)
enum class CreditSource { Daily, Plan, Promo, TopUp, Referral, Refund }
typealias CreditBucketKind = CreditSource                 // name used by meter/wallet UI code
data class CreditBucket(val source: CreditSource, val remaining: Credits, val total: Credits, val expiresAt: Instant?)
data class Wallet(val balance: Credits, val held: Credits, val available: Credits, val buckets: ImmutableList<CreditBucket>,
                  val lowCredit: Boolean /* ≤10% of plan credits, server-computed */, val updatedAt: Instant)
enum class LedgerKind { Grant, Debit, Refund, Expire, Adjust, Reversal }
data class LedgerEntry(val id: String, val kind: LedgerKind, val amount: Credits /* signed */, val balanceAfter: Credits,
                       val source: CreditSource?, val refType: String?, val refId: String?, val modelId: ModelId?, val createdAt: Instant)
```

### 4.7 Files, images, agents
```kotlin
enum class FilePurpose { Attachment, Knowledge, ImageInput }
enum class FileStatus { Pending /* intent created, bytes not yet uploaded */, Uploaded, Scanning, Processing, Ready, Rejected, Failed }
data class FileRef(val id: String, val name: String, val mime: String, val sizeBytes: Long, val pages: Int?, val purpose: FilePurpose,
                   val status: FileStatus, val rejectReason: String?, val summary: String?, val createdAt: Instant,
                   val sourceUri: String? /* local content:// kept for DocPreviewRoute (PdfRenderer); null if not on device */)
data class FileQuery(val text: String? = null, val purpose: FilePurpose? = null,
                     val mimes: ImmutableSet<String> = persistentSetOf(), val statuses: ImmutableSet<FileStatus> = persistentSetOf())
data class LocalFileRef(val uri: String /* content:// as string; pure-Kotlin safe */, val name: String, val mime: String,
                        val sizeBytes: Long, val pageEstimate: Int?)
sealed interface UploadState {
    data object Preparing : UploadState
    data class Uploading(val progress: Float) : UploadState
    data class Processing(val fileId: String, val status: FileStatus) : UploadState
    data class Ready(val file: FileRef) : UploadState
    data class Failed(val error: AppError) : UploadState
}
enum class AspectRatio(val w: Int, val h: Int) { Square(1, 1), Portrait(4, 5), Landscape(16, 9), Story(9, 16) }
enum class ImageQuality { Standard, Hd }
data class ImageRequest(val localId: String, val prompt: String, val modelId: ModelId, val aspect: AspectRatio, val count: Int /*1..4*/,
                        val style: String?, val quality: ImageQuality, val sourceImageId: String?, val conversationId: ConversationId?)
data class ImageAsset(val id: String, val prompt: String, val modelId: ModelId, val width: Int, val height: Int, val url: String,
                      val thumbUrl: String, val blurhash: String?, val urlExpiresAt: Instant, val createdAt: Instant)
data class ImageStylePreset(val id: String, val name: String, val swatchUrl: String?)   // from ClientConfig.imageStylePresets
sealed interface ImageJobState {
    data class Queued(val generationId: String) : ImageJobState
    data class Running(val generationId: String, val progress: Float) : ImageJobState
    data class Done(val generationId: String, val images: ImmutableList<ImageAsset>, val credits: Credits) : ImageJobState
    data class Failed(val generationId: String?, val error: AppError) : ImageJobState
}
enum class AgentScope { Mine, Workspace, Featured, Pinned }
enum class AgentVisibility { Private, Workspace, Public }
enum class AgentStatus { Draft, Published, Blocked }
data class AgentGlyph(val shape: Int /* index into designsystem glyph set */, val tint: Int /* 0 = brand */)
data class Agent(val id: String, val name: String, val description: String, val glyph: AgentGlyph, val visibility: AgentVisibility,
                 val modelId: ModelId, val toolIds: ImmutableList<String>, val knowledgeFileIds: ImmutableList<String>,
                 val starters: ImmutableList<String>, val version: Int, val status: AgentStatus, val ownedByMe: Boolean,
                 val pinned: Boolean, val updatedAt: Instant)
data class AgentDraft(val id: String?, val name: String, val description: String, val glyph: AgentGlyph, val instructions: String,
                      val modelId: ModelId, val toolIds: ImmutableList<String>, val knowledgeFileIds: ImmutableList<String>,
                      val starters: ImmutableList<String>, val tune: Tune, val visibility: AgentVisibility)
data class AgentTool(val id: String, val name: String, val description: String, val iconKey: String,
                     val costPerCall: Credits?, val requiredPlanId: String?)
```

### 4.8 Usage, user, trust, config, auth, nav
```kotlin
enum class UsageRange { Days7, Days30, Days90 }
enum class UsageGroup { Day, Model, Mode }                // wire `group_by`; :core:data issues day + model calls and merges
data class UsageTotals(val credits: Credits, val requests: Int, val images: Int, val inTokens: Long, val outTokens: Long)
data class DayBucket(val day: LocalDate, val byMode: ImmutableMap<Mode, Credits>)
data class ModelShare(val modelId: ModelId, val name: String, val credits: Credits, val requests: Int)
data class ThreadSpend(val conversationId: ConversationId, val title: String?, val mode: Mode, val credits: Credits)
data class UsageSummary(val range: UsageRange, val totals: UsageTotals, val byDay: ImmutableList<DayBucket>,
                        val byModel: ImmutableList<ModelShare>, val topThreads: ImmutableList<ThreadSpend> /* ≤ 5 */,
                        val stale: Boolean, val generatedAt: Instant)
enum class ThemeMode { System, Light, Dark };  enum class AppLanguage { System, En, Bn };  enum class DataSaverMode { Auto, On, Off }
enum class LensLayout { Carousel, List }
enum class LockTimeout(val seconds: Int) { Immediate(0), OneMin(60), FiveMin(300), FifteenMin(900) }
data class AppLockPref(val enabled: Boolean = false, val timeout: LockTimeout = LockTimeout.OneMin)
data class Restriction(val level: String /* restricted|suspended */, val until: Instant?, val category: String?)
sealed interface ExportStatus { data object None : ExportStatus; data object Pending : ExportStatus
                                data class Ready(val url: String, val expiresAt: Instant) : ExportStatus }
data class UserProfile(val id: String, val displayName: String, val phoneMasked: String?, val emailMasked: String?, val language: AppLanguage,
                       val workspaceId: String, val planId: String, val allowFallback: Boolean, val limitedMode: Boolean,
                       val restriction: Restriction?, val historyRetentionDays: Int? /* null = until deleted */,
                       val exportStatus: ExportStatus, val createdAt: Instant)
// Canonical name for the auto-fallback toggle is `allowFallback` on BOTH UserProfile and ProfilePatch (wire: `allow_fallback`).
data class ProfilePatch(val displayName: String? = null, val language: AppLanguage? = null, val allowFallback: Boolean? = null,
                        val historyRetentionDays: Int? = null, val clearHistoryRetention: Boolean = false /* true → keep until deleted */)
data class DeviceSession(val id: String, val deviceName: String, val appVersion: String?, val lastSeenAt: Instant, val current: Boolean)
data class UserSettings(val theme: ThemeMode = ThemeMode.System, val language: AppLanguage = AppLanguage.System,
                        val textScale: Float = 1.0f /* 0.85..1.30 on top of system scale */,
                        val reduceMotion: Boolean = false /* false = follow system */, val dataSaver: DataSaverMode = DataSaverMode.Auto,
                        val haptics: Boolean = true, val hideInRecents: Boolean = false, val appLock: AppLockPref = AppLockPref(),
                        val analyticsConsent: Boolean? = null /* null = not yet chosen → ClientConfig.analyticsConsentDefault */,
                        val confirmExpensive: Boolean = true, val dismissedCostConfirms: ImmutableSet<String> = persistentSetOf() /* CostEstimate.confirmKey */,
                        val banglaDigits: Boolean = false, val onboardingDone: Boolean = false, val lastModelId: ModelId? = null,
                        val lastMode: Mode? = null, val recentSearches: ImmutableList<String> = persistentListOf() /* ≤ 10 */,
                        val lensLayout: LensLayout = LensLayout.Carousel)
sealed interface ReportTarget { data class Message(val id: String) : ReportTarget; data class Image(val id: String) : ReportTarget
                                data class Agent(val id: String) : ReportTarget; data class Conversation(val id: String) : ReportTarget }
enum class ReportReason { Harmful, Sexual, Hate, Violence, SelfHarm, Misinformation, Privacy, Other }
// Phase 3 (workspace)
enum class WorkspaceRole { Owner, Admin, Member }
data class Workspace(val id: String, val name: String, val kind: String /* personal|team */, val myRole: WorkspaceRole, val seatCount: Int, val seatLimit: Int)
data class WorkspaceMember(val userId: String, val displayName: String, val role: WorkspaceRole, val monthlyCapCredits: Credits?, val joinedAt: Instant)
data class WorkspaceInvite(val id: String, val token: String, val url: String, val workspaceName: String, val inviterName: String,
                           val role: WorkspaceRole, val expiresAt: Instant)
data class MaintenanceInfo(val message: String?, val until: Instant?)
data class ClientLimits(val maxPromptChars: Int, val maxAttachments: Int, val fileMaxBytes: Long, val fileMaxPages: Int, val allowedMimes: ImmutableSet<String>)
data class DocLimits(val maxBytes: Long, val maxPages: Int, val perDay: Int?, val allowedMimes: ImmutableSet<String>)
data class AgentLimits(val cap: Int, val maxKnowledgeFiles: Int, val maxStarters: Int, val allowedTiers: ImmutableSet<Tier>)
data class ClientUrls(val help: String, val terms: String, val privacy: String, val playListing: String, val accountDeletionWeb: String)
data class ClientConfig(val minSupportedVersion: Int, val latestVersion: Int, val maintenance: MaintenanceInfo?,
                        val flags: ImmutableMap<String, Boolean>, val limits: ClientLimits, val docLimits: DocLimits, val agentLimits: AgentLimits,
                        val billingMode: BillingMode, val hiddenGateways: ImmutableSet<PaymentGateway>,
                        val vatRateBps: Int /* 1500 = 15%; confirm D-04 */, val lowCreditThreshold: Float /* 0.10 */,
                        val weaveMax: Int /* 0 = Weave unavailable on plan */, val autoLens: Boolean, val workspaces: Boolean /* Phase 3 */,
                        val analyticsConsentDefault: Boolean, val imageStylePresets: ImmutableList<ImageStylePreset>, val urls: ClientUrls,
                        val etag: String?, val fetchedAt: Instant) { companion object { val Default: ClientConfig /* safe offline defaults */ } }
sealed interface AuthState { data object Unknown : AuthState; data object SignedOut : AuthState
                             data class SignedIn(val userId: String, val workspaceId: String) : AuthState
                             data class Limited(val userId: String, val workspaceId: String) : AuthState }  // signed in; integrity-limited risk tier
enum class OtpChannel { Sms, Email }
data class OtpChallenge(val challengeId: String, val channel: OtpChannel, val destinationMasked: String, val resendAfterSec: Int, val expiresAt: Instant)
enum class IntegrityAction(val wire: String) {            // wire = backend platform/integrity Action strings
    SignIn("sign_in"), OtpSend("otp_send"), FreeCredit("free_credit"), PaymentIntent("payment_intent"), SessionRefresh("refresh") }
@Serializable enum class SystemScreen { ForceUpdate, Maintenance, Restricted, Limited }   // rendered by :feature:settings
@Serializable enum class LibraryTab { Threads, Images, Files }
```

### 4.9 AppError (android/SPEC §5 members verbatim, each `: AppError` with a fixed `code`)
```kotlin
sealed interface AppError { val code: String
    data object Network : AppError { override val code = "client.network" }
    data object Timeout : AppError { override val code = "client.timeout" }
    data class Validation(val fields: Map<String, String>) : AppError { override val code = "validation.failed" }
    data object AuthExpired : AppError { override val code = "auth.expired" }
    data object AuthReuse : AppError { override val code = "auth.reuse_detected" }
    data class Otp(val locked: Boolean, val retryAfterSec: Int?) : AppError { override val code get() = if (locked) "auth.otp_locked" else "auth.otp_invalid" }
    data object IntegrityFailed : AppError { override val code = "integrity.failed" }
    data class PlanModelNotAllowed(val requiredPlan: String) : AppError { override val code = "plan.model_not_allowed" }
    data class PlanLimit(val limit: String) : AppError { override val code = "plan.limit_exceeded" }
    data class InsufficientCredits(val required: Credits, val available: Credits) : AppError { override val code = "credits.insufficient" }
    data object NotFound : AppError { override val code = "not_found" }
    data class Conflict(val kind: String) : AppError { override val code get() = "conflict.$kind" }
    data class ModerationBlocked(val category: String?) : AppError { override val code = "moderation.blocked" }
    data class RateLimited(val retryAfterSec: Int, val concurrency: Boolean) : AppError { override val code get() = if (concurrency) "concurrency_limited" else "rate_limited" }
    data object UpdateRequired : AppError { override val code = "app.update_required" }
    data object Maintenance : AppError { override val code = "maintenance" }
    data class ProviderUnavailable(val retryable: Boolean) : AppError { override val code = "provider.unavailable" }
    data class Unknown(override val code: String, val message: String?) : AppError
}
```

### 4.10 Backend code → AppError table (the mapper in `:core:network` must implement exactly this)

| Backend `code` (01 §6.4) | HTTP | AppError | Meta used |
|---|---|---|---|
| `validation.failed` | 400 | `Validation` | `errors{field:msg}` |
| `auth.invalid`, `auth.expired` | 401 | `AuthExpired` | — |
| `auth.reuse_detected` | 401 | `AuthReuse` | — |
| `auth.otp_invalid` / `auth.otp_locked` | 400 / 429 | `Otp(false, null)` / `Otp(true, Retry-After)` | `Retry-After` |
| `integrity.failed` | 403 | `IntegrityFailed` | — |
| `plan.model_not_allowed` | 403 | `PlanModelNotAllowed` | `required_plan` |
| `plan.limit_exceeded` | 403 | `PlanLimit` | `limit` |
| `credits.insufficient` | 402 | `InsufficientCredits` | `required_mc`, `available_mc` |
| `not_found` | 404 | `NotFound` | — |
| `conflict.idempotency` / `conflict.state` | 409 | `Conflict("idempotency"/"state")` | — |
| `moderation.blocked` | 422 | `ModerationBlocked` | `category` |
| `rate_limited` / `concurrency_limited` | 429 | `RateLimited(_, false/true)` | `Retry-After` (default 5) |
| `app.update_required` | 426 | `UpdateRequired` | — |
| `provider.unavailable`, `provider.timeout`, `overloaded` | 503 | `ProviderUnavailable(true)` | — |
| `maintenance` | 503 | `Maintenance` | — |
| *IOException / no response* | — | `Network` | — |
| *SocketTimeout / watchdog* | — | `Timeout` | — |
| *anything else* | any | `Unknown(code, detail)` | — |

## 5. UI composition
N/A.

## 6. Interactions & states
N/A. Status enums encode the states that features render (`MessageStatus`, `FileStatus`, `PaymentStatus`, `ImageJobState`).

## 7. Data & dependencies
Consumed by every module. API field mapping is done by `:core:network` / `:core:data` mappers. Wire names follow 01 §6 (snake_case), and Kotlin names are camelCase.

## 8. Accessibility & localization
- No user-visible strings live in this module.
- Enums map to string resources in `:core:ui` via exhaustive `when`.
- `MaintenanceInfo.message` and `Restriction` text come from the server, already localized (Accept-Language).

## 9. Performance
- All collections are `ImmutableList`/`ImmutableSet`/`ImmutableMap`.
- Classes are declared **stable** through the Compose stability configuration file (`ai.tthoron.core.model.**`, `kotlinx.datetime.*`) maintained by `build-logic`. There is no Compose dependency here.
- Value classes avoid boxing on hot paths (`Credits` arithmetic in the estimator).

## 10. Security & abuse
- No secrets or tokens are ever modeled here.
- `UserProfile` carries only **masked** phone and email (APP-SEC-18).
- `LocalFileRef.uri` is only a string, and resolution happens in `:core:data`.

## 11. Analytics
N/A. The event types live in `:core:analytics`.

## 12. Tests & acceptance checklist
- [ ] `OutcomeTest`: map/flatMap/onErr laws. Err short-circuits.
- [ ] `CreditsTest`: arithmetic, comparison, `whole` rounding (e.g., 1,234,567 mc → 1234.567).
- [ ] `AppErrorCodeTest`: every subtype's `code` matches the §4.10 table. The `when` over `AppError` is exhaustive (compile-time).
- [ ] `StreamEventTest`: synthesized events use `id = -1`. `lane` defaults to 0. `Delta.replace` defaults to false.
- [ ] `IntegrityActionTest`: `wire` values equal the backend strings `sign_in`, `otp_send`, `free_credit`, `payment_intent`, `refresh`.
- [ ] Module has no Android or Compose dependency (Gradle `tthoron.jvm.library` plugin; build fails otherwise).
- [ ] Every type listed in android/SPEC §5 exists with the fields above (API-dump check via the `binary-compatibility-validator` plugin).
