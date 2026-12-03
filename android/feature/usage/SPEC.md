# :feature:usage — Implementation Spec

> Folder: `android/feature/usage/` · Parent: 02 §2.1, §5, §7, §10 · Product: 00 PRD-F34 · Screens: APP-SCR-18 (You hub), APP-SCR-23 (Usage) · Backlog: APP-113 · Status: Draft v0.1

## 1. Purpose and scope

**Owns:**
- The **You hub** (`YouRoute`): avatar and name, plan card, wallet mini-meter, 7-day usage sparkline, and entry rows (Wallet, Plans, Usage, Settings, Help).
- The **Usage** screen (`UsageRoute`): range chips, stacked bars by mode, a donut by model, top threads by spend, a stale flag, and an accessible data-table fallback.

**Does not own:**
- Wallet details (`:feature:wallet`).
- Plan changes (`:feature:plans`).
- Settings (`:feature:settings`).
- Chart primitives `KBarChart`, `KDonut`, `KSparkline` (`:core:designsystem` / `:core:ui`).

## 2. Package and file layout

```
ai.tthoron.feature.usage/
├── navigation/UsageNavigation.kt                  # youScreen(), usageScreen()
├── you/{YouContract, YouViewModel}.kt
├── you/ui/{YouScreen, YouContent}.kt + components/{ProfileHeader, PlanCardMini, WalletMiniMeter, HubRow}.kt
├── usage/{UsageContract, UsageViewModel, UsageChartMapper}.kt   # mapper: UsageSummary → chart models (pure)
└── usage/ui/{UsageScreen, UsageContent}.kt + components/{RangeChips, ModeStackedBars, ModelDonut, TopThreadsList, UsageDataTable, StaleCaption}.kt
```

## 3. Public API

```kotlin
fun NavGraphBuilder.youScreen(navigator: AppNavigator)     // YouRoute
fun NavGraphBuilder.usageScreen(navigator: AppNavigator)   // UsageRoute
```

`UsageSummary` (canonical in `:core:model` §4.8) provides:
- `byDay: List<DayBucket(day, byMode: Map<Mode, Credits>)>`
- `byModel: List<ModelShare(modelId, name, credits, requests)>`
- `topThreads: List<ThreadSpend(conversationId, title, mode, credits)>` (max 5)
- `totals: UsageTotals(credits, requests, images, inTokens, outTokens)`
- `stale: Boolean`, `generatedAt: Instant`

`UsageRange` = `Days7 | Days30 | Days90`. `UsageRepository.summary(range)` returns all groupings in one value. `:core:data` merges the `group_by=day` and `group_by=model` responses.

## 4. State model

```kotlin
// You hub
@Immutable data class YouUiState(val profile: ProfileHeaderUi? = null, val plan: PlanMiniUi? = null, val wallet: WalletMiniUi? = null,
    val spark: ImmutableList<Float> = persistentListOf(), val sparkLabel: String = "", val offline: Boolean = false)
sealed interface YouIntent { data object OpenWallet : YouIntent; data object OpenPlans : YouIntent; data object OpenUsage : YouIntent
    data object OpenSettings : YouIntent; data object OpenHelp : YouIntent; data object EditProfile : YouIntent }
sealed interface YouEffect { data class Navigate(val route: Any) : YouEffect; data class OpenUrl(val url: String) : YouEffect }

// Usage
@Immutable data class UsageUiState(
    val range: UsageRange = UsageRange.Days7,
    val totals: TotalsUi? = null,                                    // credits, requests, images (pre-formatted)
    val bars: ImmutableList<StackedBarUi> = persistentListOf(),       // one per day (Days90 → weekly buckets)
    val donut: ImmutableList<DonutSliceUi> = persistentListOf(),      // top 5 models + "Other"
    val topThreads: ImmutableList<ThreadSpendUi> = persistentListOf(),
    val showTable: Boolean = false,                                   // data-table fallback toggle
    val stale: Boolean = false, val generatedAt: String? = null,
    val loading: Boolean = true, val empty: Boolean = false, val offline: Boolean = false,
)
sealed interface UsageIntent { data class RangeSelected(val range: UsageRange) : UsageIntent; data object ToggleTable : UsageIntent
    data class ThreadTapped(val conversationId: String, val mode: Mode) : UsageIntent; data object Retry : UsageIntent }
sealed interface UsageEffect { data class Navigate(val route: Any) : UsageEffect }
```

`UsageChartMapper` (pure):
- Maps modes to **brand tonal steps plus pattern fills** (dots, hatch, solid). Mode is never shown by color alone.
- Days90 aggregates into 13 weekly bars.
- The donut collapses models beyond the top 5 into "Other".

## 5. UI composition (wireframe-agnostic)

> Screen roots (You, Usage) are `KScreen`. The mini meter uses `Wallet.toMeterSegments()` (`:core:ui`).

**You hub** (60/30/10):
- `ProfileHeader` on a `brandSurface` band: `KAvatar`, name, edit icon.
- `PlanCardMini` (`brandStrong`, fold top-start): plan name, renew date, "Plans" link.
- `WalletMiniMeter`: `KCreditMeter` compact, with the balance number.
- `KSparkline` for 7-day credits.
- `HubRow`s (icon + label + chevron) on canvas.
- The accent appears **only** in the meter fill when credits are low. This screen has no accent CTA.

**Usage** (60/30/≤10):
- `RangeChips` (`KChip` 7d / 30d / 90d).
- A totals row of three stat tiles (credits, requests, images).
- `ModeStackedBars` (`KBarChart`, brand tones and patterns, with a legend of mode glyphs).
- `ModelDonut` (`KDonut`) with a legend of model glyphs and names.
- `TopThreadsList` (rows with a mode glyph, title, and credits).
- `StaleCaption` (`inkMuted` + clock glyph: "Updated 5 min ago").
- A "Table" toggle icon in the top bar switches every chart to `UsageDataTable`.

## 6. Interactions and states

| Interaction / state | UI |
|---------------------|----|
| Tap bar or slice | Tooltip with the exact values (`KTooltip`). In TalkBack each bar or slice is focusable with its value. |
| Range change | Crossfade charts (240 ms; reduced motion means instant). The previous data stays visible until new data arrives, with no skeleton flash. |
| Top thread tap | Navigate to `ThreadRoute(conversationId, mode)`, or `DocsRoute` / `ImageStudioRoute` by mode |
| Loading (first) | Skeleton tiles and charts (shown after > 150 ms) |
| Empty (no usage in range) | Illustration + "Nothing used yet" + "Start a chat" |
| Stale (`summary.stale` or offline) | `StaleCaption` in `accentStrong`, with charts still shown. This is degradation level L3 (01 §11). |
| Error with no cache | `KErrorState` + Retry |

## 7. Data and dependencies

- `UsageRepository.summary(range)` (all groupings in one `UsageSummary`; see §3)
- `ProfileRepository.me()`, `BillingRepository.subscription()`, `WalletRepository.wallet()`, `CatalogRepository.plans()`
- **Endpoints:** `GET /v1/usage/summary?range=…&group_by=…` (served from the replica and `usage_daily`; up to 5 min stale by design), `GET /v1/me`, `GET /v1/credits/wallet`, `GET /v1/billing/subscription`
- **Help:** `navigator.openExternal(config.helpUrl)`

## 8. Accessibility and localization

- **Charts are never the only representation.** `UsageDataTable` (date × mode credits, model × credits) is one tap away, and its toggle state is remembered (`rememberSaveable`).
- Each bar's content description reads "12 Dec: Chat 30, Code 12, Image 0 credits". Each donut slice reads "Claude-family model, 42 percent, 1,240 credits".
- The sparkline is described by a summary only: "Last 7 days: 2,310 credits, highest on Tuesday".
- Patterns and glyphs distinguish modes (colorblind-safe). Contrast of chart fills against `canvas` is ≥ 3:1.
- Dates use the `bn` locale with Bangla digits where active. Week buckets are labelled "৩–৯ ডিসে".

## 9. Performance

- `UsageChartMapper` runs on `Dispatchers.Default`, and its outputs are `@Immutable`. The charts are canvas-drawn (`drawBehind`), so a tooltip change recomposes only the tooltip.
- The You hub composes from cached Room flows. The first frame has no network dependency (cold-start budget, 02 §16).
- Summary results are cached per range in memory for the VM lifetime. Switching back to a range shows instantly.

## 10. Security and abuse

- Read-only screens. Thread titles are user content and are rendered as plain text.
- No usage data is sent to analytics beyond event names and range.

## 11. Analytics

`you_view` · `usage_view{range}` · `usage_range_change{from,to}` · `usage_table_toggle{on}` · `usage_thread_open{mode}` · `error_shown{code}`

## 12. Tests and acceptance checklist

- [ ] `UsageChartMapper`: Days7 gives 7 bars, Days90 gives 13 weekly bars. The donut has ≤ 6 slices with "Other" summing the rest. Each mode maps to a unique pattern.
- [ ] VM: a range change keeps the previous data until the new data emits. A stale summary sets `stale = true` and formats `generatedAt`.
- [ ] VM: an empty summary sets `empty = true`. An error with no cache shows the error state. An error with cache keeps the charts and sets stale.
- [ ] Thread tap routes by mode.
- [ ] You hub: renders with the wallet low flag (accent meter) and with no subscription (Bronze).
- [ ] Screenshots: You hub (Bronze, Gold, low credits), Usage (7d, 30d, 90d, empty, stale, table mode), in light/dark × en/bn × font 1.0/2.0.
- [ ] TalkBack: each bar and slice is focusable with its full value. The table toggle is announced.
