# :feature:desk — Implementation Spec

> Folder: `android/feature/desk/` · Parent: 02 §2, §3, §5, §6 (APP-PAT-01, 08, 09), §7, §15 · Screens: APP-SCR-06, APP-SCR-29 · Backlog: APP-103, APP-110 (search) · Status: Draft v0.1

## 1. Purpose & scope
- **Owns:**
  - The home **Desk**: header band, Credit Stitch Meter, mode tiles, the Continue carousel, pinned agents, the collapsed dock, the first-run starters, and the low-credit nudge.
  - **Global search** (APP-SCR-29).
  - **Peek** for thread and agent cards.
- **Does NOT own:**
  - The bottom bar, which belongs to `:app`.
  - The Thread screen.
  - Wallet, Library, and Agents screens. Desk only navigates to them.

## 2. Package & file layout
```
ai.tthoron.feature.desk/
  navigation/DeskNavigation.kt       # deskScreen(navigator), searchScreen(navigator)
  ui/DeskScreen.kt · DeskContent.kt
  ui/components/DeskHeader.kt        # avatar · KCreditMeter · search
  ui/components/ModeTiles.kt · ContinueCarousel.kt · PinnedAgentsRow.kt · StarterCards.kt
  ui/components/PeekSheet.kt         # thread/agent preview + quick actions
  ui/components/PullToSearch.kt      # nested-scroll connection
  search/SearchScreen.kt · SearchContent.kt · SearchViewModel.kt · SearchContract.kt
  DeskViewModel.kt · DeskContract.kt
```

## 3. Public API
```kotlin
fun NavGraphBuilder.deskScreen(navigator: AppNavigator)     // DeskRoute (bottom-bar destination)
fun NavGraphBuilder.searchScreen(navigator: AppNavigator)   // SearchRoute
```

## 4. State model
```kotlin
@Immutable data class DeskUiState(
    val header: HeaderUi,
    val tiles: ImmutableList<ModeTileUi>,                    // Chat, Write, Code, Image, Docs
    val continueThreads: ImmutableList<ThreadCardUi>,        // ≤ 6, from ConversationRepository.recent(6)
    val pinnedAgents: ImmutableList<AgentCardUi>,
    val starters: ImmutableList<StarterUi>,                  // non-empty only when continueThreads is empty
    val lowCredit: Boolean = false,                          // plan credits ≤ 10% (02 §6 APP-PAT-08)
    val banner: BannerUi? = null,                            // Offline | Limited | Maintenance
    val peek: PeekUi? = null,
    val lastMode: Mode = Mode.Chat,
    val loading: Boolean = true,                             // true only before first Room emission
)
@Immutable data class HeaderUi(val avatar: AvatarUi, val meter: CreditMeterUi)
@Immutable data class CreditMeterUi(val segments: ImmutableList<MeterSegment>, val totalLabel: String, val low: Boolean)
@Immutable data class MeterSegment(val kind: CreditBucketKind, val fraction: Float, val expiresAt: Instant?) // Daily|Plan|Promo|TopUp
@Immutable data class ModeTileUi(val mode: Mode, val iconRes: Int, val labelRes: Int, val badge: TileBadge?) // badge e.g. Locked/QuotaLeft
@Immutable data class ThreadCardUi(val id: ConversationId, val title: String, val snippet: String, val modelFamily: String,
                                   val mode: Mode, val pinned: Boolean, val relativeTime: String)
sealed interface PeekUi { data class Thread(val card: ThreadCardUi) : PeekUi; data class Agent(val card: AgentCardUi) : PeekUi }

sealed interface DeskIntent {
    data object DockTapped : DeskIntent
    data class TileTapped(val mode: Mode) : DeskIntent
    data class ThreadTapped(val id: ConversationId) : DeskIntent
    data class AgentTapped(val agentId: String) : DeskIntent
    data class StarterTapped(val starter: StarterUi) : DeskIntent
    data class PeekRequested(val target: PeekUi) : DeskIntent       // long-press or overflow
    data object PeekDismissed : DeskIntent
    data class Pin(val id: ConversationId, val pinned: Boolean) : DeskIntent
    data class Rename(val id: ConversationId, val title: String) : DeskIntent
    data class Delete(val id: ConversationId) : DeskIntent
    data object UndoDelete : DeskIntent
    data object MeterTapped : DeskIntent; data object AvatarTapped : DeskIntent
    data object SearchTapped : DeskIntent; data object PulledToSearch : DeskIntent
    data object LowCreditNudgeTapped : DeskIntent
    data object Resumed : DeskIntent                                // ON_RESUME → throttled refresh
}
sealed interface DeskEffect {
    data class ShowUndo(val messageRes: Int) : DeskEffect
    data class Haptic(val kind: HapticKind) : DeskEffect
}
```

**Navigation targets:**

| Intent | Navigates to |
|--------|--------------|
| `DockTapped` | `ThreadRoute(mode = lastMode)`, or `ImageStudioRoute()` when `lastMode == Image` |
| `TileTapped(m)` | Chat/Write/Code → `ThreadRoute(mode = m)`. **Image** → `ImageStudioRoute()`. **Docs** → `DocsRoute()` (document manager). |
| `ThreadTapped(id)` | `ThreadRoute(conversationId = id, mode)`; Image-mode conversations → `ImageStudioRoute(conversationId = id)` |
| `StarterTapped(s)` | `ThreadRoute(mode = s.mode, draft = s.prompt)`; the Image starter → `ImageStudioRoute(prompt = s.prompt)` |
| `AgentTapped(id)` | `AgentDetailRoute(id)` |
| `MeterTapped` and `LowCreditNudgeTapped` | `WalletRoute` |
| `AvatarTapped` | `YouRoute` |
| `SearchTapped` and `PulledToSearch` | `SearchRoute` |

```kotlin
// ── Search (APP-SCR-29) ──
@Immutable data class SearchUiState(val query: String = "", val recent: ImmutableList<String>,
    val agents: ImmutableList<AgentCardUi>, val files: ImmutableList<FileRowUi>, val searching: Boolean = false)
// threads: Flow<PagingData<ThreadCardUi>> exposed separately (ConversationRepository.paged(ConversationQuery(q = query)))
sealed interface SearchIntent { data class QueryChanged(val q: String) : SearchIntent; data class RecentTapped(val q: String) : SearchIntent
    data object ClearRecent : SearchIntent; data class ResultTapped(val target: SearchTarget) : SearchIntent }
```

## 5. UI composition
- **Root:** `KScreen`. The design system takes primitives only: the meter is `KCreditMeter(segments = wallet.toMeterSegments(), valueLabel, low, onClick)` using the `:core:ui` mapper.
- **Test tags** (read by `:benchmark`): `desk_list` on the scrolling column, `desk_dock` on the collapsed dock.
- **Structure (top to bottom, wireframe-agnostic):**
  1. **Header band** on `brandSurface` (~12% height): `KAvatar` at start, then `KCreditMeter` with a stitched, segmented bar whose expiry knots are tappable, then a search `KIconButton` at end.
  2. **Mode tiles**: 5 large `KCard`s (fold corner top-start), icon-first with a ≤ 1-word label.
  3. **Continue**: a `LazyRow` of `KThreadCard`s, each with a model glyph, a 2-line snippet, and a relative time.
  4. **Pinned agents**: a `LazyRow` of `KAgentCard`s (compact).
  5. **Collapsed `KComposerDock`**, pinned above the bottom bar, single-line, with placeholder "Ask anything".
- **60-30-10 roles:**
  - 60%: `canvas`/`surface` for the background, tiles, and cards.
  - 30%: the `brandSurface` header band plus the `brandStrong` dock plus the bottom bar (from `:app`).
  - 10%: the marigold meter fill, the send knot on the dock, and the active nav dot. **No other accent fills.**
- **First run** (no threads): `StarterCards` replace Continue. These are 4 illustrated cards (≤ 8 words each, localized) covering Chat, Write, Code, and Image.
- **Low credit:** the meter fill uses `accent` and a `KChip` nudge ("Top up") appears under the header. This counts as the screen's single accent action.
- **Search screen:**
  - `KSearchField` autofocused, then recent-search chips.
  - Results grouped as Threads (paged), Agents, and Files. Each group shows ≤ 5 items with "See all", which goes to `LibraryRoute(tab)` or `AgentsRoute`.
  - No results: the illustration plus ≤ 8 words.

## 6. Interactions & states
- **Collapsed dock → Thread (APP-PAT-01):**
  - A shared-element transform with key `"dock"`, via `LocalSharedTransitionScope` and `LocalNavAnimatedVisibilityScope` (provided by `:app`).
  - The Thread opens with the keyboard focused. Under reduced motion it is a 120 ms crossfade.
- **Thread card → Thread:** shared bounds with key `"thread-${id}"`.
- **Peek (APP-PAT-09):** long-press a thread or agent card to open `PeekSheet`, with a reject-free light haptic.
  - It previews the title, the 3-line snippet, the model, and the time.
  - Quick actions: pin, rename, delete.
  - **Alternative:** every card has an overflow `KIconButton`, which opens the same sheet, plus custom accessibility actions.
- **Delete:** optimistic removal, then a `KSnackbar` with Undo for 5 s. The server call `ConversationRepository.delete` fires after the snackbar is dismissed. Undo restores locally.
- **Pull-to-search:** a `NestedScrollConnection` on the root `LazyColumn`. Overscroll past 72 dp at the top shows a stitch-drawn search glyph, and release navigates to `SearchRoute`. The visible search icon is the alternative.
- **Refresh:** on `Resumed`, run `WalletRepository.refresh()` and `CatalogRepository.refresh()`, at most once per 30 s. There is no pull-to-refresh because that gesture is used by search.
- **States:**
  - Loading: shown only if Room has not emitted within 150 ms. It uses `KStitchSkeleton` for tiles and cards.
  - Empty: starters.
  - Offline: a `KBanner` (stitch-dashed) and full render from Room. The dock still works and sends queue in Thread.
  - Limited (`AuthState.Limited`): a `KBanner` with a "Why?" sheet.
- **Search:**
  - The query is debounced 250 ms and trimmed. A minimum of 2 characters is required for server thread search.
  - Agents and files are filtered locally from the cached lists.
  - Recent searches (≤ 8) are saved on result tap.

## 7. Data & dependencies
- `ConversationRepository.recent(6)`, `ConversationRepository.paged(ConversationQuery(q))`, `ConversationRepository.setPinned`, `ConversationRepository.rename`, `ConversationRepository.delete`, `ConversationRepository.restore`. API: `GET/PATCH/DELETE /v1/conversations`.
- `WalletRepository.wallet()` and `refresh()` (`GET /v1/credits/wallet`).
- `AgentRepository.list(AgentScope.Pinned)` and `list(AgentScope.Mine)` (filtered locally for search).
- `FileRepository.paged()` (search, local filter).
- `ProfileRepository.me()` (avatar).
- `CatalogRepository.refresh()`.
- `SettingsRepository` (`lastMode`, `recentSearches`).
- `AuthRepository.authState`, `ConfigRepository.config`, `NetworkMonitor`.

## 8. Accessibility & localization
- The meter is a single node with `ProgressBarRangeInfo` and the description "Credits: 3,240 of 5,000. Top-up credits expire 12 March". Expiry knots are not individually focusable.
- Tiles are buttons: "Start Code". Thread cards: "<title>, <model family>, <time>", with custom actions Pin, Rename, and Delete.
- The pull-to-search gesture has no accessibility dependency because the search button is always present.
- Relative times use the bn plural forms. Numbers use lakh grouping in bn (via a `:core:ui` formatter).

## 9. Performance
- Desk is the warm-start and cold-start (returning user) target: TTID < 800 ms mid-range. **It renders from Room before any network call.**
- `combine` the Room flows on `Dispatchers.Default` and map to `@Immutable` UI models with `ImmutableList`.
- Lazy lists use `key = id` and `contentType` (tile, thread, agent, starter).
- The meter animation runs in `drawBehind` with deferred reads.
- Baseline Profile covers: Desk launch, Continue scroll, and the dock → Thread transition.

## 10. Security & abuse
- The Peek preview shows only cached metadata. `FLAG_SECURE` is not applied, but the app-level "Hide in Recents" setting is respected (`:app`).
- No sensitive data in analytics. Delete is undoable and the server keeps a 7-day trash.

## 11. Analytics
- `app_open` comes from `:app`.
- This feature emits:
  - `desk_tile_tap{mode}`
  - `desk_continue_tap`
  - `desk_starter_tap{mode}`
  - `search_submit{len_bucket}`
  - `paywall_view{source=desk_low_credit}` when the nudge is tapped, as defined in 02 §21

## 12. Tests & acceptance checklist
- [ ] `DeskViewModel`:
  - [ ] Starters show only when there are no threads.
  - [ ] `lowCredit` flips at ≤ 10% of plan credits.
  - [ ] The navigation targets table is correct.
  - [ ] Delete → Undo restores without a server call.
  - [ ] Delete → timeout calls `delete` exactly once.
  - [ ] Refresh is throttled to once per 30 s.
- [ ] `SearchViewModel`: 250 ms debounce, minimum 2 characters for thread search, recent list capped at 8 and de-duplicated.
- [ ] Roborazzi: Desk in first-run, populated, low-credit, offline, and limited states. Search with results and empty. All × light/dark × en/bn × font 1.0/2.0. The 60-30-10 coverage report is within 60/30/10 ±5%.
- [ ] UI test: long-press a card to open Peek, then pin, and the card appears pinned. The overflow path reaches the same sheet.
- [ ] UI test: tap the dock to open Thread with focused input. Back returns to Desk with scroll position preserved.
- [ ] Macrobenchmark: Desk cold and warm start, and Continue scroll with P95 frame < 16.6 ms on the low-end reference device.
- [ ] ATF passes. TalkBack reads the meter as a single node with the exact value.
