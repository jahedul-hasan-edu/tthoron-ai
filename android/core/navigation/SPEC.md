# :core:navigation — Implementation Spec

> Folder: `android/core/navigation/` · Parent: 02 §5, §6 (APP-PAT-02), §17 (APP-SEC-09) · Screens: all · Backlog: APP-001 · Status: Draft v0.1

## 1. Purpose & scope

**Owns:**
- Type-safe route contracts for every destination.
- Graph identifiers.
- The `AppNavigator` contract and its NavController-backed implementation.
- Deep-link URI patterns and pending-deep-link replay after sign-in.
- Typed result passing.
- Top-level destination metadata (bottom bar and rail).

**Does NOT own:**
- Screens: each `:feature:*` contributes `NavGraphBuilder.<name>Screen(navigator)`.
- The `NavHost` assembly (`:app`).
- Notification → route mapping (`:app`, using `NotificationTarget` from `:core:notifications`).

**Dependencies:** `:core:model` (for `Mode`, `PaymentPurpose`, `LibraryTab`, `SystemScreen`), Navigation Compose (≥ 2.8, type-safe), kotlinx.serialization.

## 2. Package & file layout

```
ai.tthoron.core.navigation/
  Routes.kt            all @Serializable route objects/classes (canonical list §3)
  Graphs.kt            AuthGraph, MainGraph
  TopLevel.kt          TopLevelDestination enum (Desk, Library, Agents, You) + icons/labels refs
  AppNavigator.kt      interface + ComposeAppNavigator (wraps NavHostController)
  DeepLinks.kt         host config, URI patterns, navDeepLink builders, DeepLinkParser
  PendingDeepLink.kt   holder for links received while signed out
  NavResult.kt         NavResultKey<T>, setResult/rememberNavResult
  Transitions.kt       default enter/exit specs reading KMotion (reduced → crossfade)
```

## 3. Public API

```kotlin
// ── canonical routes (android/README §5, verbatim) ──
@Serializable data object OnboardingRoute;  @Serializable data object SignInRoute
@Serializable data class OtpRoute(val challengeId: String, val destination: String); @Serializable data object ProfileSetupRoute
@Serializable data object DeskRoute;        @Serializable data object SearchRoute
@Serializable data class ThreadRoute(val conversationId: String? = null, val mode: Mode = Mode.Chat, val agentId: String? = null, val draft: String? = null,
                                     val fileIds: List<String> = emptyList())   // ≤ 10 IDs; pre-attached ready files (Docs hand-off)
@Serializable data class LensRoute(val lensKey: String, val mode: Mode)
@Serializable data class WeaveRoute(val conversationId: String? = null, val prompt: String)
@Serializable data class ImageStudioRoute(val conversationId: String? = null, val prompt: String? = null, val sourceImageId: String? = null) // :feature:image
@Serializable data class ImageViewerRoute(val imageId: String)
@Serializable data class DocsRoute(val conversationId: String? = null)                    // :feature:docs (document manager)
@Serializable data class DocPreviewRoute(val fileId: String, val page: Int? = null, val snippet: String? = null) // :feature:docs (page preview); snippet ≤ 500 chars
@Serializable data class LibraryRoute(val tab: LibraryTab = LibraryTab.Threads)
@Serializable data object AgentsRoute; @Serializable data class AgentDetailRoute(val agentId: String); @Serializable data class AgentBuilderRoute(val agentId: String? = null)
@Serializable data object YouRoute; @Serializable data object WalletRoute; @Serializable data class PlansRoute(val source: String)
@Serializable data class CheckoutRoute(val purpose: PaymentPurpose, val refId: String); @Serializable data class PaymentResultRoute(val intentId: String)
@Serializable data object UsageRoute; @Serializable data object SettingsRoute; @Serializable data object SecurityRoute; @Serializable data object PrivacyRoute
@Serializable data object WorkspaceRoute; @Serializable data class InviteRoute(val token: String)   // Phase 3; before that → Desk + "coming soon" banner
@Serializable data class SystemRoute(val kind: SystemScreen)   // SystemScreen = ForceUpdate | Maintenance | Restricted | Limited; rendered by :feature:settings

interface AppNavigator { fun navigate(route: Any, popUpToRoot: Boolean = false); fun back(); fun openExternal(url: String) }

// ── additions ──
@Serializable data object AuthGraph;  @Serializable data object MainGraph
fun AppNavigator.replaceTo(route: Any)   // replace the current entry (popUpTo current, inclusive). Used for Thread ⇄ ImageStudio mode switches.
enum class TopLevelDestination(val route: Any) { Desk(DeskRoute), Library(LibraryRoute()), Agents(AgentsRoute), You(YouRoute) }
interface AppNavigatorExt : AppNavigator {
    fun switchTopLevel(dest: TopLevelDestination)            // saveState/restoreState, launchSingleTop
    fun replaceAll(route: Any)                               // clear back stack (sign-in done, sign-out)
    fun <T> setResult(key: NavResultKey<T>, value: T)        // on previous back-stack entry
}
class ComposeAppNavigator(private val nav: NavHostController, private val externalOpener: (String) -> Unit) : AppNavigatorExt
@Serializable data class NavResultKey<T>(val name: String)
object NavResults { val AgentSaved = NavResultKey<String>("agents.saved"); val PlanChanged = NavResultKey<String>("plans.changed")
                    val AskAboutSnippet = NavResultKey<String>("docs.askAbout") }   // shared keys so features never import each other
@Composable fun <T> rememberNavResult(entry: NavBackStackEntry, key: NavResultKey<T>): State<T?>   // consumes once
object DeepLinks { fun host(): String /* BuildConfig.APP_LINK_HOST per flavor */; fun parse(uri: Uri): Any? }
class PendingDeepLink @Inject constructor() { fun stash(route: Any); fun consume(): Any? }
```

**Feature contribution signature (convention):**

```kotlin
fun NavGraphBuilder.threadScreen(navigator: AppNavigatorExt)
```

Each feature registers its own `composable<Route>` and `dialog<Route>` destinations. `:app` calls them inside `navigation<AuthGraph>` and `navigation<MainGraph>`.

## 4. State model

| Graph | Start | Members |
|-------|-------|---------|
| `AuthGraph` | `OnboardingRoute` (first run) or `SignInRoute` | Onboarding, SignIn, Otp, ProfileSetup |
| `MainGraph` | `DeskRoute` | Everything else. `SystemRoute` is reachable from both. |

**Destination types:**

| Route | Type | Notes |
|-------|------|-------|
| `LensRoute` | **`dialog<LensRoute>`** with `DialogProperties(usePlatformDefaultWidth = false, decorFitsSystemWindows = false)` | Content is `KSheetSurface` hosting `KModelLensSheet`. `onDismiss = navigator::back`. Selection is written to `LensStore` (not a nav result). |
| `ImageViewerRoute` | `composable` with a fullscreen transition | Edge-to-edge black is allowed (media) |
| `ImageStudioRoute` | `composable` | Reached by replacing `ThreadRoute` when the Lens bar switches to Image (draft carried in `prompt`), from Desk's Image tile, or from Library's remix. Switching to any non-Image mode replaces it with `ThreadRoute(conversationId, mode, draft)`. |
| `DocsRoute` | `composable` | From Desk's Docs tile or Library's Files. "Ask" → `ThreadRoute(mode = Docs)` with the file attached. |
| `DocPreviewRoute` | `composable` | Opened from a citation in a thread or from the Docs manager |
| `SystemRoute` | `composable` | Back exits the app for `ForceUpdate`/`Maintenance`/`Restricted`. `Limited` pops normally. |
| All others | `composable` | — |

Sheets that are **not** routes (owned by features or `:core:ui`): Attach, Report, InsufficientCredits, Upgrade, Peek, message details, LinkConfirm.

## 5. UI composition

- Top-level bar and rail items come from `TopLevelDestination`. The bar is visible only when the current destination's route class ∈ {DeskRoute, LibraryRoute, AgentsRoute, YouRoute}.
- **Transitions** (`Transitions.kt`):
  - Forward: `slideInHorizontally(1/8 width) + fadeIn` at `KMotion.move` (240 ms).
  - Pop: the reverse.
  - Reduced motion: 120 ms crossfade.
  - Thread opened from the Desk dock uses a shared-element transform (`SharedTransitionLayout` in `:app`, keys defined here as `SharedKeys.dock`, `SharedKeys.threadCard(id)`).

## 6. Interactions & states

### 6.1 Deep links (verified App Links only, `autoVerify = true`, host per flavor)

| URI | → Route | Auth required |
|-----|---------|---------------|
| `https://{host}/t/{conversationId}` | `ThreadRoute(conversationId)` | yes |
| `https://{host}/pay/return?intent={intentId}` (ignores other params) | `PaymentResultRoute(intentId)` | yes |
| `https://{host}/invite/{token}` | `InviteRoute(token)` | yes |
| `https://{host}/agents/{agentId}` | `AgentDetailRoute(agentId)` | yes |

- Registered as `navDeepLink<T>(basePath = "https://$host/…")` on each destination. `:app` declares matching `<intent-filter android:autoVerify="true">` entries and `assetlinks.json` is served by the backend domain.
- **Validation:** `DeepLinks.parse()` accepts only `https`, the exact host, and the known path shapes. IDs must match `^[0-9a-fA-F-]{36}$` (UUID) and invite tokens `^[A-Za-z0-9_-]{16,128}$`. **Invalid links open Desk** and are never forwarded to WebViews or other apps.
- **Signed out:** the parsed route is stashed in `PendingDeepLink` and the user is navigated to `AuthGraph`. After sign-in, `replaceAll(DeskRoute)` runs, then `navigate(consumed)`.
- No sensitive action executes directly from a deep link. Payment return only **opens** the result screen, which then verifies with the backend.

### 6.2 Back and predictive back
- The manifest sets `android:enableOnBackInvokedCallback="true"`. The default predictive-back animations of Navigation Compose are enabled.
- **Rules:**
  - Desk back exits the app.
  - Other top-level tabs go back to Desk (`switchTopLevel(Desk)`).
  - Thread back pops. Any running generation **continues** server-side; there is no confirm dialog.
  - `LensRoute` and sheets: back dismisses.
  - `CheckoutRoute` → `PaymentResultRoute` replaces Checkout (`popUpTo<CheckoutRoute> { inclusive = true }`), so back from the result returns to Wallet or Plans and never re-opens the gateway.
  - After auth completes: `replaceAll(DeskRoute)`. The auth graph is removed from the back stack.
  - Sign-out (`NetworkSignal.SignedOut`): `replaceAll(SignInRoute)`.
- `popUpToRoot = true` in `navigate()` pops to `MainGraph`'s start (`DeskRoute`) before navigating.

### 6.3 Result passing
- `setResult(key, value)` writes to `previousBackStackEntry.savedStateHandle[key.name]`. `rememberNavResult` reads it and removes it (consume-once).
- Used for: `AgentBuilderRoute` → "agent saved" (id) back to the gallery or detail, `PlansRoute` → "plan changed" back to the caller, and `DocPreviewRoute` → `NavResults.AskAboutSnippet` (text) back to the thread composer.
- **Not** used for lens selection, which goes through `LensStore`.

### 6.4 External links
`openExternal(url)` opens Custom Tabs via the injected opener in `:app`. It accepts only `https`. AI-output links reach this **after** `LinkConfirmSheet` (`:core:ui`).

## 7. Data & dependencies

- `PendingDeepLink` is in-memory only. A link lost on process death is acceptable.
- `DeepLinks.host()` comes from `BuildConfig.APP_LINK_HOST`, which `:app` passes in through a Hilt-provided `AppLinkConfig`.

## 8. Accessibility & localization

- Each top-level item has its label from resources and a selected `stateDescription`.
- Screen changes announce the new screen title through `Modifier.semantics { paneTitle = … }` set by each feature's root.
- Back is always reachable with Switch Access and keyboard (`Escape` maps to back on dialogs and sheets).

## 9. Performance

- Route classes are small serializable objects. Do not put large payloads in routes: `ThreadRoute.draft` is ≤ 2 KB and `WeaveRoute.prompt` is ≤ 8 KB. Anything larger goes through a store.
- Top-level switches use `saveState`/`restoreState`, so tab scroll positions are preserved without re-query.

## 10. Security & abuse

- **APP-SEC-09:**
  - Verified App Links only.
  - Strict parsing (§6.1).
  - No `exported` activities other than the launcher and the App Link filter on `MainActivity`.
  - Routes never carry tokens or PII except an OTP `destination` that is already masked (e.g., `+880 1•••••789`) in `OtpRoute`.
- Payment return never trusts query parameters beyond the `intent` ID. Success is decided by the backend (APP-SEC-12).

## 11. Analytics

N/A. Screen views are not tracked automatically. Feature events are listed in 02 §21.

## 12. Tests & acceptance checklist

- [ ] Every route in §3 round-trips through `toRoute<T>()` with defaults (unit test).
- [ ] `replaceTo`: Thread → ImageStudio → Thread leaves a single entry for that conversation on the back stack.
- [ ] `DeepLinks.parse`: valid URIs map to the right routes. Wrong host, `http`, extra path segments, malformed UUIDs, or oversized tokens all produce `null`.
- [ ] A signed-out deep link to `/t/{id}` → Sign-in → after verify, Thread opens with Desk underneath (instrumented test).
- [ ] Checkout → result → back lands on Wallet, not the gateway or Checkout.
- [ ] Back from a non-Desk tab goes to Desk. Back from Desk finishes the activity.
- [ ] The `LensRoute` dialog dismisses on back and scrim tap. The selection appears in Thread through `LensStore` (integration test with a fake store).
- [ ] `rememberNavResult` delivers once and is cleared after a configuration change.
- [ ] A reduced-motion setting yields crossfade transitions (screenshot sequence).
