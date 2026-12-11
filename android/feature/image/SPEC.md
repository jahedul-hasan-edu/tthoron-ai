# :feature:image — Implementation Spec

> Folder: `android/feature/image/` · Parent: 02 §6, §7, §16, §17 · Screens: APP-SCR-11 (Image Studio), APP-SCR-12 (Image viewer) · Backlog: APP-201 · Status: Draft v0.1

## 1. Purpose and scope

**Owns:**
- The **Image Studio** destination. It looks and behaves like "Thread in Image mode": same Composer Dock, same Lens bar, same mode swipe.
- Image-mode controls: aspect, style, count, and cost preview ×n.
- Job tracking and the results grid.
- The **Image viewer**: zoom, swipe, save, share, remix, variations, delete, report.

**Does not own:**
- The `KComposerDock`, `KLensBar`, and `KImageTile` components (`:core:designsystem`).
- Model picking (`LensRoute`, `:feature:lens`).
- The gallery tab (`:feature:library`).
- Push routing (`:core:notifications`).
- Job polling and reattach, and the signed-URL cache (`:core:data` `ImageRepository`).

**Why a separate destination:** features cannot import `:feature:thread`. When the user swipes the Lens bar to **Image** in a Thread, the Thread replace-navigates (`navigator.replaceTo`) to `ImageStudioRoute(conversationId, prompt = draft)`. Swiping to any other mode (Chat, Write, Code, Docs, Agent) replace-navigates back to `ThreadRoute(conversationId, mode, draft = prompt)`. Docs Q&A lives in Thread, **not** `DocsRoute`. The dock carries over with a shared-element transition (`sharedBounds(key = "composer-dock")`), so the user sees one continuous surface.

## 2. Package and file layout

```
ai.tthoron.feature.image/
├── navigation/ImageNavigation.kt          # imageStudioScreen(), imageViewerScreen()
├── studio/
│   ├── ImageStudioContract.kt             # UiState, Intent, Effect
│   ├── ImageStudioViewModel.kt            # MviViewModel; job orchestration, estimate, limits
│   ├── JobReducer.kt                      # pure: ImageJobState → JobUi (unit-tested)
│   └── ui/
│       ├── ImageStudioScreen.kt           # stateful: collects state, effects, sheets
│       ├── ImageStudioContent.kt          # stateless, previewable
│       └── components/{AspectChips, StyleSwatches, CountStepper, ResultGrid, JobTile, StudioEmpty}.kt
├── viewer/
│   ├── ImageViewerContract.kt
│   ├── ImageViewerViewModel.kt
│   └── ui/{ImageViewerScreen, ImageViewerContent, ZoomableImage, ViewerActionBar}.kt
├── save/ImageSaver.kt                     # MediaStore (API 29+) / SAF CreateDocument (API 26–28)
├── share/ImageShare.kt                    # copy to cache → FileProvider URI → ACTION_SEND
└── src/main/
    ├── AndroidManifest.xml                # <provider> authority ${applicationId}.images.share (exported=false, grantUriPermissions)
    └── res/xml/image_share_paths.xml      # <cache-path name="share" path="images-share/"/> only
```

## 3. Public API

```kotlin
fun NavGraphBuilder.imageStudioScreen(navigator: AppNavigator)   // destination for ImageStudioRoute
fun NavGraphBuilder.imageViewerScreen(navigator: AppNavigator)   // destination for ImageViewerRoute (android/SPEC §5)
```

**Contracts used** (canonical, in `:core:navigation` / `:core:domain` / android/SPEC §5):

```kotlin
@Serializable data class ImageStudioRoute(val conversationId: String? = null, val prompt: String? = null, val sourceImageId: String? = null)

interface ImageRepository {                                    // android/SPEC §5 + core/domain §3 extensions
    fun job(generationId: String): Flow<ImageJobState>         // reattach to a running/finished job (process death, push open)
    fun conversationImages(id: ConversationId): Flow<List<ImageAsset>>   // studio history + viewer pager
    suspend fun freshUrl(imageId: String, variant: ImageVariant): Outcome<String> // re-sign expired URL (TTL 15 min)
}
```

`ImageRequest`, `AspectRatio` (`Square`, `Portrait`, `Landscape`, `Story`), `ImageQuality`, `ImageStylePreset`, and `ImageJobState` (`Queued | Running(progress) | Done(images, credits) | Failed(error)`) are owned by `:core:model`. The UI's **Blocked** phase is derived from `Failed(error is AppError.ModerationBlocked)`. Style presets come from `ClientConfig.imageStylePresets`.

## 4. State model

```kotlin
// studio/ImageStudioContract.kt
@Immutable data class ImageStudioUiState(
    val conversationId: String? = null,
    val prompt: String = "",
    val model: ModelInfo? = null,                       // from LensStore + CatalogRepository (Mode.Image models only)
    val aspect: AspectRatio = AspectRatio.Square,       // Square 1:1 · Portrait 4:5 · Landscape 16:9 · Story 9:16 (:core:model)
    val style: ImageStylePreset? = null,                // null = "None"; list from ClientConfig.imageStylePresets
    val quality: ImageQuality = ImageQuality.Standard,  // Hd only if plan entitlements.imageHd
    val count: Int = 1,                                 // 1..maxCount (min(4, plan/model cap))
    val maxCount: Int = 4,
    val estimate: CostEstimate? = null,                 // total for `count` images
    val confirmCost: Boolean = false,                   // inline ConfirmCostChip visible
    val submitting: Boolean = false,
    val jobs: ImmutableList<JobUi> = persistentListOf(),          // newest first
    val history: ImmutableList<ImageTileUi> = persistentListOf(), // earlier images in this conversation
    val dataSaver: Boolean = false,
    val offline: Boolean = false,
    val cooldownUntil: Instant? = null,                 // rate_limited → KCooldownRing on Generate
    val banner: BannerUi? = null,
)
@Immutable data class JobUi(val jobId: String /* = generationId */, val phase: JobPhase, val progress: Float?, val slots: Int,
                            val tiles: ImmutableList<ImageTileUi>, val error: ErrorUx?, val blockedCategory: String?)
enum class JobPhase { Queued, Running, Done, Blocked, Failed }
@Immutable data class ImageTileUi(val imageId: String, val thumbUrl: String, val blurhash: String?, val ratio: Float, val a11yLabel: String)

sealed interface ImageStudioIntent {
    data class PromptChanged(val text: String) : ImageStudioIntent
    data class AspectSelected(val aspect: AspectRatio) : ImageStudioIntent
    data class StyleSelected(val style: ImageStylePreset?) : ImageStudioIntent
    data class QualitySelected(val quality: ImageQuality) : ImageStudioIntent
    data class CountChanged(val count: Int) : ImageStudioIntent
    data object OpenLens : ImageStudioIntent
    data object Generate : ImageStudioIntent
    data class ConfirmCost(val dontAskAgain: Boolean) : ImageStudioIntent
    data object DismissCostConfirm : ImageStudioIntent
    data class RetryJob(val jobId: String) : ImageStudioIntent
    data class OpenImage(val imageId: String) : ImageStudioIntent
    data class SwitchMode(val mode: Mode) : ImageStudioIntent       // Lens-bar swipe
    data class ReportJob(val jobId: String) : ImageStudioIntent
}
sealed interface ImageStudioEffect {
    data class Navigate(val route: Any, val replace: Boolean = false) : ImageStudioEffect
    data class ShowSheet(val sheet: StudioSheet) : ImageStudioEffect // InsufficientCredits(required, available) | Upgrade(reason) | Report(target)
    data class Haptic(val kind: HapticKind) : ImageStudioEffect      // Confirm on Generate, Reject on block
    data class Announce(val message: String) : ImageStudioEffect     // a11y polite announcement
}
```

**Job state machine** (per job):

```
Idle ─Generate→ Submitting ─Ok→ Queued ─→ Running(progress 0..1) ─→ Done
                    │                │              ├─→ Blocked (moderation; prompt stays editable; Reject haptic)
                    └─Err→ (sheet/cooldown/banner; no job row)        └─→ Failed (retryable → RetryJob re-submits same request, new idempotency key)
```

- `Submitting` sends `ImageRepository.generate(request)`. `:core:data` generates and persists the idempotency key.
- **Job IDs are stored in `SavedStateHandle`.** After process death, the VM re-collects `ImageRepository.job(id)` for each one.

```kotlin
// viewer/ImageViewerContract.kt
@Immutable data class ImageViewerUiState(
    val images: ImmutableList<ViewerImageUi> = persistentListOf(),
    val index: Int = 0,
    val chromeVisible: Boolean = true,
    val fullRes: ImmutableSet<String> = persistentSetOf(),  // ids allowed to load full quality (data saver gate)
    val busy: ViewerBusy? = null,                          // Saving | Sharing | Deleting
    val pendingDelete: String? = null,                     // undo window
)
@Immutable data class ViewerImageUi(val imageId: String, val thumbUrl: String, val fullUrl: String, val blurhash: String?,
                                    val ratio: Float, val prompt: String, val modelName: String, val a11yLabel: String)
sealed interface ImageViewerIntent { data class PageChanged(val index: Int) : ImageViewerIntent; data object ToggleChrome : ImageViewerIntent
    data object Save : ImageViewerIntent; data object Share : ImageViewerIntent; data object Remix : ImageViewerIntent
    data object Variations : ImageViewerIntent; data object Delete : ImageViewerIntent; data object UndoDelete : ImageViewerIntent
    data object Report : ImageViewerIntent; data object LoadFullQuality : ImageViewerIntent; data class UrlExpired(val imageId: String) : ImageViewerIntent }
sealed interface ImageViewerEffect { data class CreateDocument(val fileName: String) : ImageViewerEffect   // API 26–28 save path
    data class ShareUri(val uri: String) : ImageViewerEffect; data class Navigate(val route: Any) : ImageViewerEffect
    data class Snackbar(val message: String, val undo: Boolean = false) : ImageViewerEffect; data object Close : ImageViewerEffect }
```

## 5. UI composition (wireframe-agnostic)

**Image Studio** (60/30/10). Root is `KScreen`. Dock/lens inputs are primitives built with the `:core:ui` mappers (`toLensBarState`, `toHalo`).
- **Canvas (60%):** the results area, with job groups newest first. Each group is a `LazyVerticalGrid` of `KImageTile` (blurhash placeholder, then thumbnail). A running job shows `slots` placeholder tiles, each with a `KStitchRing` (indeterminate while queued, determinate when progress is known).
- **Brand (30%):**
  - `KTopBar` on `brandSurface`: back, title, lens glyph.
  - `KComposerDock` (`brandStrong`), morphed for Image mode: above the input sit the `AspectChips` row (`KChip` with aspect glyphs) and the `StyleSwatches` row (visual thumbnails with text labels). `CountStepper` (1–4) sits inside the dock.
  - `KLensBar` on top of the dock.
- **Accent (10%):** `KSendButton` ("Generate"), with a Cost Halo reflecting `estimate` × count. Nothing else is accent.

**Image viewer:**
- Full-bleed media on a **fixed dark scrim**, regardless of theme. This is a documented exception for media viewing. The 60-30-10 audit for this screen excludes the image pixels.
- `ViewerActionBar` (`brandSurface`, auto-hides): Save · Share · Remix · Variations · Delete · overflow (Report, details). The prompt and model sit in a collapsible caption.

## 6. Interactions and states

| Interaction | Behavior | Accessible alternative |
|-------------|----------|------------------------|
| Swipe Lens bar | `SwitchMode(m)` for any non-Image mode, then `replaceTo(ThreadRoute(conversationId, m, draft = prompt))` | Mode segmented control in the Lens sheet |
| Tap tile | `ImageViewerRoute(imageId)` (shared-element zoom) | — |
| Long-press tile | Peek sheet: save, share, delete | Overflow icon on each tile |
| Pinch / double-tap (viewer) | Zoom 1×–5×, pan bounded | Custom accessibility actions "Zoom in" / "Zoom out" |
| Horizontal swipe (viewer) | Next or previous image | Previous/next buttons in the chrome |
| Tap (viewer) | Toggle chrome | — |
| **Remix** | Navigate to `ImageStudioRoute(conversationId, prompt = image.prompt)`. The prompt is prefilled and nothing is sent automatically. | — |
| **Variations** | `ImageStudioRoute(conversationId, sourceImageId = id)`. The dock shows a source thumbnail chip. Generate sends `ImageRequest(sourceImageId = id)`. | — |
| **Delete** | Optimistic hide, 5 s undo snackbar, then `ImageRepository.delete` | Undo action is in the snackbar, announced |
| **Save** | API ≥ 29: `MediaStore.Images` insert into `Pictures/Tthoron` (no permission). API 26–28: `CreateDocument("image/webp")` through SAF (no permission). | — |
| **Share** | Download the full image to `cacheDir/images-share/`, get a FileProvider URI, send `ACTION_SEND` with `FLAG_GRANT_READ_URI_PERMISSION`. The cache is cleared on next launch. | — |

**States:**

| State | UI |
|-------|----|
| Empty (new studio) | Stitch illustration + "Describe it. We'll draw it." + 3 tappable example prompts |
| Loading history | `KStitchSkeleton` grid (shown only after > 150 ms) |
| Offline | Offline `KBanner`. Generate is disabled; image jobs are **not** queued in the outbox. Cached thumbnails still show. |
| `credits.insufficient` | `InsufficientCreditsSheet` (top up / upgrade / cheaper lens). Prompt and settings are preserved. |
| `plan.limit_exceeded` (Bronze: images not included; Silver: HD) | `UpgradeSheet(reason = ImagesPerDay)` |
| `plan.model_not_allowed` | The lens shows a lock and tapping it opens `UpgradeSheet` |
| `moderation.blocked` | The job row becomes a blocked card (shield + ≤ 6 words + policy link). Reject haptic. The prompt stays editable. |
| `rate_limited` | `KCooldownRing` on Generate for `Retry-After` |
| Job failed | Per-job error row with **Retry** (retries only that job) |
| Expired URL (403 from CDN) | `UrlExpired`, then `freshUrl()`, then a Coil retry. Silent, at most once per image per minute. |
| Background completion | The job continues server-side. Leaving the screen is allowed. The push notification "Images ready" deep-links to `ImageStudioRoute(conversationId)`, which re-collects `job(id)` and scrolls to the job. |

**Cost confirmation** (APP-PAT-04): an inline `ConfirmCostChip` appears when `CostEstimate.requiresConfirm` (confirm key `"image4"`: count = 4 or HD; see core/domain §4.1), **or** the estimate's `level` is `Notable` (> 25% of available). "Don't ask again" adds `"image4"` to `UserSettings.dismissedCostConfirms`.

## 7. Data and dependencies

- **Repositories:**
  - `ImageRepository.generate / job / conversationImages / freshUrl / delete / gallery`
  - `LensStore.lens(key)` (key = `conversationId ?: "new:image"`)
  - `CatalogRepository.models()` (filter `Mode.Image`)
  - `WalletRepository.wallet()`
  - `ConfigRepository.config` (`imageStylePresets`, limits) and `CatalogRepository.plans()` (current plan `imagesPerDay`, `imageHd`)
  - `SettingsRepository.settings` (`dataSaver`, `dismissedCostConfirms`)
  - `ReportRepository.report`
  - `CostEstimator.estimate`
- **Endpoints** (through `:core:data`):
  - `POST /v1/images/generations` with Idempotency-Key, returns 202 `{generation_id}`
  - `GET /v1/generations/{id}/stream` (`image` progress events) and `GET /v1/generations/{id}`
  - `GET /v1/images`, `DELETE /v1/images/{id}`
  - `POST /v1/reports`
- **Navigation:** `LensRoute(lensKey, Mode.Image)`, `ImageViewerRoute`, `ThreadRoute` (mode switch, via `replaceTo`), `WalletRoute`, `PlansRoute(source = "image_limit")`.

## 8. Accessibility and localization

- **Labels:**
  - Each tile: "Image 2 of 4, ⟨first 60 chars of prompt⟩".
  - Each job: "Generating 4 images, 60%".
  - Style swatches carry text labels (never image-only). Aspect chips read "Square", "Portrait 4 by 5", and so on.
- **Live region (polite):** announces "Generating" at submit and "Images ready" or "Blocked" at the end, not every progress tick.
- **Viewer:** custom actions (zoom in/out, next/previous, save, share, delete, report). The chrome stays visible while TalkBack is on.
- **Font scale 200%:** the dock rows wrap into two lines and the chips scroll horizontally. The Generate button never truncates.
- **Localization:**
  - Style preset names live in `strings.xml` / `values-bn`.
  - Prompts in Bangla are passed through unchanged.
  - File names for saved images use ASCII: `tthoron_<yyyyMMdd_HHmmss>.webp`.

## 9. Performance

- Grid: `LazyVerticalGrid(key = imageId, contentType = "tile" | "job")`. Coil requests are **sized to the tile**. Grids load thumbnails only (WebP).
- **Blurhash** decodes on `Dispatchers.Default` into a 32×32 bitmap held in an `LruCache(64)`. It never decodes on Main.
- **Viewer:**
  - Zoom and pan go through `Modifier.graphicsLayer {}` with deferred reads, so zooming causes no recomposition.
  - The current page loads at full resolution. Neighbors (±1) are prefetched, except under data saver.
  - Decoded size is capped at 2× screen size.
- **Progress updates** are conflated to ≤ 10 per second per job.
- **Data saver** (setting on, or system Data Saver):
  - Thumbnails only. The viewer shows the upscaled thumbnail with a "Load full quality" chip.
  - No prefetch.
  - Count defaults to 1.
- **Budget:** scrolling a 200-image studio has P95 frame time < 16.6 ms on the low-end reference device (benchmark scenario `imageStudioScroll`).

## 10. Security and abuse

- APP-SEC-14: no storage, camera, or media permissions (MediaStore insert on API 29+, SAF on API 26–28). The FileProvider exposes only `cache/images-share/` and is `exported=false`.
- Signed URLs are never logged and never persisted beyond Coil's disk cache. A new URL is requested once the TTL expires.
- APP-SEC-18: analytics never includes prompt text.
- **Report** is available on every generated image, as the Play AI-generated content policy requires (APP-SCR-28 via `ReportSheet`).
- Client-side guards (02 §18): Generate is disabled while submitting, double taps are ignored, count is capped by config, and cost is confirmed for expensive requests.

## 11. Analytics

| Event | Properties |
|-------|------------|
| `image_generate` | `model_tier`, `count`, `aspect`, `style` (preset ID), `confirm_shown` |
| `image_job_result` | `phase` (done/blocked/failed), `duration_ms` |
| `image_save` / `image_share` / `image_remix` / `image_variation` / `image_delete` | `source` (studio/viewer) |
| `report_submit` | `target=image` |
| `paywall_view` | `source=image_limit` |
| `error_shown` | `code` |

## 12. Tests and acceptance checklist

**Unit (Turbine, fakes from `:core:testing`):**
- [ ] `JobReducer` maps every `ImageJobState` to the correct `JobUi`, including `Blocked` carrying its category.
- [ ] `Generate` with `count = 4` shows `confirmCost = true`. `ConfirmCost(dontAskAgain = true)` persists the preference, and the next generation skips the confirm.
- [ ] An `InsufficientCredits` error emits `ShowSheet(InsufficientCredits)` and keeps the prompt, aspect, style, and count.
- [ ] Process death: restoring the VM from `SavedStateHandle` re-collects `job(id)` for every stored job ID.
- [ ] `SwitchMode(Chat)` emits `Navigate(ThreadRoute(conversationId, Chat), replace = true)`.
- [ ] Delete followed by Undo within 5 s never calls `ImageRepository.delete`. With no undo, it is called exactly once after 5 s.
- [ ] `UrlExpired` calls `freshUrl` at most once per image per minute.

**UI and instrumented:**
- [ ] Save works on an API 29+ emulator through MediaStore, with no permission dialog. On API 26–28, the SAF create-document picker appears.
- [ ] The shared FileProvider URI can be read by the receiving app. No other path is exposed.
- [ ] The viewer's TalkBack custom actions work: zoom, next, save, report.

**Screenshots (Roborazzi), light/dark × en/bn × font 1.0/2.0:**
- [ ] Studio states: empty, running (2 jobs), done, blocked, failed, offline, cooldown.
- [ ] Viewer: chrome on and off.

**Benchmark:**
- [ ] `imageStudioScroll` meets P95 < 16.6 ms on the low-end device.
- [ ] Data saver on means no full-resolution request is issued in the grid (verified by MockWebServer request log).

## Device-only images (overrides earlier sections)

Results render from local files after the one-time download. The viewer's "Save to gallery" uses MediaStore. Remix and variations read local bytes. There are no cloud URLs and no `freshUrl`.
