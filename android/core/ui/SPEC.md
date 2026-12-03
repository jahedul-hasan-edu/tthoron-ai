# :core:ui — Implementation Spec

> Folder: `android/core/ui/` · Parent: 02 §9, §11, §12.2, §14, §16.3, §17 (APP-SEC-11) · Screens: shared by all · Backlog: APP-104, APP-114 · Status: Draft v0.1

## 1. Purpose & scope

**Owns:**
- The MVI base (`MviViewModel`, `CollectEffects`).
- `ErrorUx` and the single `AppError.toUx()` mapping.
- The **incremental markdown renderer** (`KMarkdown`), the **code highlighter**, and the charts (`KBarChart`, `KDonut`, `KSparkline` plus a data-table fallback).
- Shared stateless sheets: `ReportSheet`, `InsufficientCreditsSheet`, `UpgradeSheet`, `ConfirmCostChip`, `LinkConfirmSheet`.
- Shared document UI: `DocChip` (file chip with status ring), `DocSummaryCard`, and `CitationStitch` (a model-aware wrapper over `KCitationStitch`). Used by `:feature:thread` (Docs mode), `:feature:docs`, and `:feature:library`.
- Window-safety helpers: `SecureScreen {}` (FLAG_SECURE) and `Modifier.obscuredTouchGuard()` (tapjacking). They need no crypto and live here, so wallet, plans, auth, and thread can use them without `:core:security`.
- Formatters for BDT, credits, numbers, and relative time.
- Model→primitive mappers for design-system components, and the delayed-skeleton helper.

**Does NOT own:**
- Tokens and `K*` primitives (`:core:designsystem`).
- ViewModels of features.
- Repositories.
- Navigation.

**Dependencies:** `:core:common`, `:core:model`, `:core:designsystem`, `org.commonmark:commonmark` (+ `ext-gfm-tables`, `ext-gfm-strikethrough`, `ext-autolink`), `kotlinx-collections-immutable`, `lifecycle-runtime-compose`.

## 2. Package & file layout

```
ai.tthoron.core.ui/
  mvi/        MviViewModel.kt, CollectEffects.kt
  error/      ErrorUx.kt, AppErrorUx.kt (toUx), ErrorStateHost.kt
  markdown/   KMarkdown.kt, IncrementalMarkdown.kt, MdBlock.kt, MdRenderer.kt (→ AnnotatedString), MdStyle.kt, BlockCache.kt, SafeLinks.kt
  code/       CodeHighlighter.kt, Lexers.kt (per-language token rules), HighlightCache.kt
  chart/      KBarChart.kt, KDonut.kt, KSparkline.kt, ChartData.kt, KDataTable.kt
  sheet/      ReportSheet.kt, InsufficientCreditsSheet.kt, UpgradeSheet.kt, ConfirmCostChip.kt, LinkConfirmSheet.kt
  doc/        DocChip.kt, DocSummaryCard.kt, CitationStitch.kt
  window/     SecureScreen.kt (ref-counted FLAG_SECURE), ObscuredTouchGuard.kt, FindActivity.kt
  format/     BdtFormatter.kt, CreditsFormatter.kt, NumberFormats.kt, RelativeTime.kt
  mapper/     LensMappers.kt (ModelInfo→KLensCard/KLensBarState), WalletMappers.kt (Wallet→KMeterSegment), CapabilityMappers.kt
  util/       DelayedVisibility.kt, ImmutableExt.kt, StringRes.kt (UiText)
```

## 3. Public API

```kotlin
// MVI (canonical, android/README §5)
abstract class MviViewModel<S : Any, I : Any, E : Any>(initial: S) : ViewModel() {
    private val _state = MutableStateFlow(initial)
    val state: StateFlow<S> = _state.asStateFlow()
    private val _effects = Channel<E>(Channel.BUFFERED)
    val effects: Flow<E> = _effects.receiveAsFlow()
    abstract fun onIntent(intent: I)
    protected fun setState(reduce: S.() -> S) = _state.update(reduce)
    protected suspend fun emit(effect: E) = _effects.send(effect)
    protected fun emitAsync(effect: E) { viewModelScope.launch { _effects.send(effect) } }
}
@Composable fun <E> CollectEffects(effects: Flow<E>, onEffect: suspend (E) -> Unit)  // LaunchedEffect + repeatOnLifecycle(STARTED)

// Errors
sealed interface ErrorUx {
    data class CreditsSheet(val required: Credits, val available: Credits) : ErrorUx
    data class UpgradeSheet(val requiredPlan: String?, val limit: String?) : ErrorUx
    data class Cooldown(val seconds: Int, val concurrency: Boolean) : ErrorUx
    data class Blocked(val category: String?) : ErrorUx
    data class RetryChip(val suggestOtherLens: Boolean) : ErrorUx
    data object Reauth : ErrorUx; data object ForceUpdate : ErrorUx; data object Maintenance : ErrorUx
    data object LimitedMode : ErrorUx; data object Offline : ErrorUx
    data class FieldErrors(val fields: ImmutableMap<String, UiText>) : ErrorUx
    data class OtpState(val locked: Boolean, val retryAfterSec: Int?) : ErrorUx
    data class Inline(val title: UiText, val retryable: Boolean) : ErrorUx
}
fun AppError.toUx(): ErrorUx

// Markdown
@Stable class MarkdownState internal constructor(...) { val blocks: State<ImmutableList<MdBlock>> }
@Composable fun rememberMarkdownState(key: Any): MarkdownState
suspend fun MarkdownState.setText(full: String)        // for completed messages (one parse)
suspend fun MarkdownState.append(delta: String)        // streaming (tail-only reparse)
@Composable fun KMarkdown(state: MarkdownState, onLinkClick: (String) -> Unit, onCopyCode: (String) -> Unit, modifier: Modifier = Modifier,
    onCitationClick: (Int) -> Unit = {}, collapsedMaxBlocks: Int? = null, dataSaver: Boolean = false)
@Composable fun KMarkdownStatic(text: String, onLinkClick: (String) -> Unit, modifier: Modifier = Modifier)  // short texts (agent descriptions)

// Code
object CodeHighlighter { suspend fun highlight(code: String, language: String?, colors: KCodeColors): AnnotatedString }  // Dispatchers.Default

// Charts
@Immutable data class KBarStack(val label: String, val values: ImmutableList<Float>)
@Immutable data class KBarChartData(val series: ImmutableList<String>, val stacks: ImmutableList<KBarStack>, val format: (Float) -> String)
@Immutable data class KDonutSlice(val label: String, val value: Float)
@Composable fun KBarChart(data: KBarChartData, contentDescription: String, modifier: Modifier = Modifier, onStackSelected: ((Int) -> Unit)? = null)
@Composable fun KDonut(slices: ImmutableList<KDonutSlice>, centerLabel: String, centerValue: String, contentDescription: String, modifier: Modifier = Modifier)
@Composable fun KSparkline(points: ImmutableList<Float>, contentDescription: String, modifier: Modifier = Modifier, highlightLast: Boolean = true)
@Composable fun KDataTable(headers: ImmutableList<String>, rows: ImmutableList<ImmutableList<String>>, modifier: Modifier = Modifier)

// Shared stateless sheets (hosted with KSheet by the calling feature)
@Composable fun ReportSheet(target: ReportTarget, onSubmit: (ReportReason, String?) -> Unit, onDismiss: () -> Unit)
@Composable fun InsufficientCreditsSheet(required: Credits, available: Credits, cheaperModelName: String?, onTopUp: () -> Unit,
                                         onUpgrade: () -> Unit, onUseCheaper: (() -> Unit)?, onDismiss: () -> Unit)
@Immutable data class UpgradeUnlock(val icon: ImageVector, val label: UiText)
@Composable fun UpgradeSheet(requiredPlanName: String, unlocks: ImmutableList<UpgradeUnlock>, onUpgrade: () -> Unit, onDismiss: () -> Unit)
@Composable fun ConfirmCostChip(estimate: CostEstimate, onConfirm: () -> Unit, onDontAskAgain: () -> Unit, onCancel: () -> Unit, modifier: Modifier = Modifier)
@Composable fun LinkConfirmSheet(url: String, onOpen: () -> Unit, onCopy: () -> Unit, onDismiss: () -> Unit)

// Formatters (locale-aware; zone Asia/Dhaka)
object BdtFormatter { fun format(money: Money, locale: Locale, banglaDigits: Boolean = false): String }   // "৳1,449", bn "৳১,০০,০০০"
object CreditsFormatter { fun format(credits: Credits, locale: Locale): String }                           // <10 → one decimal, else integer
object RelativeTime { fun format(instant: Instant, now: Instant, locale: Locale): String }                  // "2 min", "গতকাল"
@Composable fun rememberDelayedVisible(loading: Boolean, delayMs: Long = 150): Boolean
sealed interface UiText { data class Res(@StringRes val id: Int, val args: List<Any> = emptyList()) : UiText; data class Raw(val value: String) : UiText }

// Documents (stateless; status ring = KStitchRing)
@Composable fun DocChip(file: FileRef, onClick: () -> Unit, onRemove: (() -> Unit)?, modifier: Modifier = Modifier)
@Composable fun DocSummaryCard(file: FileRef, summary: String, onAsk: () -> Unit, modifier: Modifier = Modifier)
@Composable fun CitationStitch(n: Int, page: Int?, onClick: () -> Unit)   // → host navigates to DocPreviewRoute(fileId, page)

// Window safety (APP-SEC-07, APP-SEC-10)
@Composable fun SecureScreen(hideOverlays: Boolean = true, content: @Composable () -> Unit)  // ref-counted FLAG_SECURE; API 31+ setHideOverlayWindows(true)
fun Modifier.obscuredTouchGuard(): Modifier          // filterTouchesWhenObscured on the control's view; drops obscured/partially-obscured MotionEvents

// Mappers
fun ModelInfo.toLensCard(lockLabel: String?): KLensCard
fun LensSelection.toLensBarState(model: ModelInfo, modeLabel: String): KLensBarState
fun Wallet.toMeterSegments(): ImmutableList<KMeterSegment>
fun Capability.toK(): KCapability
fun CostEstimate.toHalo(): CostHaloState
```

## 4. State model

### 4.1 `AppError.toUx()` (the only mapping in the app, 02 §9)

| AppError | ErrorUx | Host behavior (feature) |
|----------|---------|-------------------------|
| `InsufficientCredits(required, available)` | `CreditsSheet` | `InsufficientCreditsSheet` (Top up · Upgrade · Use cheaper lens). The draft is kept. |
| `PlanModelNotAllowed(requiredPlan)` | `UpgradeSheet(requiredPlan, null)` | `UpgradeSheet` |
| `PlanLimit(limit)` | `UpgradeSheet(null, limit)` | `UpgradeSheet` with the limit row highlighted |
| `RateLimited(sec, concurrency)` | `Cooldown(sec, concurrency)` | `SendButtonState.Cooldown`. Concurrency adds a "Stop current reply" action. |
| `ModerationBlocked(category)` | `Blocked(category)` | Inline blocked card (Shield icon, ≤ 6 words, policy link) |
| `ProviderUnavailable(retryable)` | `RetryChip(suggestOtherLens = true)` | Retry + "Try another lens" |
| `AuthExpired`, `AuthReuse` | `Reauth` | Sign-in sheet that preserves screen state. `AuthReuse` has already wiped data (network signal). |
| `UpdateRequired` | `ForceUpdate` | Navigate to `SystemRoute(ForceUpdate)` |
| `Maintenance` | `Maintenance` | Navigate to `SystemRoute(Maintenance)` |
| `IntegrityFailed` | `LimitedMode` | `KBanner(Limited)` |
| `Network`, `Timeout` | `Offline` / `Inline(retryable = true)` | Offline banner; queued sends show the Clock glyph |
| `Validation(fields)` | `FieldErrors` | Field-level errors |
| `Otp(locked, retryAfter)` | `OtpState` | OTP field error and cooldown ring |
| `NotFound` | `Inline("Not available", false)` | Empty or error state |
| `Conflict(kind)` | `Inline(…, false)` | Toast. Idempotency conflicts are silent (already done). |
| `Unknown(code, msg)` | `Inline(generic, true)` | Generic error with retry. `code` goes to the `error_shown` event. |

### 4.2 Markdown model

```kotlin
@Immutable sealed interface MdBlock { val key: Long /* stable: index<<32 | hash */
    data class Text(val key: Long, val text: AnnotatedString, val style: MdTextStyle /* P, H1-3, Quote, ListItem(depth, marker) */) : MdBlock
    data class Code(val key: Long, val code: String, val language: String?, val highlighted: AnnotatedString?, val closed: Boolean) : MdBlock
    data class Table(val key: Long, val header: ImmutableList<AnnotatedString>, val rows: ImmutableList<ImmutableList<AnnotatedString>>) : MdBlock
    data class Image(val key: Long, val url: String, val domain: String, val alt: String) : MdBlock   // never auto-loaded
    data class Rule(val key: Long) : MdBlock
}
```

## 5. UI composition

- **`KMarkdown`:**
  - A `Column` of blocks.
  - Text blocks render with `Text(AnnotatedString, style = KTheme.type.body)`. Text is selectable via `SelectionContainer`, scoped to each message.
  - Code renders as `KCodeBlock`.
  - Tables use a horizontally scrollable grid on `surfaceSunken`.
  - Images render as a tap-to-load placeholder showing the alt text and **domain**.
  - Citations `[n]` are detected by regex in text and rendered as `KCitationStitch` inline (`InlineTextContent`).
- **Charts** are drawn on a Canvas with the `KChartPalette` from the design system:
  - Series 1 is brand, series 2 is accent, series 3–4 are brand tints. A 5th series and beyond collapse into "Other".
  - Axes use `inkMuted` captions. There are no gridlines beyond the baseline.
- **Sheets:**
  - `InsufficientCreditsSheet`: three large icon tiles (Wallet, Plan, Lens) with ≤ 2-word labels, and the balance shown as a `KCreditMeter`.
  - `ReportSheet`: category icons in a grid, an optional note (≤ 500 characters), and send.
  - `ConfirmCostChip`: inline chip "≈ N credits · Confirm · Don't ask again".
  - `LinkConfirmSheet`: the **full registrable domain** in title style, the full URL in caption, then Open · Copy.
- **`SecureScreen`:**
  - A `DisposableEffect` with **ref-counting** (`LocalSecureCount`), so a nested secure screen leaving doesn't clear the flag early.
  - Sets `FLAG_SECURE`. On API 31+ it also calls `window.setHideOverlayWindows(true)`; `:app` declares `HIDE_OVERLAY_WINDOWS`.
  - Used on: OTP and Sign-in, Checkout, Payment result, Security, Privacy & data (delete flow), BYOK (Phase 3).
- **`obscuredTouchGuard`:** used on Pay, Confirm delete account, Revoke all, Sign out everywhere, Remove member and Leave workspace.

## 6. Interactions & states

- **Skeletons:** `rememberDelayedVisible(loading)` shows `KStitchSkeleton` only if loading lasts > 150 ms, to avoid flashes.
- **Links:**
  - A tap calls `onLinkClick(url)`. The host shows `LinkConfirmSheet`.
  - `SafeLinks.normalize(url)` rejects any scheme other than `http`/`https`. `javascript:`, `intent:`, `file:`, and `content:` are rendered as plain text.
  - The domain is extracted with IDN → punycode shown when it is mixed-script (anti-homograph).
- **Remote images:** tapping the placeholder loads the image through Coil in the host. With `dataSaver`, it stays a placeholder until tapped again.
- **Code blocks:** copy (with a haptic confirm), toggle wrap, expand full-screen (handled by the host). Blocks over 30 lines are collapsed with "expand".
- **Charts:** tapping a stack selects it and shows the value tooltip. A "Show as table" toggle renders `KDataTable`.

## 7. Data & dependencies

N/A for repositories. This module consumes `:core:model` types (`AppError`, `Credits`, `Money`, `CostEstimate`, `ReportTarget`, `ReportReason`, `ModelInfo`, `LensSelection`, `Wallet`, `Capability`, `FileRef`, `FileStatus`) **by name**.

## 8. Accessibility & localization

- `KMarkdown`:
  - Headings get `semantics { heading() }`.
  - Lists announce their position.
  - Code blocks have the description "Code, <language>, N lines" and a "Copy code" custom action.
  - Citations: "Source n, page p".
- Charts expose a `contentDescription` summary (e.g., "Last 7 days, 1,240 credits, highest Tuesday") and the table alternative.
- **Formatters:**
  - `BdtFormatter`: bn uses `android.icu.text.DecimalFormat("#,##,##0")` (lakh grouping) with Bengali digits when `banglaDigits`. en uses `#,##0`. The ৳ prefix has no space.
  - `CreditsFormatter`: values under 10 show one decimal (`4.5`), otherwise integers with grouping.
  - `RelativeTime`: `android.icu.text.RelativeDateTimeFormatter` in Asia/Dhaka. Under 1 min shows "now". Under 1 h shows "N min". Today shows a time. Yesterday shows "Yesterday"/"গতকাল". Then a date.
- Bangla text in markdown: no hyphenation, `LineBreak.Paragraph`, and combining marks are never split across spans (span boundaries are snapped to grapheme clusters via `BreakIterator`).

## 9. Performance

- **Incremental parse (02 §16.3):**
  1. `IncrementalMarkdown` keeps `stableEnd`, the offset after the last **closed** top-level block. A blank line ends a block unless it is inside an open fence.
  2. `append(delta)` re-parses **only** `text[stableEnd..]` with CommonMark on `Dispatchers.Default`.
  3. Closed blocks are frozen and cached in `BlockCache` (LRU 512) keyed by `hash(text slice) xor kind`. Their `AnnotatedString`s are reused.
  4. Output is an `ImmutableList<MdBlock>` that keeps the same instance for unchanged blocks, so `key(block.key)` lets Compose skip them.
  5. Each parse is wrapped in `trace("Markdown.parse") { … }` (androidx.tracing). `:benchmark` reads this section.
- **Throughput target:** ≤ 2 ms per `append` for a 4 KB tail on a low-end device. If the tail exceeds 8 KB (huge paragraph), it is force-closed as a paragraph.
- **Highlighter:**
  - Regex-free, hand-written lexers (state machines) for 17 languages: kotlin, java, python, js, ts, go, rust, c, cpp, csharp, swift, sql, json, yaml, bash, html/xml, css.
  - It runs when a fence **closes**. While a fence is open, the code renders as plain mono text.
  - Cap: 2,000 lines highlighted, the rest plain.
  - `HighlightCache` is an LRU of 128 entries keyed by code hash and language.
- Charts: points are precomputed in `remember(data)` and drawn in the draw phase. No recomposition on selection animation (an animated value is read in the draw scope).
- Sheets and the MVI base allocate nothing per frame. `CollectEffects` uses a single `LaunchedEffect`.

## 10. Security & abuse

- **APP-SEC-11:**
  - No HTML rendering: `HtmlBlock` and `HtmlInline` nodes are rendered as literal text.
  - No auto-loading of remote images.
  - Links only open after confirmation.
  - The autolink extension is limited to `http`/`https`.
- The markdown parser enforces a max nesting depth of 16 and a max document size of 512 KB per message (beyond that, plain text plus "show more"), as DoS protection against adversarial output.
- `ReportSheet` keeps the note text local until submit and never logs it.

## 11. Analytics

- `ErrorStateHost` fires `error_shown{code}` once per distinct error instance through `:core:analytics`. That is the only analytics call in this module.
- `ReportSheet` submit is tracked by the calling feature (`report_submit`).

## 12. Tests & acceptance checklist

- [ ] `AppError.toUx()` has a unit test per row of §4.1. Adding a new `AppError` subtype fails compilation (exhaustive `when`).
- [ ] `MviViewModel`: state updates are atomic under concurrent `setState` (100 coroutines), effects are delivered exactly once, and none are lost across a configuration change.
- [ ] Incremental markdown: streaming the fixture corpus (40 docs incl. tables, nested lists, fences, Bangla) chunk-by-chunk yields the **same blocks** as a single full parse.
- [ ] Unchanged blocks keep referential identity across `append` (`===`), proven by a test.
- [ ] `append` p95 ≤ 2 ms on the benchmark device (microbenchmark module).
- [ ] Unsafe links (`javascript:`, `intent:`, `file:`, data URIs) render as text. Mixed-script domains show punycode in `LinkConfirmSheet`.
- [ ] Remote images are never requested before a tap (MockWebServer asserts zero requests).
- [ ] Highlighter: golden token outputs per language. A 10k-line input highlights the first 2,000 lines and returns in ≤ 150 ms.
- [ ] `BdtFormatter`: `Money(100_000_00)` gives `৳1,00,000` (bn, Latin digits), `৳১,০০,০০০` (bn digits), and `৳100,000` (en).
- [ ] `RelativeTime` fixtures for en and bn across minute, hour, yesterday, and date boundaries in Asia/Dhaka.
- [ ] Roborazzi: every sheet and chart in light/dark × en/bn × font 1.0/2.0.
- [ ] `rememberDelayedVisible`: loading that finishes in under 150 ms never shows a skeleton.
- [ ] `SecureScreen` ref-counting: nested A(B) with B leaving keeps FLAG_SECURE until A leaves (instrumented).
- [ ] `obscuredTouchGuard`: with an overlay test helper active, taps are ignored. On API 31+, overlays are hidden while a `SecureScreen` is composed.
- [ ] `DocChip`, `DocSummaryCard`, `CitationStitch`: Roborazzi for every `FileStatus` (incl. `Pending`, `Rejected`), light/dark × en/bn.
