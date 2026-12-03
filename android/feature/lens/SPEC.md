# :feature:lens — Implementation Spec

> Folder: `android/feature/lens/` · Parent: 02 §2, §3.6, §4 (#2 progressive disclosure), §6 (APP-PAT-02), §7 · API: 01 §4.4 (`GET /v1/models`) · Screens: APP-SCR-08 · Backlog: APP-105 · Status: Draft v0.1

## 1. Purpose & scope
- **Owns:**
  - The **Model Lens sheet**: `LensRoute(lensKey, mode)` registered as a `dialog<LensRoute>` destination and rendered with `KSheetSurface` hosting `KModelLensSheet`.
  - Tier groups, a snapping carousel with a list alternative, model cards (glyph, mini-bars, badges), locks leading to upgrade, degraded badges, the mode segmented control, and **Tune**.
  - Committing the choice to `LensStore`.
- **Does NOT own:**
  - The Lens bar and the mode swipe (`:feature:thread`).
  - Plan purchase (`PlansRoute`).
  - The model catalog (`CatalogRepository`).
  - Cost estimation (`CostEstimator`, used only for the per-card hint).

## 2. Package & file layout
```
ai.tthoron.feature.lens/
  navigation/LensNavigation.kt      # lensSheet(navigator): dialog<LensRoute>(DialogProperties(usePlatformDefaultWidth = false, decorFitsSystemWindows = false))
  ui/LensSheet.kt                   # stateful
  ui/LensContent.kt                 # stateless: handle · mode segmented · tier tabs · carousel|list · Use · Tune
  ui/components/ModelLensCard.kt    # KModelGlyph + name + KCapabilityBadge row + 3 mini-bars + lock/degraded overlay
  ui/components/MiniBars.kt         # speed · quality · cost (1..5)
  ui/components/TunePanel.kt        # temperature · length · custom instructions
  LensViewModel.kt · LensContract.kt
```

## 3. Public API
```kotlin
fun NavGraphBuilder.lensSheet(navigator: AppNavigator)   // registers LensRoute as a dialog destination
```
- **Contract with callers:** a caller seeds `LensStore.set(lensKey, current)` (optional) and navigates to `LensRoute(lensKey, mode)`.
- On commit, this feature writes `LensStore.set(lensKey, LensSelection(modelId, mode, tune))` and pops itself.
- Dismissing without a change writes nothing. Callers observe the change with `LensStore.lens(key)`.

## 4. State model
```kotlin
@Immutable data class LensUiState(
    val lensKey: String,
    val mode: Mode,
    val allowedModes: ImmutableList<Mode>,                 // Agent only if key's thread is agent-bound (passed via mode == Agent)
    val tiers: ImmutableList<TierGroupUi>,                 // Lite, Standard, Frontier — only models supporting `mode`, status != Disabled
    val focusedTier: Tier,
    val focusedModelId: ModelId?,                          // carousel center / list focus
    val selectedModelId: ModelId,                          // current LensStore value
    val layout: LensLayout = LensLayout.Carousel,          // :core:model LensLayout; persisted in UserSettings.lensLayout; auto List when touch exploration is on
    val tune: TuneUi,
    val tuneExpanded: Boolean = false,
    val autoLensAvailable: Boolean = false,                // ClientConfig flag (P2)
    val loading: Boolean = true,
)
@Immutable data class TierGroupUi(val tier: Tier, val models: ImmutableList<ModelCardUi>)
@Immutable data class ModelCardUi(
    val id: ModelId, val name: String, val family: String, val tier: Tier,
    val speed: Int, val quality: Int, val costLevel: Int,  // 1..5 → MiniBars
    val badges: ImmutableList<Capability>,                 // vision, files, code, reasoning, images, bangla
    val degraded: Boolean, val locked: Boolean, val requiredPlanId: String?,  // cheapest Plan whose tiers include `tier`
    val typicalReply: Credits?,                            // CostEstimator hint for a typical reply in `mode`
)
@Immutable data class TuneUi(val creativity: Float /*0..1 → temperature*/, val length: ReplyLength /*:core:model Short|Medium|Long → Tune.length*/,
                             val instructions: String /*≤ 1500 chars*/, val dirty: Boolean)
// Mode.Image IS listed in the segmented control. Choosing it commits the lens; the caller (Thread) then replace-navigates to ImageStudioRoute.
sealed interface LensIntent {
    data class ModeChanged(val mode: Mode) : LensIntent
    data class TierChanged(val tier: Tier) : LensIntent
    data class Focused(val id: ModelId) : LensIntent                 // carousel snap / list focus
    data class Use(val id: ModelId) : LensIntent                     // tap card or primary "Use"
    data class LayoutChanged(val layout: LensLayout) : LensIntent
    data object ToggleTune : LensIntent
    data class TuneChanged(val tune: TuneUi) : LensIntent
    data object ResetTune : LensIntent
    data class ShowRates(val id: ModelId) : LensIntent               // long-press → rates popover
    data object Dismiss : LensIntent
}
sealed interface LensEffect {
    data class Haptic(val kind: HapticKind) : LensEffect             // Tick on snap, Confirm on Use
    data class ShowUpgrade(val requiredPlanId: String) : LensEffect  // :core:ui UpgradeSheet → PlansRoute("lens")
    data object Close : LensEffect
}
```
**Commit rules (`Use`):**
- Locked → `ShowUpgrade`, with no write.
- Degraded → allowed, and the card shows a degraded badge.
- Otherwise → `LensStore.set(key, LensSelection(id, mode, tune.toTune()))`, then `Haptic(Confirm)`, then `Close`.
- **Mode change inside the sheet** re-filters the tiers. If the selected model doesn't support the new mode, the focus moves to the first unlocked model in the same tier, or else the cheapest tier available.
- **Tune changes** are committed together with `Use`. "Done" in an expanded Tune panel commits with the currently selected model.

## 5. UI composition
- The sheet is a full-width `KSheetSurface` (nav dialog destination) with a handle, a `surface` background, and a scrim. Maximum height 90%. Test tag `lens_sheet`. Content is `KModelLensSheet(groups, selectedId, onSelect, onLockedClick, onTune, modeSegments)`, where `groups` are built with `ModelInfo.toLensCard(lockLabel)` and `Capability.toK()` from `:core:ui` (the design system takes primitives only). Content order:
  1. Mode `KSegmented`, icon-first.
  2. Tier tabs: Lite · Standard · Frontier as `KChip` filters.
  3. Model area: a **snapping carousel** (`LazyRow` with `rememberSnapFlingBehavior`, cards ~72% width, neighbors peeking) or a **list** (`LazyColumn` rows). A layout toggle `KIconButton` sits in the sheet header.
  4. **Use**: `KPrimaryButton`, the only accent, labelled with the focused model.
  5. "Tune" disclosure row (`KGhostButton` with chevron) opens `TunePanel`.
- **`ModelLensCard`** (fold corner top-start, `surface`):
  - `KModelGlyph` in `brand` (glyphs are grouped by vendor family), the name, and a family caption.
  - Models with `capabilities.open_source` (the Bronze-tier Hugging Face models) show an **"Open-source"** capability badge.
  - Capability badges (outlined glyphs).
  - **Mini-bars:** three bars of 5 stitches each. Filled stitches use `brand`, empty stitches use `hairline`. Never accent.
  - The typical-reply cost in credits, in a `Caption`.
  - Locked state: a 40% scrim plus a lock glyph plus a plan badge chip.
  - Degraded state: a small dashed-ring badge.
  - Selected state: an indigo outline (2 dp) plus a filled knot.
- **`TunePanel`:**
  - **Creativity:** a `KSlider` drawn between a "Precise" glyph and a "Creative" glyph, mapped to temperature 0.0–1.0 in steps of 0.1. Hidden for models without temperature support (a capability flag).
  - **Length:** `KSegmented` with Short · Medium · Long.
  - **Custom instructions:** a `KTextField` with a counter of 1,500 characters.
  - Reset link.
- **60-30-10:** `surface` and `canvas` for the sheet; `brand` for glyphs, bars, selection, and tier chips; marigold only on "Use".

## 6. Interactions & states
- **Carousel snap:** `Focused(id)` plus a tick haptic (respecting the system setting). Tapping a card means `Use(id)`.
- **Long-press a card:** a rates popover (credits per 1K input, per 1K output, per image) from `ModelInfo.rates`. Alternative: a "Details" custom accessibility action.
- **Accessibility alternative to the carousel:** `List` layout is automatically used when `AccessibilityManager.isTouchExplorationEnabled`, and it can be toggled manually.
- **Tier tabs** are the alternative to swiping across tiers.
- **States:**
  - Loading: catalog not yet in Room. Show `KStitchSkeleton` cards; this is rare, since the catalog is cached.
  - Empty tier for the mode: the tier chip is disabled with a tooltip.
  - Offline: works fully from the cached catalog. Rates may be stale, and the card shows a caption "cached".
  - Every model disabled or degraded for the mode: show `KEmptyState`, "No lens available right now".
- **Back or scrim tap** sends `Dismiss`, with no write.

## 7. Data & dependencies
- `CatalogRepository.models()` and `CatalogRepository.plans()` (for `requiredPlanId`).
- `LensStore.lens(key)` and `LensStore.set`.
- `CostEstimator` (typical reply: 300 input / 600 output tokens; for Image mode, 1 image).
- `WalletRepository.wallet()` (estimator input).
- `ConfigRepository.config` (auto-lens flag).
- `SettingsRepository` (last layout choice).
- API: `GET /v1/models` (ETag, refreshed by Desk/app), `GET /v1/plans`.

## 8. Accessibility & localization
- **Card semantics** (merged): "<name>, <tier>, speed 4 of 5, quality 5 of 5, cost 3 of 5, supports vision and files, about 8 credits per reply", followed by "locked, needs Gold" or "currently degraded".
- The selected card has `selected = true`. Custom actions: Use, Details.
- The mode segmented control and tier chips use `Role.Tab` with `selected` state.
- The slider reports `stateDescription` "Creativity: balanced", not a raw float.
- Model names are never translated. Captions and badges are localized. Numbers use the bn digit option where enabled.

## 9. Performance
- The sheet opens in < 100 ms from cached Room data. No network call blocks opening.
- `ModelCardUi` lists are precomputed in the ViewModel on `Default`. Keys are model IDs. `contentType` is card or row.
- Mini-bars are drawn on a single `Canvas`, not 15 composables.

## 10. Security & abuse
- Locks are a UX hint only. The server enforces tier access (`plan.model_not_allowed`).
- Custom instructions are capped at 1,500 characters client-side and validated server-side. They are never logged or sent to analytics.

## 11. Analytics
- `lens_change{from_tier, to_tier, mode, source=lens}`
- `lens_locked_tap{tier}`, followed by `paywall_view{source=lens}`
- `lens_tune_change{fields}` (names only, no values)

## 12. Tests & acceptance checklist
- [ ] `LensViewModel`:
  - [ ] Mode filter excludes unsupported and disabled models.
  - [ ] Mode change refocuses when the selected model lacks the mode.
  - [ ] Locked `Use` emits `ShowUpgrade` with the cheapest qualifying plan and does not write `LensStore`.
  - [ ] Unlocked `Use` writes exactly once and emits `Close`.
  - [ ] `Dismiss` writes nothing.
  - [ ] Tune maps creativity to temperature and length to the selection.
- [ ] Layout defaults to `List` when touch exploration is enabled (fake `AccessibilityManager`).
- [ ] Roborazzi: carousel and list, locked, degraded, offline-cached, and Tune expanded, × light/dark × en/bn × font 1.0/2.0.
- [ ] UI test: open from Thread, switch to Frontier, select, and the Thread Lens bar reflects the new model (via the fake `LensStore`).
- [ ] ATF passes. TalkBack reads a single merged description per card, including its lock state.
- [ ] Sheet open time < 100 ms in the Macrobenchmark trace on the mid-range device.
