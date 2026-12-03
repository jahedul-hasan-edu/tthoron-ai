# :core:analytics — Implementation Spec

> Folder: `android/core/analytics/` · Parent: 02 §21, §17 (APP-SEC-18), 01 §6.2 (`POST /events`) · Backlog: APP-117 · Status: Draft v0.1

## 1. Purpose & scope

**Owns:**
- The typed **event taxonomy** (`AnalyticsEvent`). It is the only way to log product events.
- The consent gate.
- In-memory batching and flushing to `POST /v1/events`.
- Crashlytics configuration and **scrubbing**.
- The release log tree.

**Does NOT own:**
- The HTTP call itself: `EventSink` is implemented in `:core:data` and uses the generated API.
- Consent UI (`:feature:settings`, `:feature:onboarding`).
- Server-side analytics.

**Dependencies:** `:core:common`, `:core:model`, Firebase Crashlytics, `lifecycle-process`, WorkManager (flush on background).

## 2. Package & file layout

```
ai.tthoron.core.analytics/
  Analytics.kt          interface + AnalyticsImpl (consent-gated)
  AnalyticsEvent.kt     sealed hierarchy (§4)
  AnalyticsValue.kt     typed values (no free strings)
  CommonProps.kt        app_version, os_api, device_class, locale, network_type, session_id
  Batcher.kt            ring buffer + flush policy
  EventSink.kt          interface (impl :core:data → POST /v1/events)
  FlushWorker.kt        WorkManager one-off for background flush
  Consent.kt            ConsentState provider (from UserSettings)
  crash/  CrashReporter.kt, Scrubber.kt, ReleaseLogTree.kt
```

## 3. Public API

```kotlin
interface Analytics { fun track(event: AnalyticsEvent) }            // non-blocking, safe from any thread
interface EventSink { suspend fun send(batch: EventBatch): Outcome<Unit> }
interface ConsentSource { val analyticsEnabled: StateFlow<Boolean>; val crashReportingEnabled: StateFlow<Boolean> }
interface CrashReporter { fun recordNonFatal(t: Throwable, where: String); fun setScreen(routeName: String) }
@Serializable data class EventBatch(val sessionId: String, val sentAt: Long, val common: Map<String, AnalyticsValue>, val events: List<WireEvent>)
@Serializable data class WireEvent(val name: String, val ts: Long, val params: Map<String, AnalyticsValue>)
@Serializable sealed interface AnalyticsValue { @JvmInline value class Num(val v: Long) : AnalyticsValue
    @JvmInline value class Bool(val v: Boolean) : AnalyticsValue; @JvmInline value class Enum(val v: String) : AnalyticsValue /* only from AnalyticsEnum */ }
interface AnalyticsEnum { val wire: String }                         // enums implement this; free text is impossible by type
```

## 4. State model

### 4.1 Taxonomy (02 §21). **No content, IDs, or free text, only enums, numbers, and booleans.**

```kotlin
sealed class AnalyticsEvent(val name: String) { abstract val params: Map<String, AnalyticsValue>
  data object AppOpen : AnalyticsEvent("app_open")
  data class OnboardingStep(val step: Int) : AnalyticsEvent("onboarding_step")
  data class SignInStart(val method: SignInMethod) : AnalyticsEvent("sign_in_start")
  data class SignInSuccess(val method: SignInMethod) : AnalyticsEvent("sign_in_success")
  data class SignInFail(val method: SignInMethod, val code: ErrorCodeEnum) : AnalyticsEvent("sign_in_fail")
  data class MessageSend(val mode: ModeEnum, val tier: TierEnum) : AnalyticsEvent("message_send")
  data class StreamTtftClient(val ms: Long, val tier: TierEnum) : AnalyticsEvent("stream_ttft_client_ms")
  data class StreamReattach(val success: Boolean, val attempts: Int) : AnalyticsEvent("stream_reattach")
  data class LensChange(val fromTier: TierEnum, val toTier: TierEnum) : AnalyticsEvent("lens_change")
  data class WeaveStart(val lanes: Int) : AnalyticsEvent("weave_start")
  data class ImageGenerate(val count: Int, val aspect: AspectEnum) : AnalyticsEvent("image_generate")
  data class DocUpload(val mimeClass: MimeClass, val sizeBucket: SizeBucket) : AnalyticsEvent("doc_upload")
  data object AgentCreate : AnalyticsEvent("agent_create")
  data class PaywallView(val source: PaywallSource) : AnalyticsEvent("paywall_view")
  data class CheckoutStart(val gateway: GatewayEnum) : AnalyticsEvent("checkout_start")
  data class CheckoutSuccess(val gateway: GatewayEnum) : AnalyticsEvent("checkout_success")
  data class CheckoutFail(val gateway: GatewayEnum, val code: ErrorCodeEnum) : AnalyticsEvent("checkout_fail")
  data class CheckoutPending(val gateway: GatewayEnum) : AnalyticsEvent("checkout_pending")
  data class ReportSubmit(val targetType: ReportTargetType) : AnalyticsEvent("report_submit")
  data class ErrorShown(val code: ErrorCodeEnum) : AnalyticsEvent("error_shown")
  // ── feature events added in reconciliation (02 §21); params are enums/buckets only, never content ──
  data class ImageView(val action: ImageActionEnum /* open|save|share|remix|variations|delete */) : AnalyticsEvent("image_action")
  data class DocSummarize(val source: DocSourceEnum /* manager|thread */) : AnalyticsEvent("doc_summarize")
  data class CitationOpen(val hasPageRender: Boolean) : AnalyticsEvent("citation_open")
  data class LibraryView(val tab: LibraryTabEnum) : AnalyticsEvent("library_view")
  data class LibrarySearch(val tab: LibraryTabEnum, val hasQuery: Boolean) : AnalyticsEvent("library_search")
  data class LibraryFilter(val tab: LibraryTabEnum, val filter: LibraryFilterEnum) : AnalyticsEvent("library_filter")
  data class LibraryBulkAction(val action: BulkActionEnum, val countBucket: CountBucket) : AnalyticsEvent("library_bulk_action")
  data class LibraryUndo(val action: BulkActionEnum) : AnalyticsEvent("library_undo")
  data class AgentBuilderStep(val step: Int) : AnalyticsEvent("agent_builder_step")
  data class AgentPublish(val visibility: VisibilityEnum, val toolCount: Int) : AnalyticsEvent("agent_publish")
  data class PlanChange(val stage: PlanChangeStage /* start|success|fail */, val direction: PlanDirection) : AnalyticsEvent("plan_change")
  data object SubscriptionCancel : AnalyticsEvent("subscription_cancel")
  data object InvoiceOpen : AnalyticsEvent("invoice_open")
  data class UsageView(val range: UsageRangeEnum) : AnalyticsEvent("usage_view")
  data class SettingsChange(val key: SettingKeyEnum) : AnalyticsEvent("settings_change")      // never the value for sensitive keys
  data class AppLockToggle(val on: Boolean) : AnalyticsEvent("app_lock_toggle")
  data class SessionRevoke(val current: Boolean) : AnalyticsEvent("session_revoke")
  data object SessionRevokeAll : AnalyticsEvent("session_revoke_all")
  data class AccountDeleteStep(val step: DeleteStepEnum) : AnalyticsEvent("account_delete_step")
  data class AccountDeleteResult(val result: ResultEnum) : AnalyticsEvent("account_delete_result")
  data class SystemScreenView(val kind: SystemScreenEnum) : AnalyticsEvent("system_screen_view")
  data class WorkspaceAction(val action: WorkspaceActionEnum /* switch|invite_create|role_change|cap_set|remove|leave */) : AnalyticsEvent("workspace_action")
  data class InviteAccept(val result: ResultEnum) : AnalyticsEvent("invite_accept")
  data class WeaveKeep(val lane: Int, val tier: TierEnum) : AnalyticsEvent("weave_keep")
  data class WeaveLeave(val choice: WeaveLeaveEnum) : AnalyticsEvent("weave_leave")
}
```

**Enums:**
- `SignInMethod`: phone, google, email.
- `ModeEnum`: chat, write, code, image, docs, agent.
- `TierEnum`: lite, standard, frontier.
- `AspectEnum`: 1x1, 4x5, 16x9, 9x16.
- `MimeClass`: pdf, docx, text, csv, image, other.
- `SizeBucket`: lt1mb, 1to10mb, gt10mb.
- `PaywallSource`: lens_lock, credits_sheet, wallet, you, limit.
- `GatewayEnum`: bkash, nagad, sslcommerz, play.
- `ReportTargetType`: message, image, agent.
- `ErrorCodeEnum`: the 01 §6.4 codes plus `network`, `timeout`, `unknown`. Unmapped codes become `unknown`.

### 4.2 Common props (per batch)
`app_version`, `os_api`, `device_class` (low < 4 GB RAM, mid < 8 GB, high), `locale` (en|bn), `network_type` (wifi|cell|none), `flavor`, `session_id` (random UUIDv7 per process start, **never** the user ID).

### 4.3 Batcher
- Ring buffer of capacity 500. On overflow the oldest are dropped and counted.
- **Flush when any of these happens:**
  - The buffer reaches 50 events.
  - 60 s have passed since the oldest unsent event.
  - `ProcessLifecycleOwner` `ON_STOP` (enqueues `FlushWorker` with the serialized batch, ≤ 10 KB).
- Respects the server `events` rate class: at least 10 s between flushes (≤ 6 per minute).
- **Failure handling:**
  - 2xx: done.
  - 4xx: drop the batch.
  - 5xx/IOException: keep it in memory and retry with backoff (10 s, 30 s, 90 s), then drop. Analytics is **lossy by design**.

## 5. UI composition

N/A.

## 6. Interactions & states

- **Consent:**
  - `analyticsEnabled = false` → `track()` is a **no-op at the source**. Nothing is buffered or sent, and the buffer is cleared when consent flips to false.
  - The default comes from the onboarding privacy choice (02 §21). Until the user chooses: off.
- **Crash reporting:**
  - `crashReportingEnabled` defaults to on and can be changed in Privacy & data. It maps to `FirebaseCrashlytics.setCrashlyticsCollectionEnabled`.
  - This needs legal confirmation (D-03 / APP-D4).
- **Scrubbing (APP-SEC-18):**
  - Applies to `recordNonFatal`, custom keys, logs, and breadcrumbs.
  - **Never call** `setUserId`.
  - Custom keys are allowlisted: `route`, `flavor`, `build`, `device_class`.
  - `setScreen(routeName)` uses the route class's simple name only (e.g., `ThreadRoute`), never its arguments.
  - **`Scrubber.clean(message)` redacts:**
    - JWT-shaped strings (`eyJ…\.…\.…`).
    - Bearer tokens.
    - Emails.
    - Phone numbers (`\+?880\d{8,11}` and other ≥ 8-digit runs).
    - 6-digit OTP-like codes.
    - UUIDs → `<id>`.
    - URL query strings → `?<redacted>`.
    - Anything after 200 characters.
  - Exception messages are scrubbed through a wrapping `ScrubbedThrowable` that keeps the class name and stack trace.
- **Release log tree:**
  - `ReleaseLogTree` drops `VERBOSE`/`DEBUG`/`INFO`.
  - `WARN`/`ERROR` become Crashlytics breadcrumbs **after** scrubbing.
  - No `Log.*` calls in release (detekt rule).

## 7. Data & dependencies

- `EventSink` (`:core:data`) → `POST /v1/events` with `EventBatch` (01 §6.2, `events` rate class).
- `ConsentSource` (`:core:data`) reads `UserSettings` from `SettingsRepository`.
- Features depend on `:core:analytics` (API only) and call `Analytics.track(...)` from ViewModels, never from composables directly. `error_shown` comes from `:core:ui`'s `ErrorStateHost`.

## 8. Accessibility & localization

N/A. Only the locale is reported as `en|bn`.

## 9. Performance

- `track()` is O(1): it enqueues into a lock-free `ArrayDeque` guarded by a single `Mutex` on the analytics dispatcher (`Dispatchers.Default.limitedParallelism(1)`). There is no I/O on the caller's thread.
- Serialization uses kotlinx.serialization with pre-built serializers. A full batch is ≤ 10 KB.
- Zero work when consent is off.

## 10. Security & abuse

- APP-SEC-18 scrubbing as above. The type system prevents free-text parameters (`AnalyticsValue` has no string constructor except through `AnalyticsEnum`).
- `session_id` rotates every process. There is no device-stable ID in analytics (the backend links events to a user only through the authenticated request).
- The SDK list feeds the Play Data safety form: Crashlytics (diagnostics) and first-party events (app interactions). It is maintained in `docs/` by release engineering.

## 11. Analytics

This module is the analytics implementation. The taxonomy is §4.1. Adding an event requires updating 02 §21 in the same PR.

## 12. Tests & acceptance checklist

- [ ] A compile-time guarantee that there is no free-text parameter: `AnalyticsValue.Enum` is only constructible from `AnalyticsEnum` (internal constructor plus extension). The test file confirms raw string construction doesn't compile (documented negative test).
- [ ] Consent off → 100 `track()` calls produce 0 sink calls and 0 buffered events. Flipping to off clears the buffer.
- [ ] Flush triggers: 50 events, 60 s (virtual time), and `ON_STOP`. The rate limit keeps flushes ≥ 10 s apart.
- [ ] Retry: 503 is retried 3 times and then dropped. 400 is dropped immediately.
- [ ] Scrubber fixtures: JWT, bearer, email, BD phone, OTP, UUID, and URL query are all redacted. Messages over 200 characters are truncated.
- [ ] `setUserId` is never called (detekt forbidden-call rule). Custom keys outside the allowlist throw in debug.
- [ ] Every event in 02 §21 exists in `AnalyticsEvent` with a matching wire `name` (a snapshot test of the name list).
