# :feature:library — Implementation Spec

> Folder: `android/feature/library/` · Parent: 02 §5, §7, §9 · Screens: APP-SCR-14 · Backlog: APP-110, APP-206 · Status: Draft v0.1

## 1. Purpose and scope

**Owns:**
- The Library destination with three tabs: **Threads · Images · Files**.
- Search, filters, paged lists, and multi-select (archive, delete, pin) with undo.
- A per-tab empty state.
- A list pane that `:app` can place in list-detail layouts on expanded widths.

**Does not own:**
- The thread, image viewer, and docs screens (other features, reached through routes).
- Global search (`SearchRoute`, `:feature:desk`).
- Paging and data sources (`:core:data`).

## 2. Package and file layout

```
ai.tthoron.feature.library/
├── navigation/LibraryNavigation.kt          # libraryScreen(navigator)
├── LibraryContract.kt / LibraryViewModel.kt
├── selection/SelectionState.kt              # pure multi-select reducer
└── ui/
    ├── LibraryScreen.kt / LibraryContent.kt
    ├── LibraryListPane.kt                   # public pane for :app list-detail
    └── components/{LibraryTabs, FilterChipsRow, ThreadRow, ImageGridCell, FileRow, SelectionTopBar, LibraryEmpty}.kt
```

## 3. Public API

```kotlin
fun NavGraphBuilder.libraryScreen(navigator: AppNavigator)          // LibraryRoute(tab)
@Composable fun LibraryListPane(                                     // used by :app in ListDetailPaneScaffold (≥600 dp)
    selectedId: String?, onOpenThread: (ConversationId, Mode) -> Unit,
    onOpenImage: (String) -> Unit, onOpenFile: (String) -> Unit, modifier: Modifier = Modifier)
```

**Contracts used** (canonical; core/domain §3 and android/SPEC §5):

```kotlin
ConversationRepository.setArchived(id, archived)              // extension
FileRepository.paged(query: FileQuery)                        // FileQuery(text?, purpose?, mimes, statuses) — :core:model
UndoableDeleter.schedule(action: UndoAction, ids: List<String>, windowMs: Long = 5_000): UndoHandle   // application scope; survives VM clear
UndoHandle { fun undo(): Boolean; val committed: Flow<Outcome<Unit>> }
```

`ConversationQuery(text, modes, modelIds, pinnedOnly, archived)` is owned by `:core:model`.

## 4. State model

```kotlin
@Immutable data class LibraryUiState(
    val tab: LibraryTab = LibraryTab.Threads,
    val query: String = "",
    val filters: LibraryFilters = LibraryFilters(),
    val selection: SelectionState = SelectionState(),
    val hidden: ImmutableSet<String> = persistentSetOf(),   // optimistic deletes/archives within undo window
    val offline: Boolean = false,
)
@Immutable data class LibraryFilters(val modes: ImmutableSet<Mode> = persistentSetOf(), val modelIds: ImmutableSet<ModelId> = persistentSetOf(),
                                     val pinnedOnly: Boolean = false, val archived: Boolean = false,
                                     val fileKinds: ImmutableSet<DocKind> = persistentSetOf())
@Immutable data class SelectionState(val active: Boolean = false, val ids: ImmutableSet<String> = persistentSetOf())
// Paged streams exposed separately (not in UiState), each .cachedIn(viewModelScope):
//   threads: Flow<PagingData<ThreadRowUi>>  images: Flow<PagingData<ImageCellUi>>  files: Flow<PagingData<FileRowUi>>

sealed interface LibraryIntent {
    data class TabSelected(val tab: LibraryTab) : LibraryIntent
    data class QueryChanged(val text: String) : LibraryIntent
    data class FiltersChanged(val filters: LibraryFilters) : LibraryIntent
    data class Open(val id: String) : LibraryIntent
    data class LongPress(val id: String) : LibraryIntent      // enters selection
    data class ToggleSelect(val id: String) : LibraryIntent
    data object ClearSelection : LibraryIntent
    data object ArchiveSelected : LibraryIntent              // threads only
    data object PinSelected : LibraryIntent                  // threads only
    data object DeleteSelected : LibraryIntent
    data object Undo : LibraryIntent
}
sealed interface LibraryEffect {
    data class Navigate(val route: Any) : LibraryEffect      // ThreadRoute / ImageStudioRoute / ImageViewerRoute / DocsRoute / DocPreviewRoute
    data class Snackbar(val message: String, val undo: Boolean) : LibraryEffect
}
```

**Open routing:** a thread with `mode` Chat, Write, Code, **Docs**, or Agent opens `ThreadRoute(id, mode)` (Docs Q&A lives in the thread). Image opens `ImageStudioRoute(conversationId)`. An image cell opens `ImageViewerRoute`. A ready file row opens `DocPreviewRoute(fileId, page = 1)`; its overflow has "Manage" → `DocsRoute()`.

**Undo flow:**
1. A bulk action adds the IDs to `hidden`.
2. `UndoableDeleter.schedule(UndoAction.DeleteConversations | ArchiveConversations | DeleteImages | DeleteFiles, ids)` starts.
3. The snackbar shows "3 deleted · Undo".
4. `Undo` calls `handle.undo()` and removes the IDs from `hidden`.
5. When the commit runs, failures are restored and a retry snackbar appears.

## 5. UI composition (wireframe-agnostic)

- **Root:** `KScreen`. Files rows reuse `DocChip` (`:core:ui`).
- **Top:** `KTopBar` (`brandSurface`) with title and search. `LibraryTabs` uses `KSegmented` (brand). `FilterChipsRow` uses `KChip` filters (mode glyphs, model glyphs, pinned, archived).
- **Body (canvas):**
  - **Threads:** `ThreadRow` items (model glyph, title, first-line preview, relative time, pin knot).
  - **Images:** `LazyVerticalGrid` of `KImageTile` with blurhash, 3 columns compact and 5 expanded.
  - **Files:** `FileRow` items (type glyph, name, size and pages, status ring).
- **Selection mode:** `SelectionTopBar` replaces the top bar, showing the count plus Archive, Pin, and Delete icon actions. Delete uses a `danger` tint.
- **Accent:** none in the list. The only accent is the active-tab knot dot. Library is a 60/30/≤5 screen.
- **Expanded (≥ 600 dp):** `:app` hosts `LibraryListPane` and the detail pane. Selection highlights the open item with `brandSurface`.

## 6. Interactions and states

| Interaction | Behavior | Alternative |
|-------------|----------|-------------|
| Long-press item | Enter selection with that item selected | Overflow menu, then "Select" |
| Tap in selection mode | Toggle select | Checkbox semantics (`toggleableState`) |
| Swipe tabs | `HorizontalPager` between tabs | Tab buttons |
| Pull to refresh | Paging `refresh()` | Refresh in the overflow menu |

- **Search:**
  - Threads: server-side trigram search through `ConversationQuery.text`, debounced 250 ms, min 2 chars.
  - Files: `FileQuery.text` (name contains). The `fileKinds` filter maps `DocKind` → `FileQuery.mimes`.
  - Images: the search field is hidden and the tab shows model filters only.
- **Empty states** (illustration + ≤ 8 words + 1 action):
  - Threads: "No chats yet" → New chat (`ThreadRoute()`).
  - Images: "Nothing drawn yet" → `ImageStudioRoute()`.
  - Files: "No files yet" → `DocsRoute()`.
  - Search with no results: "No matches" → Clear filters.
- **Loading:** stitch skeleton rows (shown after > 150 ms).
- **Paging append error:** an inline retry row.
- **Offline:** cached pages show, and multi-select actions queue through `UndoableDeleter` (commit retries when online).

## 7. Data and dependencies

- `ConversationRepository.paged / setPinned / setArchived / delete / restore`
- `ImageRepository.gallery / delete`
- `FileRepository.paged(FileQuery) / delete`
- `CatalogRepository.models()` (filter chips)
- `UndoableDeleter`
- **Endpoints:** `GET /v1/conversations`, `PATCH`/`DELETE /v1/conversations/{id}`, `GET`/`DELETE /v1/images`, `GET`/`DELETE /v1/files`. All use keyset cursors (page size 30).

## 8. Accessibility and localization

- Rows are merged semantics: "⟨title⟩, Claude-family model, 2 minutes ago, pinned". In selection mode each row announces "selected" or "not selected".
- The selection count is announced on change. Bulk actions confirm through a snackbar announcement.
- Relative times are localized ("২ মিনিট আগে"). Sorting is server-defined, so there is no locale collation issue.

## 9. Performance

- `LazyColumn` / `LazyVerticalGrid` use `key = id` and `contentType` per row type. `ThreadRowUi`, `ImageCellUi`, and `FileRowUi` are `@Immutable` and pre-formatted (relative time computed in the mapper, refreshed every minute by a ticker).
- Paging: `pageSize = 30`, `prefetchDistance = 10`, `enablePlaceholders = false`. The tab pager keeps only adjacent tabs composed.
- The `hidden` filter is applied with `PagingData.filter` in the VM, never in the composable.
- Benchmark target: library scroll P95 < 16.6 ms on the low-end device (`libraryScroll`).

## 10. Security and abuse

- Deletes are undoable for 5 s on the client and soft-deleted for 7 days on the server (threads). Image and file deletes are final after the undo window.
- No content previews in notifications or the recents thumbnail when "Hide in recents" is on (setting in `:feature:settings`, enforced by `:app`).
- APP-SEC-18: search queries are never sent to analytics. Only `has_query` is.

## 11. Analytics

`library_view{tab}` · `library_search{tab, has_query}` · `library_filter{tab, filter}` · `library_bulk_action{action, count_bucket}` · `library_undo{action}` · `error_shown{code}`

## 12. Tests and acceptance checklist

- [ ] `SelectionState` reducer: long-press enters selection, toggling the last item exits selection, `ClearSelection` resets.
- [ ] Delete 3 then Undo: no commit is invoked and the items reappear. Without undo, the commit runs once after 5 s, even if the VM is cleared (fake `UndoableDeleter` time control).
- [ ] A partial commit failure restores the failed IDs and shows a retry snackbar.
- [ ] Query debounce: rapid typing triggers a single `paged()` query after 250 ms. Queries under 2 chars don't search.
- [ ] Open routing maps each `Mode` to the correct route.
- [ ] `LibraryListPane` renders in a 840 dp-wide screenshot with a selected item highlighted.
- [ ] Screenshots: each tab populated, empty, no results, selection mode, offline, in light/dark × en/bn × font 1.0/2.0.
- [ ] TalkBack: selection state and bulk-action results are announced. The checkbox semantics are correct.

## Device-only images (overrides earlier sections)

The Images tab reads only the `local_images` index.
