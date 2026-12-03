# :feature:weave — Implementation Spec

> Folder: `android/feature/weave/` · Parent: 00 §6.5 (Weave cost), 02 §6 (APP-PAT-04, APP-PAT-05), §7, §14 (step 7), §16 · API: 01 §4.6 (Weave), §6.2 (`/compare`, `/compare/{id}/keep`), §6.3 (`lane`) · Screens: APP-SCR-10 · Backlog: APP-204 · Status: Draft v0.1

## 1. Purpose & scope
- **Owns:**
  - The Weave flow: pick 2–3 lenses within the plan cap, show per-lane and total cost, confirm.
  - A **multiplexed stream** split into per-lane slices, shown as a swipeable card stack (tabs alternative).
  - Per-lane retry, Stop all, **Keep** (which continues the thread), and the leave-without-keep handling.
- **Does NOT own:**
  - Model metadata (`CatalogRepository`).
  - Stream transport and reattach (`:core:data`, `:core:network`).
  - Rendering the kept thread and its knots (`:feature:thread`).

## 2. Package & file layout
```
ai.tthoron.feature.weave/
  navigation/WeaveNavigation.kt     # weaveScreen(navigator) → WeaveRoute(conversationId?, prompt)
  WeaveViewModel.kt · WeaveContract.kt
  stream/LaneReducer.kt             # StreamEvent(lane) → LaneUi (pure)
  ui/WeaveScreen.kt · WeaveContent.kt
  ui/components/LanePicker.kt       # compact lens chips (≤ weaveMax) + "add" → in-screen mini list
  ui/components/LaneStack.kt        # HorizontalPager with stacked-card transform
  ui/components/LaneCard.kt         # model header + KAiResponse body + per-lane cost + Keep
  ui/components/LaneKnots.kt        # lane indicator (filled = visible, ring = streaming, × = failed)
  ui/components/LeaveSheet.kt
```

## 3. Public API
```kotlin
fun NavGraphBuilder.weaveScreen(navigator: AppNavigator)   // WeaveRoute
```

## 4. State model
```kotlin
@Immutable data class WeaveUiState(
    val prompt: String,
    val conversationId: ConversationId?,
    val phase: WeavePhase = WeavePhase.Picking,
    val weaveMax: Int,                                  // ClientConfig.weaveMax (Silver 2, Gold/Team 3, Bronze 0)
    val picks: ImmutableList<LanePickUi>,               // 2..weaveMax; modelId, name, glyph, locked, estimate
    val candidates: ImmutableList<LanePickUi>,          // unlocked models supporting Mode.Chat
    val total: CostEstimate?,                           // sum of lane estimates
    val confirmRequired: Boolean = true,                // Weave is always "expensive" unless the user opted out
    val compareId: String? = null,                      // from StreamEvent.Meta.parentId
    val visibleLane: Int = 0,
    val layout: WeaveLayout = WeaveLayout.Stack,        // Stack | Tabs (auto Tabs when touch exploration is on)
    val sheet: WeaveSheet? = null,                      // ConfirmCost | Leave | Upgrade | InsufficientCredits
)
enum class WeavePhase { Picking, Confirming, Streaming, Done, Keeping }
// Separate, sampled (33 ms) stream slice so chrome never recomposes per token:
val lanes: StateFlow<ImmutableList<LaneUi>>
@Immutable data class LaneUi(
    val lane: Int, val modelId: ModelId, val generationId: String?, val messageId: String?,
    val phase: StreamPhase,                             // reuse semantics of :feature:thread StreamPhase (own copy here)
    val blocks: ImmutableList<MdBlock>, val tail: MdBlock?,
    val credits: Credits?, val fallbackFrom: ModelId?, val error: ErrorUx?, val lastEventId: Long = 0,
)
sealed interface WeaveIntent {
    data class AddPick(val modelId: ModelId) : WeaveIntent; data class RemovePick(val modelId: ModelId) : WeaveIntent
    data object Start : WeaveIntent
    data class CostConfirmed(val accept: Boolean, val dontAskAgain: Boolean) : WeaveIntent
    data class LaneVisible(val lane: Int) : WeaveIntent
    data class RetryLane(val lane: Int) : WeaveIntent
    data object StopAll : WeaveIntent
    data class Keep(val lane: Int) : WeaveIntent
    data class LayoutChanged(val layout: WeaveLayout) : WeaveIntent
    data object BackPressed : WeaveIntent
    data class LeaveChoice(val choice: LeaveChoice) : WeaveIntent   // KeepVisible | LeaveAll | StopAndLeave | Stay
}
sealed interface WeaveEffect { data class Haptic(val kind: HapticKind) : WeaveEffect; data class Announce(val textRes: Int) : WeaveEffect }
```

**Phase machine:**
```
Picking ─Start→ (confirmRequired ? Confirming : Streaming)
Confirming ─accept→ Streaming ; ─decline→ Picking
Streaming ─all lanes terminal→ Done ;  Streaming|Done ─Keep(l)→ Keeping ─Ok(convId)→ navigate ThreadRoute(convId) (popUpTo WeaveRoute inclusive)
Back: Picking → pop ; Streaming → Leave sheet [Stop all & leave | Stay] ; Done (no keep) → Leave sheet [Keep visible | Leave all]
```

**Lane identity:** each lane's `Meta` carries `parentId` = the compare ID (used for Keep). `Delta(replace = true)` resets that lane's buffer. Client-synthesized events (`id = -1`) never advance a lane's `lastEventId`.

**Per-lane retry:** `MessageRepository.regenerate(lane.messageId, lane.modelId)` re-streams **only that lane** as a new sibling branch, and its events are re-tagged with the same `lane` index locally. If `messageId` is unknown (the lane failed before `Meta`), there is no per-lane retry: the Retry button is hidden and the card shows "Try another lens", which swaps that pick and restarts the whole Weave.

## 5. UI composition
- **Picking:**
  - The prompt preview (2 lines, expandable).
  - `LanePicker`: 2–3 `KChip`s, each showing a model glyph, name, and per-lane estimate. Add and remove chips are pulled from `candidates`.
  - Preselected: the thread's current lens, plus the top-quality unlocked model from a **different family**.
  - Total cost: `KStitchRing(progress = total.toHalo().fraction, size = 48.dp)` plus a credits label (`CreditsFormatter`). There is no separate halo component; `CostEstimate.toHalo()` comes from `:core:ui`. **Start** is a `KPrimaryButton`, the only accent. The screen root is `KScreen`.
- **Confirming:** `ConfirmCostChip` (`:core:ui`) shows the total range and "Don't ask again".
- **Streaming and Done:**
  - `LaneStack`: a `HorizontalPager` with a stacked-card transform. The visible card is full-size; neighbors are scaled to 0.94 and offset by 12 dp, all via `graphicsLayer {}`.
  - `LaneKnots` sit above the stack. Each card is a `KCard` (fold corner top-start, `surface`) with this content:
    - Header: model glyph, name, and a "via" fallback glyph.
    - Body: `KAiResponse` with its own Stitch Stream rule.
    - Footer: the lane's credits plus **Keep** (`KBrandButton`).
    - Failed lane: an error row with Retry or Try another lens.
  - A Stop-all `KIconButton` sits in the top bar while streaming.
- **Tabs layout:** `KSegmented` with one tab per model, above a single lane body. This is the accessibility alternative.
- **60-30-10:**
  - 60%: `canvas` and `surface` cards.
  - 30%: `brandSurface` top bar, `brand` knots and glyphs, and `KBrandButton` Keep.
  - 10%: marigold only on Start (Picking) and the live stitches (Streaming).

## 6. Interactions & states
- **Caps:**
  - `weaveMax < 2` (Bronze): open `UpgradeSheet` on entry and pop on dismiss.
  - Adding beyond `weaveMax` is disabled, with a caption showing the plan badge.
- **Insufficient credits:** checked locally before Start (`total.max > available`), with the server 402 as the final word. Opens `InsufficientCreditsSheet`, where "Cheaper lens" swaps the most expensive pick for the cheapest capable model.
- **Concurrency:** Weave consumes N slots. A 429 `concurrency_limited` shows the cooldown in the Start button, plus a hint.
- **Streaming:**
  - Swipe the stack, tap a knot, or use the tabs to change `visibleLane`.
  - Auto-follow within the visible card only.
  - A haptic fires when each lane completes (soft), and a stronger one when all lanes complete.
- **Lane error states** come from `AppError.toUx()`: `ProviderUnavailable` (Retry), `ModerationBlocked` (blocked card, no retry), and interrupted (Resume via `MessageRepository.resume(genId, lastEventId)`).
- **Keep:**
  1. `CompareRepository.keep(compareId, lane)` returns `Outcome<ConversationId>`.
  2. Navigate to `ThreadRoute(convId)`, replacing Weave in the back stack.
  3. The other lanes become **sibling branches** that the thread shows as a reopenable knot (APP-PAT-06).
  - Keeping a lane while others still stream: confirm in the `Leave` sheet ("Stop others & keep" / "Keep and let finish").
- **Offline:** Start is disabled, with an offline `KBanner`. Mid-stream drops are reattached per lane by the repository, and the lane shows `Reattaching`.

## 7. Data & dependencies
- `CompareRepository.weave(WeaveRequest(conversationId, prompt, modelIds))` and `keep`. API: `POST /v1/compare` (SSE, `lane` field) and `POST /v1/compare/{id}/keep`.
- `MessageRepository.regenerate`, `resume`, and `cancel` (per-lane generation IDs, used for Stop all).
- `CatalogRepository.models()`, `CostEstimator`, `WalletRepository.wallet()`.
- `ConfigRepository.config` (`ClientConfig.weaveMax`).
- `SettingsRepository` (cost-confirm opt-out: `"weave"` ∈ `UserSettings.dismissedCostConfirms`).
- `LensStore.lens(conversationId ?: "new")` for the preselect.
- `:core:ui`: `IncrementalMarkdown`, `ConfirmCostChip`, `UpgradeSheet`, `InsufficientCreditsSheet`.

## 8. Accessibility & localization
- **Lane card semantics:** "Answer 2 of 3, <model>, responding | complete | failed". Keep is labelled "Keep <model>'s answer".
- **Live region:** announces "All answers complete" once. Per-lane completions announce only for the visible lane.
- **Layout:** `Tabs` is used automatically when touch exploration is on. Knots are focusable buttons: "Show answer 3".
- At font scale ≥ 1.6, the stack transform is disabled and cards fill the width with plain paging.

## 9. Performance
- `LaneReducer` runs on `Default`. Each lane has its own tail-block parse, and the combined lane list is sampled to 33 ms. **Only the visible card plus one neighbor compose** (pager `beyondViewportPageCount = 1`). Off-screen lanes keep state in the ViewModel.
- Three concurrent streams on the low-end device: P95 frame < 16.6 ms. Memory delta < 25 MB vs. a single stream.

## 10. Security & abuse
- Cost is always shown before Start. Confirmation is on by default (APP-PAT-04). Each Start uses one idempotency key, owned by the repository.
- Start is disabled while streaming. Retry is throttled to once per 1 s per lane.
- Markdown safety follows APP-SEC-11, the same as Thread. Report on a lane is available via a card overflow menu, which uses `ReportSheet`.

## 11. Analytics
- `weave_start{n, tiers}`
- `weave_lane_done{lane, status, model_tier}`
- `weave_keep{lane, model_tier}`
- `weave_leave{choice}`
- `error_shown{code}`
- `paywall_view{source=weave_cap|weave_insufficient}`

## 12. Tests & acceptance checklist
- [ ] `LaneReducer`: interleaved events for 3 lanes route by `lane`. One lane erroring leaves the others streaming. Reattach doesn't duplicate.
- [ ] `WeaveViewModel`:
  - [ ] Preselect gives two different families.
  - [ ] The cap is enforced.
  - [ ] Bronze shows Upgrade on entry.
  - [ ] Total equals the sum of lane estimates.
  - [ ] Confirm opt-out persists.
  - [ ] Keep navigates and replaces the back stack.
  - [ ] The Back sheet varies by phase.
  - [ ] Stop all cancels every generation ID exactly once.
  - [ ] `RetryLane` calls `regenerate(messageId, modelId)`.
- [ ] MockWebServer multiplexed script (3 lanes, lane 2 fails mid-stream): the UI shows the lane 2 error with Retry while lanes 1 and 3 complete.
- [ ] Roborazzi: picking (2 and 3 lanes, cap reached), confirming, streaming, done, lane failed, tabs layout × light/dark × en/bn × font 1.0/2.0.
- [ ] Macrobenchmark: 3-lane stream at 60 tok/s per lane for 20 s within budget on the low-end device.
- [ ] ATF passes. A TalkBack script confirms "All answers complete" is announced once.
