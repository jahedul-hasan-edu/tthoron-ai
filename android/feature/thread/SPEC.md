# :feature:thread — Implementation Spec

> Folder: `android/feature/thread/` · Parent: 02 §2, §3.4, §6 (APP-PAT-01, 03, 04, 06, 07, 10, 11), §7, §9, §10, §14, §16, §17, §18, §21 · API: 01 §6.2–6.4 · Screens: APP-SCR-07, APP-SCR-09 · Backlog: APP-104, APP-105 (dock part), APP-106 (UI part), APP-107, APP-108, APP-109, APP-114 (thread states) · Status: Draft v0.1

## 1. Purpose & scope
- **Owns:**
  - The Thread screen (`ThreadRoute`) for **Chat, Write, Code, Docs, and Agent** modes. Docs Q&A (file chips, citations) happens here.
  - Message rendering and the message action row.
  - The **Composer Dock** with its per-mode morphs, plus the attach sheet (APP-SCR-09).
  - The Lens bar and mode swipe, and the **Cost Halo**.
  - **Stitch Stream**, **Knots**, ask-another, and jump-to-live.
  - Every Thread error state.
- **Does NOT own:**
  - **Image mode.** Image generation lives in `ImageStudioRoute` (`:feature:image`). Switching the Lens bar to Image **replace-navigates** there, carrying the draft (§6).
  - The Model Lens sheet: that is `LensRoute` in `:feature:lens`. Thread reads and writes `LensStore`.
  - Weave (`WeaveRoute`).
  - The image viewer (`ImageViewerRoute`, `:feature:image`) and the doc page preview (`DocPreviewRoute`, `:feature:docs`). Citation taps navigate there.
  - Doc UI primitives (`DocChip`, `CitationStitch`) and window helpers, which come from `:core:ui`.
  - SSE transport and reattach/backoff: `StreamingApi` lives in `:core:network`. Orchestration happens in `MessageRepository` (`:core:data`).
  - Markdown parsing internals (`:core:ui`).

## 2. Package & file layout
```
ai.tthoron.feature.thread/
  navigation/ThreadNavigation.kt          # threadScreen(navigator)
  ThreadViewModel.kt · ThreadContract.kt
  stream/StreamReducer.kt                 # StreamEvent → StreamingUi (pure; unit-tested)
  stream/StreamSession.kt                 # owns the single collection Job + TTFT timing
  composer/ComposerController.kt          # text, attachments, send-state rules, debounced estimate
  composer/AttachController.kt            # pickers → LocalFileRef → FileRepository.upload
  mode/ModeMorph.kt                       # per-mode dock config (Write presets, Code mono, Docs chips); Image → replaceTo(ImageStudioRoute)
  ui/ThreadScreen.kt                      # stateful: VM, launchers, effects, sheets; root = KScreen
  ui/ThreadContent.kt                     # stateless: TopBar + MessageList + Dock (also hosted in :app's list-detail pane)
  ui/list/MessageList.kt · UserMessageItem.kt · AiMessageItem.kt · StreamingAiItem.kt · ToolSteps.kt
  ui/dock/Dock.kt (maps to KComposerDock via :core:ui mappers) · AttachSheet.kt · WritePresetsRow.kt · DocChipsRow.kt (:core:ui DocChip)
  ui/sheets/MessageDetailsSheet.kt · RenameDialog.kt      # LinkConfirmSheet / ReportSheet etc. come from :core:ui
```

## 3. Public API
```kotlin
fun NavGraphBuilder.threadScreen(navigator: AppNavigator)   // ThreadRoute(conversationId?, mode, agentId?, draft?, fileIds)
@Composable fun ThreadPane(conversationId: String, navigator: AppNavigator)   // ThreadContent for :app's expanded list-detail pane
```
- `ThreadRoute` serves `mode ∈ {Chat, Write, Code, Docs, Agent}`. A `ThreadRoute(mode = Image)` from an old link or deep link is immediately `replaceTo(ImageStudioRoute(conversationId, draft))`.
- `:feature:image` owns `ImageStudioRoute` and `ImageViewerRoute`. `:feature:docs` owns `DocsRoute` and `DocPreviewRoute`. Neither registers `ThreadRoute`.

## 4. State model
The ViewModel exposes three independent streams so the message list never recomposes per token:
```kotlin
@HiltViewModel class ThreadViewModel : MviViewModel<ThreadUiState, ThreadIntent, ThreadEffect>(…) {
    val messages: Flow<PagingData<MessageUi>>   // MessageRepository.thread(id).map{…}.cachedIn(viewModelScope); newest-first
    val streaming: StateFlow<StreamingUi?>      // internal MutableStateFlow, exposed via .sample(33.milliseconds).stateIn(…)
    // state (chrome) via MviViewModel.state
}

@Immutable data class ThreadUiState(
    val conversationId: ConversationId? = null,      // null until first send creates it
    val lensKey: String,                             // conversationId?.value ?: "new"
    val title: String? = null, val pinned: Boolean = false,
    val lens: LensBarUi,                             // glyph, name, tier, mode, degraded, locked
    val agent: AgentHeaderUi? = null,
    val composer: ComposerUi,
    val inFlight: InFlightUi? = null,                // generationId, messageId, startedAt
    val sheet: ThreadSheet? = null,
    val banner: BannerUi? = null,                    // Offline | Limited | Restricted(until)
    val atBottom: Boolean = true,                    // derived from list state, reported by UI
    val showJumpToLive: Boolean = false,
    val emptyHints: ImmutableList<StarterUi> = persistentListOf(),
)
@Immutable data class ComposerUi(
    val text: String = "", val editingMessageId: String? = null,
    val attachments: ImmutableList<AttachmentUi> = persistentListOf(),   // id, name, kind, UploadState
    val sendState: SendState = SendState.Disabled,
    val halo: CostHaloState? = null,                                    // from CostEstimate.toHalo() (:core:ui); null = hidden
    val estimate: CostEstimate? = null,                                 // for ConfirmCostChip + a11y label "about 12 credits"
    val writePreset: WritePreset? = null,                               // Write mode
    val cooldown: CooldownUi? = null,                                   // secondsLeft, concurrency
)
enum class SendState { Disabled, Ready, Uploading, Streaming /* shows Stop */, Cooldown, Queue /* offline */ }
@Immutable data class StreamingUi(
    val generationId: String, val messageId: String, val lane: Int = 0,
    val blocks: ImmutableList<MdBlock>,       // closed blocks (cached AnnotatedString, from :core:ui IncrementalMarkdown)
    val tail: MdBlock?,                       // currently open block (re-parsed)
    val phase: StreamPhase,
    val tools: ImmutableList<ToolStepUi>, val citations: ImmutableList<CitationUi>, val images: ImmutableList<ImageTileUi>,
    val fallbackFrom: ModelId? = null, val lastEventId: Long = 0,
)
enum class StreamPhase { Connecting, Thinking, Streaming, Reattaching, Interrupted, Failed, Done }
sealed interface ThreadSheet {
    data object Attach : ThreadSheet
    data class InsufficientCredits(val error: AppError.InsufficientCredits) : ThreadSheet   // :core:ui sheet
    data class Upgrade(val requiredPlan: String) : ThreadSheet                              // :core:ui UpgradeSheet
    data class ConfirmCost(val estimate: CostEstimate) : ThreadSheet                        // :core:ui ConfirmCostChip (inline); key = estimate.confirmKey
    data class Report(val target: ReportTarget) : ThreadSheet                               // :core:ui ReportSheet
    data class Details(val messageId: String) : ThreadSheet
    data class LinkConfirm(val url: String, val domain: String) : ThreadSheet               // :core:ui LinkConfirmSheet
    data object Rename : ThreadSheet
}
sealed interface ThreadIntent {
    data class TextChanged(val text: String) : ThreadIntent
    data object Send : ThreadIntent; data object SendLongPress : ThreadIntent; data object Stop : ThreadIntent
    data class ModeSwiped(val delta: Int) : ThreadIntent; data object OpenLens : ThreadIntent
    data object OpenAttach : ThreadIntent; data class Picked(val refs: List<LocalFileRef>) : ThreadIntent
    data class RemoveAttachment(val id: String) : ThreadIntent
    data class WritePresetChosen(val preset: WritePreset?) : ThreadIntent
    data class Regenerate(val messageId: String) : ThreadIntent; data class AskAnother(val messageId: String) : ThreadIntent
    data class SwitchBranch(val messageId: String, val delta: Int) : ThreadIntent
    data class EditPrompt(val messageId: String) : ThreadIntent; data object CancelEdit : ThreadIntent
    data class Copy(val messageId: String, val blockIndex: Int? = null) : ThreadIntent
    data class Feedback(val messageId: String, val rating: Int) : ThreadIntent
    data class Share(val messageId: String) : ThreadIntent; data class Details(val messageId: String) : ThreadIntent
    data class Report(val target: ReportTarget) : ThreadIntent
    data class ReportSubmitted(val reason: ReportReason, val note: String?) : ThreadIntent
    data class CitationTapped(val citation: CitationUi) : ThreadIntent; data class LinkTapped(val url: String) : ThreadIntent
    data class ImageTapped(val imageId: String) : ThreadIntent
    data object Resume : ThreadIntent; data object Retry : ThreadIntent
    data class AtBottomChanged(val atBottom: Boolean) : ThreadIntent; data object JumpToLive : ThreadIntent
    data class CostConfirmed(val accept: Boolean, val dontAskAgain: Boolean) : ThreadIntent
    data class InsufficientChoice(val choice: CreditChoice) : ThreadIntent   // TopUp | Upgrade | CheaperLens
    data class Rename(val title: String) : ThreadIntent; data object TogglePin : ThreadIntent
    data object Delete : ThreadIntent; data object Export : ThreadIntent; data object DismissSheet : ThreadIntent
}
sealed interface ThreadEffect {
    data object LaunchPhotoPicker : ThreadEffect; data class LaunchDocPicker(val mimes: Array<String>) : ThreadEffect
    data class LaunchCamera(val targetUri: String) : ThreadEffect
    data class CopyText(val text: String) : ThreadEffect; data class ShareText(val text: String) : ThreadEffect
    data class Haptic(val kind: HapticKind) : ThreadEffect; data class Announce(val textRes: Int) : ThreadEffect
    data object ScrollToLatest : ThreadEffect; data object FocusComposer : ThreadEffect
    data class Snackbar(val textRes: Int, val undo: Boolean = false) : ThreadEffect
}
```

**Stream state machine** (`StreamReducer`, one in-flight generation per thread):
```
Idle ─Send→ Connecting ─Meta→ Streaming ⇄ Thinking(Reasoning) ; Tool/Citation append ; Delta(replace=true) resets the text buffer
Streaming ─Reconnect|transient drop→ Reattaching (repository auto-reattaches w/ Last-Event-ID)
Reattaching ─events resume→ Streaming ;  ─Error(Network, exhausted)→ Interrupted ─Resume→ Reattaching
any ─Error(non-retryable)→ Failed (UX per §6 table) ; any ─Done(Complete|Cancelled)→ Done → Idle
Done(Interrupted) → Interrupted (Resume chip)
```

## 5. UI composition
- **Root:** `KScreen` (enforces one accent primary; the send button is it).
- **Top bar** (`KTopBar` on `brandSurface`): back, title (tap to rename), current model glyph (tap to open `LensRoute`), and overflow (pin, export, delete). In agent threads, an agent chip sits next to the title.
- **Message list:** a `LazyColumn(reverseLayout = true)` with the reading column ≤ 680 dp. Test tag `thread_list`.
  - `UserMessageItem`: `KUserTag`. Fill is `brandSurface`, text is `onBrandSurface`, and the fold corner is **bottom-end**. Attachment chips appear above the text. Queued messages show a clock glyph.
  - `AiMessageItem`: `KAiResponse` on `canvas` with **no container** and a 2 dp leading stitch rule (`hairline` when done).
    - Content: `KMarkdown` blocks, then `KCodeBlock` (`surfaceSunken`, mono, copy, wrap, full-screen), then inline `KImageTile` grid (blurhash; images from vision attachments or an agent's `image_generate` tool), then `CitationStitch` markers (`:core:ui`), then collapsible `KToolStep` list.
    - `KAiResponse(live = false)` for completed items; `StreamingAiItem` uses `KAiResponse(live = true)`.
    - A "via <model>" glyph appears when a fallback was used.
  - `KKnotSwitcher` (`◂ ● ○ ○ ▸`) sits under any message whose branch count is > 1.
  - **Action row** under each completed AI message, icon-only (`KMessageActions`): copy, ask-another (model glyph), 👍, 👎, share, more. "More" contains Details and Report.
  - `StreamingAiItem`: the in-flight item. It reads `streaming` through a **lambda** (`streaming: () -> StreamingUi?`), so only this item recomposes.
- **Dock** (`KComposerDock`, `brandStrong`, fold **top-end**, the only shadowed element). Primitives only, built with the `:core:ui` mappers:
  - `lens = selection.toLensBarState(model, modeLabel)`: `[KModelGlyph · name] [mode icon] [Cost Halo]`. Test tag `lens_bar`.
  - `halo = estimate.toHalo()`.
  - `send: SendButtonState` (Ready · Disabled · Streaming → **Stop** · Cooldown(`KCooldownRing`)). `KSendButton` test tag `send_button`.
  - Attach button (+) → `onAttach`.
  - Auto-growing input (≤ 6 lines, then scroll). Test tag `composer_input`.
  - `accessory` slot: Write preset chips or Docs `DocChip` row.
- **Mode morphs (`ModeMorph`):**

  | Mode | Dock changes |
  |------|--------------|
  | Chat | Base dock |
  | Write | Preset chips row: email · post · summary · rewrite · translate EN↔BN |
  | Code | Mono input, language hint chip, Enter inserts a newline (Ctrl/⌘+Enter sends) |
  | Image | **Not rendered here.** Selecting Image replace-navigates to `ImageStudioRoute(conversationId, prompt = draft)` |
  | Docs | `DocChip` row (`:core:ui`, status ring). The attach sheet auto-opens when the thread is new and has no file. |
  | Agent | Agent starters as chips when the thread is empty |

- **Attach sheet (APP-SCR-09):** three icon tiles (Camera, Photos, Files), with limits shown as icons (max MB, max pages) from `ClientConfig` limits.
- **60-30-10 targets (62/30/8):**
  - 60%: `canvas` (AI output area).
  - 30%: `brandSurface` top bar, user tags, and `brandStrong` dock.
  - 8–10%: marigold send button, live stitch, and halo.
  - **No other accent fills.**

## 6. Interactions & states
- **Send rules:** `Ready` requires non-blank text or ≥ 1 ready attachment, no upload in progress, no in-flight generation **in this thread**, and no cooldown.
  - On Send:
    1. `Haptic(Confirm)`.
    2. Build a `SendRequest` with conversationId, text, attachment file IDs, the `LensStore` selection (model, mode, tune), `parentId` (when editing), and `writePreset`.
    3. If `estimate.requiresConfirm` (already suppressed by `EstimateCostUseCase` when `confirmKey ∈ UserSettings.dismissedCostConfirms`): show `ConfirmCost` and stop until it is accepted. "Don't ask again" adds `confirmKey` to `dismissedCostConfirms`.
    4. `StreamSession` collects `MessageRepository.send(req)`. The repository persists the outbox item, the idempotency key, and the optimistic user message **before** the network call.
    5. The composer clears. The text is **restored** on any pre-stream failure (402, 403, 422, 429).
  - A new thread receives its `ConversationId` from `Meta`. The VM then migrates the lens selection: `LensStore.set(conversationId, LensStore.lens("new").value)`.
- **Stop:** calls `MessageRepository.cancel(generationId)` and keeps collecting until `Done(Cancelled)`. Delivered tokens stay visible and are billed (00 §6.5).
- **Long-press Send → Weave:** `WeaveRoute(conversationId, prompt = text)`. Requires `weaveMax ≥ 2`; otherwise `Upgrade`. The accessible alternative is a Weave item in the dock overflow.
- **Mode swipe on the Lens bar:**
  - Horizontal drag past 48 dp or a fling cycles through the allowed modes (Agent only when the thread is bound to an agent).
  - It writes `LensStore.set(lensKey, sel.copy(mode = m))`, with a tick haptic and an `Announce(mode)`.
  - **If `m == Image`:** `navigator.replaceTo(ImageStudioRoute(conversationId?.value, prompt = composer.text))`. The draft travels with it; Thread is replaced, not stacked.
  - If the selected model lacks the mode, switch to the first unlocked model that supports it (from `CatalogRepository.models()`) and show a subtle "Lens changed" announcement.
  - Alternative: the mode `KSegmented` inside the Lens sheet.
- **Ask another model (APP-PAT-07):**
  1. Open `LensRoute(lensKey = "ask:$messageId", mode)` after seeding `LensStore` with the current selection.
  2. The VM collects `lens("ask:$messageId").drop(1).first()`.
  3. Then it calls `regenerate(messageId, newModelId)`, which creates a new branch.
  - Dismissing the sheet without a change does nothing.
- **Knots (APP-PAT-06):** `SwitchBranch` calls `MessageRepository.switchBranch(conversationId, siblingId)`. The repository resolves the sibling's latest leaf and sends `PUT /conversations/{id}/head`. The list re-pages from Room.
  - **Edit prompt:** prefills the composer, shows an "Editing" chip (with cancel), and sends with `parentId` = the original message's parent.
- **Stitch Stream (APP-PAT-03):** `StreamingAiItem` draws a marigold dashed rule whose phase animates in `drawBehind` (draw phase only, zero recompositions). On `Done` it ends in a knot and fades to `hairline` (240 ms). Under reduced motion the stitch is static and switches to `hairline` on done.
- **Jump-to-live (APP-PAT-11):** `atBottom = firstVisibleItemIndex == 0 && firstVisibleItemScrollOffset < 24dp` (`derivedStateOf`).
  - Auto-follow happens only while `atBottom`.
  - When streaming and not at bottom, an indigo "↓" pill appears with a pulsing knot. Tap it to scroll to the latest message.
- **Error and state UX** (all via `AppError.toUx()`):

  | Condition | UI |
  |-----------|----|
  | `InsufficientCredits` | `InsufficientCreditsSheet`, draft kept. **Top up** → `WalletRoute`. **Upgrade** → `PlansRoute("thread_insufficient")`. **Cheaper lens** → the cheapest capable model for the mode is set in `LensStore`, then the user re-sends. |
  | `PlanModelNotAllowed` | Lock badge on the Lens bar, then `UpgradeSheet` |
  | `RateLimited` | Send becomes `KCooldownRing(retryAfterSec)`. Concurrency adds a hint that a reply is running elsewhere. |
  | `ModerationBlocked` | Inline blocked card (shield icon, ≤ 6 words, policy link) in place of the reply. The prompt is restored for editing. |
  | `ProviderUnavailable` / `Timeout` | Inline chip row: Retry · Try another lens (→ `LensRoute`) |
  | Interrupted (retries exhausted) | "Resume" chip on the partial message → `MessageRepository.resume(genId, lastEventId)` |
  | `UpdateRequired` / `Maintenance` | `navigate(SystemRoute(...), popUpToRoot = true)` |
  | `IntegrityFailed` | Limited `KBanner` |
  | Offline | Stitch-dashed `KBanner`. Send state becomes `Queue`, and the message shows a clock glyph until the outbox flushes. |
  | `Auth*` | Handled globally (`:core:network` / `:app`) |

- **Process death and relaunch:** on init with a `conversationId`, collect `MessageRepository.activeGeneration(id)`. If it returns `ActiveGeneration(genId, lastEventId)`, auto-call `resume(genId, lastEventId)`.
- **Attachments:**
  - Photos use `PickMultipleVisualMedia(maxItems = 4)`.
  - Files use `OpenDocument` with mode-specific MIME types (PDF, DOCX, TXT, MD, CSV).
  - Camera uses `TakePicture` into a `FileProvider` cache URI. **No `CAMERA` permission is declared.**
  - Each pick becomes a `LocalFileRef`, pre-checked against the `ClientConfig` size and type limits; over-limit attachments show an inline reason plus Upgrade.
  - Then `FileRepository.upload(ref, purpose)` runs and the chip shows a `KStitchRing`. Send stays `Uploading` until every chip is `Ready`.
- **Inline images:** images in a reply (vision attachments, agent `image_generate` tool output) render as `KImageTile`s. Tapping a tile navigates to `ImageViewerRoute(imageId)`.
- **Citations (APP-PAT-10):** tapping a `CitationStitch` navigates to `DocPreviewRoute(fileId, page, snippet)` (`:feature:docs`), which shows the page and the highlighted snippet. On return, `rememberNavResult(NavResults.AskAboutSnippet)` (`:core:navigation`) prefills the composer.
- **Docs hand-off:** `ThreadRoute.fileIds` are pre-attached as ready `DocChip`s on init (`FileRepository.observe` for each). `draft` prefills the composer. Nothing is sent automatically.
- **Links:** `LinkConfirmSheet` shows the full domain, then `navigator.openExternal(url)`. Remote images in markdown are tap-to-load placeholders.
- **Delete thread:** calls `ConversationRepository.delete`, then `navigator.back()`. The undo snackbar is posted through the app-level messenger (`:app`).
- **Export:** builds Markdown from the Room messages, then `ShareText`.

## 7. Data & dependencies
- `MessageRepository`:
  - `thread`, `send`, `regenerate`, `resume`, `cancel`, `switchBranch`, `feedback`, and **`activeGeneration`** (an addition).
  - API: `POST /conversations/{id}/messages` (SSE), `/messages/{id}/regenerate`, `/generations/{id}/stream`, `/generations/{id}/cancel`, `PUT /conversations/{id}/head`, `/messages/{id}/feedback`.
- `ConversationRepository.observe`, `create` (only for agent-bound empty threads), `rename`, `setPinned`, `delete`.
- `LensStore`, `CatalogRepository.models()`, `CostEstimator`, `WalletRepository.wallet()`.
- `FileRepository.upload` and `observe`. `AgentRepository.observe(agentId)`.
- `ReportRepository.report` (`POST /v1/reports`).
- `ConfigRepository.config` (limits, flags). `SettingsRepository` (`dismissedCostConfirms`, `lastMode`). `NetworkMonitor`, `AuthRepository.authState`.
- `:core:ui`: `rememberMarkdownState`/`KMarkdown`, `ReportSheet`, `InsufficientCreditsSheet`, `UpgradeSheet`, `ConfirmCostChip`, `LinkConfirmSheet`, `DocChip`, `CitationStitch`, the mappers, `AppError.toUx()`.

## 8. Accessibility & localization
- **User message semantics:** merged, "You said: …".
- **AI message semantics:** merged, "<model display name> replied: …".
- **Custom accessibility actions:** Copy, Ask another model, Previous version, Next version, Report.
- **Live region:** one polite node announces "Responding…" on `Meta` and "Response complete" on `Done`. **Never per token.**
- **Send button description:** "Send, about 12 credits". While streaming it becomes "Stop response". In cooldown: "Send available in 8 seconds".
- **Hardware keyboard:** Enter sends and Shift+Enter inserts a newline (Code mode: Ctrl+Enter sends). Uses `onPreviewKeyEvent`.
- **Font scale 200%:** the dock grows, the Lens bar wraps the model name before the halo, and message actions wrap to a second row.
- **Bangla:** input handles conjunct cursor movement (system IME). Markdown line-breaking is verified with bn fixtures.

## 9. Performance
- **Render path (02 §16.3):**
  - `StreamReducer` runs on `Dispatchers.Default`.
  - Deltas append to a `StringBuilder`. Only the **tail block** is re-parsed by `IncrementalMarkdown`. Closed blocks are cached by hash.
  - The internal state is exposed via `sample(33ms)`, so there is at most one recomposition per frame.
  - Trace sections (read by `:benchmark`): `stream.tokenToFrame` (Delta received → frame committed) and `stream.render` (`StreamingAiItem` composition).
- **Lists:**
  - `key = message.id`.
  - `contentType` ∈ {user, ai, streaming, image, blocked}.
  - All item models are `@Immutable` with `ImmutableList`.
  - Long messages (> 4,000 chars) render collapsed with "Expand".
- **Deferred reads:** stitch phase, halo sweep, and jump-pill offset all happen inside `drawBehind`, `graphicsLayer`, or `offset {}` lambdas.
- **Highlighting:** syntax highlighting runs once a code fence closes, off the main thread, and is cached per block.
- **Budgets:**
  - Token arrival to render ≤ 50 ms.
  - Streaming P95 frame < 16.6 ms on the low-end reference device.
  - No main-thread I/O (StrictMode).
- **Cost estimate:** debounced 150 ms on text change and computed on `Default`.

## 10. Security & abuse
- APP-SEC-11: no auto-loaded remote images, link confirm showing the full domain, no HTML or JS rendering.
- APP-SEC-14: Photo Picker, SAF, and `TakePicture` only. No storage or camera permissions.
- §18 client anti-abuse:
  - One in-flight generation per thread.
  - Idempotency key per send, owned by the repository.
  - Regenerate and ask-another throttled to once per 1 s.
  - Cost confirm before expensive operations.
  - Attachment pre-checks.
  - Report available on every AI output (Play AI-generated content policy).
- Copying normal output does not mark it sensitive. Prompts and outputs never reach analytics or logs.

## 11. Analytics
- `message_send{mode, model_tier, has_attachments}`
- `stream_ttft_client_ms`: Send tap → first `Delta`
- `stream_reattach{success}`
- `doc_upload{mime, size_bucket}`
- `citation_open{source=thread}`
- `error_shown{code}`
- `report_submit{target_type}`
- `paywall_view{source=thread_insufficient|thread_locked}`
- `weave_start` is emitted by `:feature:weave`. `lens_change{source=swipe|ask_another}` is emitted here when the mode swipe or ask-another changes the lens.

## 12. Tests & acceptance checklist
- [ ] `StreamReducer`:
  - [ ] Scripted sequences (meta → deltas → usage → done).
  - [ ] Reasoning and tool interleave.
  - [ ] Citations.
  - [ ] Reconnect → Reattaching → resume without duplicated text (de-duplicated by event id).
  - [ ] `Done(Interrupted)` → Interrupted.
  - [ ] Error mapping for each `AppError`.
- [ ] `ThreadViewModel` (Turbine + fakes):
  - [ ] Send disabled or enabled per §6 rules.
  - [ ] Second Send while streaming is ignored.
  - [ ] Text restored after 402, 422, and 429.
  - [ ] `InsufficientChoice(CheaperLens)` writes the cheapest capable model.
  - [ ] Ask-another triggers `regenerate` only on a lens change.
  - [ ] New-thread lens migration from "new" to the conversation ID.
  - [ ] `activeGeneration` on init triggers `resume`.
  - [ ] Mode swipe to Image calls `replaceTo(ImageStudioRoute(conversationId, prompt = draft))`. `ThreadRoute(mode = Image)` on init redirects the same way.
  - [ ] Citation tap navigates to `DocPreviewRoute(fileId, page, snippet)`. An `AskAboutSnippet` result prefills the composer.
  - [ ] `ThreadRoute(fileIds = [a, b], draft = "…")` pre-attaches both files and prefills the draft without sending.
- [ ] Composer: halo fraction and the strong threshold (25%). Expensive estimate shows `ConfirmCost`, and "don't ask again" persists.
- [ ] MockWebServer (`:core:testing` SSE scripts) end-to-end: slow chunks, mid-stream drop then auto-reattach, heartbeat loss, then Resume chip.
- [ ] Compose UI tests:
  - [ ] Send then Stop.
  - [ ] Long-press Send opens Weave.
  - [ ] Knot switch.
  - [ ] Edit prompt creates a branch.
  - [ ] Jump-to-live appears when scrolled up mid-stream.
  - [ ] Link confirm sheet shows the domain.
  - [ ] Offline send shows the queued clock glyph, then flushes.
- [ ] Roborazzi:
  - [ ] Each mode's dock morph (Chat, Write, Code, Docs, Agent).
  - [ ] Streaming, done, interrupted, blocked, cooldown, insufficient sheet, and offline states.
  - [ ] Code block and citations.
  - [ ] Each of the above × light/dark × en/bn × font 1.0/2.0.
  - [ ] 60-30-10 report within 62/30/8 ±5%.
- [ ] Macrobenchmark: thread scroll (200 messages) and streaming render (fake 80 tok/s for 30 s). P95 frame < 16.6 ms and < 1% janky frames on the low-end device.
- [ ] Recomposition test: a 500-delta stream recomposes `MessageList` items **0** times (only `StreamingAiItem`), verified via composition counters.
- [ ] ATF passes. A TalkBack script confirms the live region fires exactly twice per reply.

## Device-only images (overrides earlier sections)

Image parts render from local files. A missing file shows a blurhash placeholder with "Image only on original device". The attach flow compresses before sending.
