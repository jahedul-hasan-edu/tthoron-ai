# :feature:agents — Implementation Spec

> Folder: `android/feature/agents/` · Parent: 02 §6, §7, §9 · Product: 00 PRD-F20–F22 · Screens: APP-SCR-15 (Gallery), APP-SCR-16 (Builder), APP-SCR-17 (Detail) · Backlog: APP-203, APP-302 · Status: Draft v0.1

## 1. Purpose and scope

**Owns:**
- **Agents gallery**: segments Mine · Workspace (Phase 3) · Featured.
- **Agent builder**: a seven-step stepper with draft autosave, per-step validation, plan caps, a live test chat, and publish.
- **Agent detail**: hero, starters, tool and knowledge badges, and Start chat.

**Does not own:**
- The agent conversation itself (`ThreadRoute(agentId)` in `:feature:thread`).
- The model picker (`LensRoute`).
- File upload mechanics (`:core:data`).
- Tool execution (backend).

## 2. Package and file layout

```
ai.tthoron.feature.agents/
├── navigation/AgentsNavigation.kt                 # agentsScreen(), agentDetailScreen(), agentBuilderScreen()
├── gallery/{AgentsGalleryContract, AgentsGalleryViewModel}.kt
├── gallery/ui/{AgentsGalleryScreen, AgentsGalleryContent}.kt
├── detail/{AgentDetailContract, AgentDetailViewModel}.kt
├── detail/ui/{AgentDetailScreen, AgentDetailContent}.kt
├── builder/
│   ├── AgentBuilderContract.kt
│   ├── AgentBuilderViewModel.kt                   # step machine, autosave, publish
│   ├── BuilderValidator.kt                        # pure, per-step rules (unit-tested)
│   ├── InstructionTemplates.kt                    # template IDs → string resources
│   └── ui/{AgentBuilderScreen, AgentBuilderContent}.kt
│       └── steps/{IdentityStep, InstructionsStep, ModelStep, KnowledgeStep, ToolsStep, StartersStep, TestStep}.kt
└── ui/components/{AgentGlyphPicker, ToolToggleRow, StarterEditor, TestChatPanel, SaveIndicator, CapBanner}.kt
```

## 3. Public API

```kotlin
fun NavGraphBuilder.agentsScreen(navigator: AppNavigator)        // AgentsRoute
fun NavGraphBuilder.agentDetailScreen(navigator: AppNavigator)   // AgentDetailRoute(agentId)
fun NavGraphBuilder.agentBuilderScreen(navigator: AppNavigator)  // AgentBuilderRoute(agentId?)
```

**Contracts used** (canonical in core/domain §3 and core/model §4.7):

```kotlin
AgentRepository.createTestSession(id: String): Outcome<ConversationId> // POST /v1/agents/{id}/preview; bound to the current DRAFT; hidden from Library
AgentRepository.setPinned(id: String, pinned: Boolean): Outcome<Unit>  // Desk "pinned agents" row; AgentScope.Pinned lists them
```

- `AgentDraft(id?, name, description, glyph: AgentGlyph(shape, tint), instructions, modelId, toolIds, knowledgeFileIds, starters, tune, visibility)`.
- `Agent(…, status: AgentStatus (Draft|Published|Blocked), version, ownedByMe, pinned, …)`. The owner flag is `ownedByMe`.
- `ClientConfig.agentLimits: AgentLimits(cap, maxKnowledgeFiles, maxStarters, allowedTiers)`.

## 4. State model

```kotlin
// gallery
@Immutable data class AgentsGalleryUiState(val segment: AgentScope = AgentScope.Mine, val agents: ImmutableList<AgentCardUi> = persistentListOf(),
    val loading: Boolean = true, val mineCount: Int = 0, val cap: Int = 1, val workspaceEnabled: Boolean = false, val offline: Boolean = false)
sealed interface AgentsGalleryIntent { data class SegmentSelected(val scope: AgentScope) : AgentsGalleryIntent; data object Create : AgentsGalleryIntent
    data class Open(val agentId: String) : AgentsGalleryIntent; data class Peek(val agentId: String) : AgentsGalleryIntent }
sealed interface AgentsGalleryEffect { data class Navigate(val route: Any) : AgentsGalleryEffect; data class ShowSheet(val sheet: AgentsSheet) : AgentsGalleryEffect }

// builder
enum class BuilderStep { Identity, Instructions, Model, Knowledge, Tools, Starters, Test }
@Immutable data class AgentBuilderUiState(
    val agentId: String? = null,
    val step: BuilderStep = BuilderStep.Identity,
    val draft: AgentDraftUi = AgentDraftUi(),
    val errors: ImmutableMap<BuilderStep, ImmutableList<FieldError>> = persistentMapOf(),
    val completed: ImmutableSet<BuilderStep> = persistentSetOf(),
    val save: SaveState = SaveState.Idle,                    // Idle | Saving | Saved(at: Instant) | Failed(ErrorUx)
    val model: ModelInfo? = null,
    val tools: ImmutableList<ToolToggleUi> = persistentListOf(),
    val knowledge: ImmutableList<KnowledgeFileUi> = persistentListOf(),
    val test: TestChatUi = TestChatUi(),                     // conversationId?, input, streaming slice key
    val publishing: Boolean = false,
    val limits: AgentLimitsUi = AgentLimitsUi(),
)
@Immutable data class AgentDraftUi(val name: String = "", val description: String = "", val glyph: String = "knot", val tint: AgentTint = AgentTint.Indigo,
    val instructions: String = "", val modelId: ModelId? = null, val knowledgeFileIds: ImmutableList<String> = persistentListOf(),
    val toolIds: ImmutableSet<String> = persistentSetOf(), val starters: ImmutableList<String> = persistentListOf())
enum class AgentTint { Indigo, Dusk, Slate, Teal }   // brand-family tints only (keeps 60-30-10)

sealed interface AgentBuilderIntent {
    data class Edit(val transform: (AgentDraftUi) -> AgentDraftUi) : AgentBuilderIntent
    data class ApplyTemplate(val templateId: String) : AgentBuilderIntent
    data object Next : AgentBuilderIntent
    data object Back : AgentBuilderIntent
    data class GoTo(val step: BuilderStep) : AgentBuilderIntent       // only to completed steps or the current one
    data object PickModel : AgentBuilderIntent                        // → LensRoute("agent:<draftKey>", Mode.Agent)
    data object AddKnowledge : AgentBuilderIntent
    data class RemoveKnowledge(val fileId: String) : AgentBuilderIntent
    data class ToggleTool(val toolId: String, val on: Boolean) : AgentBuilderIntent
    data class TestSend(val text: String) : AgentBuilderIntent
    data object TestStop : AgentBuilderIntent
    data object Publish : AgentBuilderIntent
    data object Exit : AgentBuilderIntent
}
sealed interface AgentBuilderEffect { data class Navigate(val route: Any, val replace: Boolean = false) : AgentBuilderEffect
    data object LaunchFilePicker : AgentBuilderEffect; data class ShowSheet(val sheet: AgentsSheet) : AgentBuilderEffect
    data class Snackbar(val message: String) : AgentBuilderEffect; data class Announce(val message: String) : AgentBuilderEffect }

// detail
@Immutable data class AgentDetailUiState(val agent: AgentHeroUi? = null, val starters: ImmutableList<String> = persistentListOf(),
    val toolBadges: ImmutableList<ToolBadgeUi> = persistentListOf(), val knowledgeCount: Int = 0, val modelGlyph: String? = null,
    val isOwner: Boolean = false, val pinned: Boolean = false, val unavailable: UnavailableReason? = null /* Blocked | Unpublished | Deleted */)
sealed interface AgentDetailIntent { data object StartChat : AgentDetailIntent; data class StarterTapped(val text: String) : AgentDetailIntent
    data object Edit : AgentDetailIntent; data object TogglePin : AgentDetailIntent; data object Delete : AgentDetailIntent; data object Report : AgentDetailIntent }
```

### 4.1 Builder: steps, validation, autosave, publish

| Step | Content | Validation (`BuilderValidator`) |
|------|---------|--------------------------------|
| ① Identity | Name, one-line purpose, glyph and tint (`AgentGlyphPicker`) | Name 2–40 chars after trim. Purpose ≤ 80 chars. Glyph is from the allowed set. |
| ② Instructions | Multi-line editor (mono off) + **template chips**: Tutor · Writer · Coder · Analyst · Translator EN↔BN · Support. Applying a template into a non-empty editor asks for confirmation. Live char counter. | 20–8,000 chars. Server moderation runs at publish. |
| ③ Model | Selected model card + "Change" → `LensRoute("agent:<draftKey>", Mode.Agent)`. The result arrives through `LensStore.lens(key)`. | Required. Tier must be in `limits.allowedTiers` (Bronze: Lite only) and the model must support tools if any tool is on. |
| ④ Knowledge | File list (`FileRepository.upload(ref, FilePurpose.Knowledge)`) with stitch status rings | ≤ `maxKnowledgeFiles`. All files must be `Ready` before publish (processing is allowed while editing). |
| ⑤ Tools | `ToolToggleRow` per `AgentTool` (icon, name, one-line, cost glyph). Plan-locked tools show a lock that opens upgrade. | Only allowed tools. `web_search` and `url_fetch` show a "may cost credits per use" badge. |
| ⑥ Starters | Up to 4 starter chips (`StarterEditor`) | Each 2–80 chars. No duplicates. |
| ⑦ Test | `TestChatPanel`: a compact chat built from `:core:ui` message components against the **draft**, with the Cost Halo on send | Optional. Messages are charged normally. |

**Step machine:**
- `Next` validates the current step. On error it marks the fields and announces the first error, and the step does not advance.
- `GoTo` is allowed only to the current step or completed steps.
- `Publish` requires steps ①–⑥ to be valid.

**Autosave:**
1. Every `Edit` writes `draft` to `SavedStateHandle`, which survives process death.
2. Once Identity is valid, a **debounced (2 s)** `AgentRepository.save(draft)` runs. The first save returns the `agentId`, which is persisted in `SavedStateHandle` from then on.
3. `SaveIndicator` shows Saving, then Saved (a knot glyph and time), or Failed with a retry.
4. `Exit` with unsaved changes forces a save attempt. If it fails, a snackbar says "Kept on this device", and the draft stays in `SavedStateHandle` until the next open.

**Test session:** on entering ⑦, the VM calls `createTestSession(agentId)` (after a forced save) to get a `ConversationId`. Messages go through `MessageRepository.send(SendRequest(conversationId, mode = Mode.Agent, …))`. The `StreamEvent.Tool` events render as `KToolStep` rows. Test conversations never appear in Library.

**Publish:**
- `publish(id)` succeeds: success haptic, then `Navigate(AgentDetailRoute(id), replace = true)`.
- `moderation.blocked`: jump to ② with an inline blocked card (category, policy link).
- `plan.*`: `UpgradeSheet`.
- `validation.failed`: map field errors to their steps.

**Plan cap:**
- In the gallery, `Create` when `mineCount ≥ cap` opens `UpgradeSheet(AgentCap)` and does not open the builder.
- Mid-edit, a server `plan.limit_exceeded` on save shows `CapBanner` in the builder.

## 5. UI composition (wireframe-agnostic)

> Every screen root is `KScreen`. `K*` components take primitives only; model types are converted with the `:core:ui` mappers (`toLensCard`, `toK`).

- **Gallery:**
  - `KTopBar` with a `KSegmented` control (Mine / Featured; Workspace appears only when `workspaceEnabled`).
  - A grid or list of `KAgentCard` (glyph avatar on a tint, name, one-line purpose, model glyph) on canvas.
  - **"Create" is the screen's single accent action** (FAB-style `KPrimaryButton`). It is hidden on Featured.
- **Builder:**
  - A `KStepper` with a stitched progress line at the top (`brandSurface` band). Step content sits on canvas.
  - The bottom bar holds Back (ghost) and Next (brand). **Publish is the accent action** and appears only on the last step and on the Test step.
- **Detail:**
  - A hero `KCard` (`brandStrong`, fold top-start) with a large glyph, name, and description.
  - Starters as `KChip`s, then tool and knowledge `KCapabilityBadge`s, then the version caption.
  - **Start chat** is the accent primary. The overflow menu holds Edit and Delete (owner), Pin, and Report (non-owner).

## 6. Interactions and states

| State | UI |
|-------|----|
| Gallery empty (Mine) | Illustration + "Build a helper that knows you" + Create |
| Gallery loading | `KStitchSkeleton` cards |
| Offline | The gallery shows cached agents. In the builder, server save pauses ("Kept on this device") and Test and Publish are disabled. |
| Agent blocked or unpublished (detail) | `unavailable` state card. Start chat is disabled. The owner sees "Edit to fix". |
| Peek (long-press card) | Sheet: Start, Pin, Edit (owner), Delete (owner). Overflow on the card is the alternative. |
| Delete | Optimistic, 5 s undo (`UndoableDeleter`, see `:feature:library` spec) |
| Starter tap (detail) | `Navigate(ThreadRoute(agentId = id, mode = Mode.Agent, draft = starter))`. The draft is prefilled, **not auto-sent**. |

## 7. Data and dependencies

- `AgentRepository.list / observe / tools / save / publish / delete / createTestSession / setPinned`
- `FileRepository.upload(FilePurpose.Knowledge) / observe / delete`
- `LensStore`, `CatalogRepository.models()`
- `MessageRepository.send / cancel` (test)
- `ConfigRepository.config` (`AgentLimits`), `WalletRepository` (Cost Halo), `CostEstimator`, `ReportRepository`
- **Endpoints:** `GET`/`POST /v1/agents`, `GET`/`PATCH`/`DELETE /v1/agents/{id}`, `POST /v1/agents/{id}/publish`, `GET /v1/agent-tools`, file upload endpoints, conversation messages (SSE).

## 8. Accessibility and localization

- Stepper: each step is a tab-like button reading "Step 3 of 7, Model, completed". Progress is announced on `Next`. Errors are announced and focus moves to the first invalid field.
- The glyph and tint picker uses text labels for each glyph. Tint is never the only differentiator (the glyph shape differs).
- The instructions editor supports Bangla input. The counter counts grapheme clusters (`BreakIterator`), not chars.
- Template text is localized. Agent content entered by users is not translated.

## 9. Performance

- Builder steps live in a `HorizontalPager` with `beyondViewportPageCount = 0`. Each step's composable reads only its slice of state (passed as separate params) to avoid recomposing the whole builder on each keystroke.
- The instructions `TextField` uses `TextFieldState` (BasicTextField2 API). Validation is debounced 150 ms, and the 8k counter uses a cached grapheme count.
- The test chat reuses the throttled streaming slice (33 ms) from `:core:ui`.

## 10. Security and abuse

- No secrets in agent configuration. Instructions are user content: they are moderated server-side at publish, and the client never executes them.
- Tools are offered only from the server catalog. Locked tools can't be enabled client-side, because the server re-validates.
- Report is available on Featured and workspace agents (Play AI policy). The owner can't report their own agent.
- Test-session costs are visible (Cost Halo), so there are no hidden charges.

## 11. Analytics

| Event | Properties |
|-------|------------|
| `agent_builder_step` | `step`, `direction`, `valid` |
| `agent_template_apply` | `template_id` |
| `agent_create` | `tools_count`, `knowledge_count`, `model_tier` (fired on first successful save) |
| `agent_publish` | `result` (ok/blocked/limit) |
| `agent_test_send` | `model_tier` |
| `agent_start_chat` | `source` (detail/starter/peek) |
| `paywall_view` | `source=agent_cap` / `agent_tool` / `agent_tier` |
| `report_submit` | `target=agent` |

## 12. Tests and acceptance checklist

- [ ] `BuilderValidator`: boundary tests for every rule (name 1/2/40/41 chars, instructions 19/20/8000/8001, starters 4/5, disallowed tier on Bronze, tool requires a tools-capable model).
- [ ] `Next` on an invalid step doesn't advance, sets `errors[step]`, and emits `Announce`.
- [ ] Autosave: 5 quick edits produce exactly one `save()` after 2 s, the first save stores the `agentId`, and restoring from `SavedStateHandle` restores the draft and step.
- [ ] Exit with a save failure shows "Kept on this device" and the draft persists.
- [ ] `PickModel` navigates to `LensRoute("agent:<key>", Mode.Agent)`. A `LensStore` update reflects in `model`.
- [ ] Publish blocked by moderation lands on the Instructions step with the blocked card.
- [ ] Gallery `Create` at the cap emits `ShowSheet(Upgrade(AgentCap))` and does not navigate.
- [ ] A starter tap navigates with `draft = starter` and sends nothing.
- [ ] Test step: `createTestSession` is called once. Tool events render as `KToolStep`. Cancel stops the stream.
- [ ] Screenshots: gallery (populated, empty), each builder step (valid, error), test with a tool step, detail (owner, non-owner, blocked), in light/dark × en/bn × font 1.0/2.0.
- [ ] TalkBack: stepper announcements, error focus, glyph picker labels.
