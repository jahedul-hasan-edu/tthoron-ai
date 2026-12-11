# :feature:docs — Implementation Spec

> Folder: `android/feature/docs/` · Parent: 02 §6 (APP-PAT-10), §7, §9 · Screens: APP-SCR-13 · Backlog: APP-202 · Status: Draft v0.1

## 1. Purpose and scope

**Owns:**
- **`DocsRoute`: the document manager.**
  - Attaching documents, with plan pre-checks.
  - Upload and processing status (stitch rings).
  - The per-file summary card (`FileRef.summary`).
  - Rejected and too-large states.
  - **Ask**, which hands off to the thread: `ThreadRoute(conversationId, mode = Docs, fileIds = [ready ids], draft?)`.
- **`DocPreviewRoute(fileId, page, snippet)`: the page preview.** Renders the page with `PdfRenderer` from the cached local file (`FileRef.sourceUri`), falling back to the snippet only.

**Does not own:**
- **Docs Q&A** (asking, streaming answers, citation stitches). That happens in `ThreadRoute(mode = Docs)` in `:feature:thread`. A citation tap there navigates to `DocPreviewRoute`.
- Doc UI primitives: `DocChip`, `DocSummaryCard`, `CitationStitch` (`:core:ui`).
- Model selection (`LensRoute`).
- The Files tab (`:feature:library`).
- Ingestion (backend).

**Routing:** reached from Desk's Docs tile, Library's Files tab, and thread file chips ("manage files"). The Lens bar's Docs mode does **not** come here; it stays in the thread.

## 2. Package and file layout

```
ai.tthoron.feature.docs/
├── navigation/DocsNavigation.kt                # docsScreen(navigator), docPreviewScreen(navigator)
├── manager/{DocsContract, DocsViewModel}.kt    # files, pre-checks, summary, Ask hand-off
├── preview/{DocPreviewContract, DocPreviewViewModel}.kt
├── precheck/DocPrecheck.kt                     # pure: LocalFileRef + DocLimits → PrecheckResult
├── precheck/PdfPageCounter.kt                  # PdfRenderer page count (IO, 2 s timeout, try/catch)
├── preview/PagePreviewRenderer.kt              # PdfRenderer → Bitmap for a page (local source only)
└── ui/
    ├── DocsScreen.kt / DocsContent.kt          # root KScreen; list of :core:ui DocChip / DocSummaryCard
    ├── DocPreviewScreen.kt / DocPreviewContent.kt
    └── components/{FileList, SuggestionChips, DocsEmpty}.kt
```

## 3. Public API

```kotlin
fun NavGraphBuilder.docsScreen(navigator: AppNavigator)         // DocsRoute
fun NavGraphBuilder.docPreviewScreen(navigator: AppNavigator)   // DocPreviewRoute
// result key lives in :core:navigation (NavResults.AskAboutSnippet) so :feature:thread can consume it without importing this feature
```

**Contracts used** (canonical in android/SPEC §5 / `:core:model`):
- Routes: `DocsRoute(conversationId?)` and `DocPreviewRoute(fileId, page?, snippet?)`. Hand-off target: `ThreadRoute(conversationId?, mode = Docs, fileIds, draft?)`.
- `ClientConfig.docLimits: DocLimits(maxBytes, maxPages, perDay, allowedMimes)`.
- `FileRef`: `status` (`Pending | Uploaded | Scanning | Processing | Ready | Rejected | Failed`), `pages`, `rejectReason`, `summary`, `sourceUri`.

## 4. State model

```kotlin
```kotlin
// manager (DocsRoute)
@Immutable data class DocsUiState(
    val conversationId: ConversationId? = null,         // when opened from a Docs thread
    val files: ImmutableList<DocFileUi> = persistentListOf(),
    val suggestions: ImmutableList<String> = persistentListOf(), // localized question templates, not model-generated
    val limits: DocLimitsUi = DocLimitsUi(),
    val canAsk: Boolean = false,                        // ≥ 1 file Ready
    val banner: BannerUi? = null,
)
@Immutable data class DocFileUi(val id: String?, val localKey: String, val file: FileRef?, val name: String, val kind: DocKind /* Pdf, Docx, Text, Markdown, Csv */,
                                val sizeLabel: String, val pages: Int?, val status: DocFileStatus, val progress: Float?, val reason: ErrorUx?,
                                val summary: String?)
enum class DocFileStatus { Prechecking, Uploading, Scanning, Processing, Ready, Rejected, TooLarge, Failed }

sealed interface DocsIntent {
    data class FilesPicked(val refs: List<LocalFileRef>) : DocsIntent
    data class RemoveFile(val localKey: String) : DocsIntent
    data class RetryFile(val localKey: String) : DocsIntent
    data class Ask(val fileIds: List<String>, val draft: String? = null) : DocsIntent    // → ThreadRoute(mode = Docs)
    data class Summarize(val fileId: String) : DocsIntent                                // → ThreadRoute(..., draft = summarize template); user taps Send
    data class SuggestionTapped(val text: String) : DocsIntent                           // → Ask(readyIds, draft = text)
    data class OpenPreview(val fileId: String) : DocsIntent                              // → DocPreviewRoute(fileId, page = 1)
}
sealed interface DocsEffect {
    data object LaunchPicker : DocsEffect                 // SAF OpenMultipleDocuments(allowedMimes) + takePersistableUriPermission
    data class Navigate(val route: Any) : DocsEffect
    data class ShowSheet(val sheet: DocsSheet) : DocsEffect // Upgrade(reason)
    data class Announce(val message: String) : DocsEffect
}

// preview (DocPreviewRoute)
@Immutable data class DocPreviewUiState(val fileName: String = "", val page: Int? = null, val pageCount: Int? = null,
    val snippet: String? = null, val pageBitmapKey: String? = null, val source: PreviewSource = PreviewSource.Loading /* Loading|LocalPage|SnippetOnly */)
sealed interface DocPreviewIntent { data class PageChanged(val page: Int) : DocPreviewIntent; data object AskAbout : DocPreviewIntent
    data object Copy : DocPreviewIntent; data object Close : DocPreviewIntent }
```

- `AskAbout` calls `navigator.setResult(NavResults.AskAboutSnippet, "“$snippet” — ")` and goes back. The thread prefills its composer with it.

**File state machine:**

```
Picked → Prechecking ─fail→ TooLarge | Rejected(type) (local; no upload, shows upgrade if plan-bound)
              └ok→ Uploading(progress) → Scanning → Processing → Ready
                         │                  └───────────┴─→ Rejected(reason from server) | Failed(retryable)
                         └─network loss→ Failed(retryable) → RetryFile restarts upload (same file sha → server dedupe)
```

## 5. UI composition (wireframe-agnostic)

**Docs manager** (root `KScreen`):
- **Canvas (60%):** the file list. Each file is a `DocChip` row (`:core:ui`): type glyph, truncated name, and a `KStitchRing` (indeterminate for scanning and processing, determinate for uploading; a knot when ready). A ready file expands to a `DocSummaryCard` (`:core:ui`; `surface`, fold top-start) with page count, `FileRef.summary` when present, a "Summarize" chip, and suggestion chips.
- **Brand (30%):** the top bar on `brandSurface`, and an **Ask** `KBrandButton` per ready file plus "Ask all" when ≥ 2 are ready.
- **Accent (10%):** **Add file** (`KPrimaryButton`), the only accent.

**Doc preview** (`DocPreviewRoute`, root `KScreen`, bottom bar hidden):
- Top bar: file name and "Page 14", with page arrows when the page count is known.
- Body: the rendered page image (local PDF source), with the snippet highlighted underneath. Otherwise the snippet alone, with context.
- Actions: "Ask about this" (`KBrandButton`, returns a nav result to the thread) and Copy.

## 6. Interactions and states

| Interaction | Behavior | Alternative |
|-------------|----------|-------------|
| Add file | `LaunchPicker` (SAF; MIME types from `DocLimits.allowedMimes`). No storage permission. | Labelled button |
| Long-press file row | Remove / retry / preview | Row overflow menu |
| Ask / Ask all | `Navigate(ThreadRoute(conversationId, Mode.Docs, fileIds = readyIds))` | Labelled buttons |
| Summarize | `Navigate(ThreadRoute(conversationId, Mode.Docs, fileIds = [id], draft = summarizeTemplate))`. The user sees the Cost Halo and taps Send; nothing is sent automatically. | — |
| Tap a ready file | `DocPreviewRoute(fileId, page = 1)` | Overflow "Preview" |
| (In a thread) tap citation | `:feature:thread` navigates to `DocPreviewRoute(fileId, page, snippet)` | Each stitch is a button: "Source 2, page 14" |

**Pre-checks** (`DocPrecheck`, run before any upload; limits from `ClientConfig`):
1. MIME type is in `allowedMimes`. Otherwise `Rejected(type)`.
2. `size ≤ maxBytes`. Otherwise `TooLarge`, plus an `UpgradeSheet(FileSize)` CTA when a higher plan allows the file.
3. PDF page count via `PdfPageCounter`, capped at 2 s. On timeout or error, the check is skipped and the server enforces the limit. `pages ≤ maxPages`, otherwise `TooLarge(pages)`.
4. The day's doc count, from local usage plus `perDay`. When reached, `UpgradeSheet(DocsPerDay)`.

**States:**

| State | UI |
|-------|----|
| Empty | Illustration + "Drop a document. Ask anything." + "Add file" (accent primary) |
| Processing | Ask is disabled with the hint icon "Reading…". Suggestions are hidden. |
| Ready | Summary card + suggestion chips + Ask enabled |
| Rejected | Row turns `danger` outline + reason icon (type/malware/corrupt) + "Remove" |
| Too large | Row shows a size/page badge + Upgrade link |
| Offline | Banner. Uploads pause and resume, because WorkManager in `:core:data` owns the upload. Ask still navigates; the thread queues the send in the outbox. |

Q&A errors (credits, moderation, stream drops) are handled by the thread (`:feature:thread` §6).

**Page preview (`DocPreviewRoute`):**
- If `FileRef.sourceUri` is present (uploaded from this device, persisted URI permission still valid) and the file is a PDF, `PagePreviewRenderer` renders that page at screen width on `Dispatchers.IO`.
- Otherwise the screen shows the snippet only (`source = SnippetOnly`).
- The server-side page render endpoint is **out of scope (P2)**.

## 7. Data and dependencies

- **Repositories:**
  - `FileRepository.upload(ref, FilePurpose.Attachment)`, `observe(id)`, `paged(FileQuery(purpose = Attachment))`, `delete`
  - `ConfigRepository` (`docLimits`), `CatalogRepository.plans()` (which plan lifts a limit)
- **Endpoints:** `POST /v1/files/uploads` → presigned PUT → `POST /v1/files/{id}/complete` → `GET /v1/files/{id}`.
- **Navigation:** `ThreadRoute(mode = Docs, fileIds, draft)`, `DocPreviewRoute`, `PlansRoute(source = "doc_limit")`.
- **Summarize** prefills a localized template ("Summarize the key points of ⟨file⟩") in the Docs thread. It is charged as a normal message, with the cost shown before Send.

## 8. Accessibility and localization

- File chip label: "⟨name⟩, PDF, 34 pages, processing". Status changes are announced politely (ready, rejected).
- Citation stitches are buttons with clear labels. The preview sheet traps focus and has a labelled Close.
- Suggestions and summary templates are localized (`values-bn`). The snippet keeps its original language.
- Page counts and sizes use locale digits (Bangla digits when the locale is bn).

## 9. Performance

- `PdfPageCounter` and `PagePreviewRenderer` run on `Dispatchers.IO` with a 2 s timeout. Each renderer instance is closed in `finally`. Renders are capped at width = sheet width and `ARGB_8888` ≤ 4 MB, held in an `LruCache(8)`.
- Upload progress is conflated to ≤ 5 updates per second per file.
- The file list is a `LazyColumn(key = localKey)`. No streaming happens on these screens.

## 10. Security and abuse

- **No storage permission.** SAF picker with persisted URI permission only for PDF preview, released when the file is deleted.
- Files go directly to object storage through a presigned URL (`:core:data`). The client never sees bucket credentials.
- Pre-checks only improve UX. The server enforces type, size, pages, and AV scanning (01 §4.17).
- **Snippets are untrusted text.** They render as plain text, with no link auto-detection inside the preview (APP-SEC-11).
- Report on AI answers is provided by the thread.

## 11. Analytics

| Event | Properties |
|-------|------------|
| `doc_upload` | `kind`, `size_bucket`, `pages_bucket`, `result` (ready/rejected/too_large/failed) |
| `doc_summarize` | `source=manager` (template prefilled; the send itself is `message_send` from the thread) |
| `citation_open` | `has_page_render` (emitted by `DocPreviewViewModel`) |
| `paywall_view` | `source=doc_limit` |
| `error_shown` | `code` |

## 12. Tests and acceptance checklist

- [ ] `DocPrecheck` unit tests: allowed and disallowed MIME, size boundary (= max passes, max + 1 fails), page boundary, per-day limit, and a page-counter timeout that is skipped instead of failing.
- [ ] VM: picking 2 files moves each through Uploading → Scanning → Processing → Ready, driven by a fake `FileRepository` flow. `canAsk` becomes true only when ≥ 1 file is Ready.
- [ ] VM: a server `Rejected` shows the reason, and `RemoveFile` deletes the file on the server.
- [ ] VM: `Ask` navigates to `ThreadRoute(conversationId, Mode.Docs, fileIds = readyIds)`. `Summarize` navigates with the localized template as `draft` and sends nothing.
- [ ] Preview VM: with a PDF `sourceUri` it renders the page (`LocalPage`). Without one it shows `SnippetOnly`. `AskAbout` sets `NavResults.AskAboutSnippet` and goes back.
- [ ] Instrumented: the SAF picker returns multiple URIs, the persistable permission is taken, and the upload continues after the app is backgrounded.
- [ ] Screenshots: manager (empty, processing, ready + summary, rejected, too large) and preview (with and without a page render), in light/dark × en/bn × font 1.0/2.0.
- [ ] A11y: TalkBack reads file row status. The preview focus order is header, body, then actions.
