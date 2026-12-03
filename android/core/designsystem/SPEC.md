# :core:designsystem — Implementation Spec

> Folder: `android/core/designsystem/` · Parent: 02 §2.1, §3, §4, §8, §10 · Screens: all · Backlog: APP-003, APP-004 · Status: Draft v0.1

## 1. Purpose & scope

**Owns:**
- The "Kantha" design language as code: tokens (color, type, shape, spacing, motion, haptics, elevation), `KTheme`, bundled fonts, icons, illustrations, model glyphs.
- Every **presentational** `K*` component listed in 02 §8.

**Does NOT own:**
- Business types. This module is **model-agnostic** and takes primitives only, never `:core:model` types.
- Markdown parsing, code highlighting, and charts. Those live in `:core:ui`; their signatures are listed in §3 for completeness.
- ViewModels, navigation, strings for features.

**Dependencies:** Compose (foundation, ui, animation, material3 as base only), `androidx.core`. No `:core:*` modules and no Coil (images arrive as a `Painter`).

## 2. Package & file layout

```
ai.tthoron.core.designsystem/
  theme/      KTheme.kt, KColors.kt, KType.kt, KFonts.kt, KShapes.kt, KSpacing.kt, KMotion.kt, KHaptics.kt, KElevation.kt,
              KCodeColors.kt, Locals.kt (CompositionLocals), ReducedMotion.kt, PrimaryActionGuard.kt
  icon/       KIcons.kt (object of ImageVectors), KModelGlyphs.kt, KIllustrations.kt (AnimatedImageVector refs)
  component/  action/ input/ composer/ message/ progress/ container/ content/ feedback/   (one file per component)
  util/       BlurHash.kt (decoder → ImageBitmap, LRU 64), Modifiers.kt (foldClip, stitchBorder, minTouchTarget)
res/font/     anek_bangla_var.ttf, hind_siliguri_{400,500,600}.ttf, jetbrains_mono_400.ttf   (subset; §9)
res/drawable/ avd_onboarding_*.xml, avd_empty_*.xml   (animated vector illustrations)
assets/licenses/ OFL-AnekBangla.txt, OFL-HindSiliguri.txt, OFL-JetBrainsMono.txt
src/test/     ExportTokensTest.kt   # Gradle task `exportTokens` → build/tokens/kantha-tokens.json (light, dark, families)
```

- **`exportTokens`** writes `kantha-tokens.json` from the Kotlin `KColors` tokens. Shape: `{light:{token:hex}, dark:{…}, families:{token: dominant|brand|accent|semantic}}`. It is the only palette source for the 60-30-10 tool (`android/tools/color-coverage/`, see core/testing §4.1). CI runs it before the coverage step.
- `SecureScreen` and `obscuredTouchGuard` are **not** here (they touch the window, not tokens); they live in `:core:ui`.

## 3. Public API

### 3.1 Theme and tokens

```kotlin
@Composable fun KTheme(
    darkTheme: Boolean = isSystemInDarkTheme(),
    bangla: Boolean = LocalConfiguration.current.locales[0].language == "bn",
    reducedMotion: Boolean = rememberSystemReducedMotion(),   // ANIMATOR_DURATION_SCALE == 0 || app setting (OR-ed by :app)
    content: @Composable () -> Unit,
)
object KTheme { val colors: KColors @Composable get; val type: KType @Composable get; val shapes: KShapes @Composable get
                val spacing: KSpacing @Composable get; val motion: KMotion @Composable get; val haptics: KHaptics @Composable get }
@Composable fun KScreen(modifier: Modifier = Modifier, content: @Composable () -> Unit)   // screen root: gutters, PrimaryActionGuard scope
```

### 3.2 Colors (02 §3.2, exact)

```kotlin
@Immutable data class KColors(
  val canvas: Color, val surface: Color, val surfaceSunken: Color, val hairline: Color, val ink: Color, val inkMuted: Color,   // 60%
  val brand: Color, val brandSurface: Color, val brandStrong: Color, val onBrandStrong: Color, val onBrandSurface: Color,       // 30%
  val accent: Color, val accentStrong: Color, val onAccent: Color,                                                             // 10%
  val success: Color, val danger: Color, val onDanger: Color, val scrim: Color, val focusRing: Color, val isDark: Boolean)
```

| Token | Light | Dark |
|---|---|---|
| canvas · surface · surfaceSunken | `#F7F5F0` · `#FFFDF9` · `#EFECE5` | `#0E1117` · `#151922` · `#0A0C11` |
| hairline · ink · inkMuted | `#E2DED5` · `#14161C` · `#5B5F6B` | `#262B36` · `#ECEAE4` · `#9DA3B0` |
| brand · brandSurface · brandStrong | `#2B3A67` · `#E4E8F4` · `#2B3A67` | `#9DAEF0` · `#1C2340` · `#26305A` |
| onBrandStrong · onBrandSurface | `#FFFFFF` · `#1E2A4F` | `#E3E8FB` · `#E3E8FB` |
| accent · accentStrong · onAccent | `#F2A93B` · `#A35F00` · `#1A1300` | `#F5B451` · `#FFCB7A` · `#1A1300` |
| success · danger · onDanger | `#2E7D5B` · `#B3261E` · `#FFFFFF` | `#5CC08F` · `#F2958E` · `#1A0605` |
| scrim · focusRing | `#000000` @40% · = brand | `#000000` @60% · = brand |

**Usage rules:**
- Raw `accent` is never used for text or ≤ 2 dp strokes on light `canvas`. Use `accentStrong` there.
- `KCodeColors` (light/dark) derives only from these tokens: keyword = brand, string = success, number = accentStrong, comment = inkMuted, type = onBrandSurface (light) or brand (dark), punctuation = ink.

### 3.3 Typography (02 §3.3)

```kotlin
@Immutable data class KType(val display: TextStyle, val headline: TextStyle, val title: TextStyle, val body: TextStyle,
    val bodySmall: TextStyle, val label: TextStyle, val caption: TextStyle, val code: TextStyle)
fun kType(bangla: Boolean): KType   // bn: lineHeight × 1.1 on every style
```

| Style | Family | Size / line (sp) | Weight | Extras |
|---|---|---|---|---|
| display | Anek Bangla (variable) | 34 / 40 | 600 | `wdth` 100 |
| headline | Anek Bangla | 26 / 32 | 600 | |
| title | Anek Bangla | 20 / 26 | 600 | |
| body | Hind Siliguri | 16 / 24 | 400 | `LineBreak.Paragraph`, `Hyphens.None` |
| bodySmall | Hind Siliguri | 14 / 20 | 400 | |
| label | Hind Siliguri | 13 / 16 | 500 | |
| caption | Hind Siliguri | 12 / 16 | 400 | |
| code | JetBrains Mono | 14 / 20 | 400 | `fontFeatureSettings = "calt 0"` (no ligatures) |

- `LineHeightStyle(Alignment.Center, Trim.None)` applies everywhere, so Bengali matras never clip.
- Sizes are always in `sp`.

### 3.4 Shape, spacing, elevation, motion, haptics

```kotlin
@Immutable data class KShapes(val xs: Dp = 6.dp, val sm: Dp = 10.dp, val md: Dp = 16.dp, val lg: Dp = 20.dp, val xl: Dp = 28.dp) {
  val foldTopStart  = RoundedCornerShape(topStart = xs, topEnd = lg, bottomEnd = lg, bottomStart = lg)   // cards
  val foldBottomEnd = RoundedCornerShape(topStart = lg, topEnd = lg, bottomEnd = xs, bottomStart = lg)   // user tags
  val foldTopEnd    = RoundedCornerShape(topStart = lg, topEnd = xs, bottomEnd = lg, bottomStart = lg)   // composer dock
  val sheet         = RoundedCornerShape(topStart = xl, topEnd = xl)
  val pill          = RoundedCornerShape(50) }
enum class KFold { TopStart, BottomEnd, TopEnd, None }
@Immutable data class KSpacing(val xxs: Dp = 4.dp, val xs: Dp = 8.dp, val sm: Dp = 12.dp, val md: Dp = 16.dp, val lg: Dp = 24.dp,
    val xl: Dp = 32.dp, val xxl: Dp = 48.dp, val gutter: Dp /* 16 compact, 20 ≥600dp */, val readingMaxWidth: Dp = 680.dp, val minTouch: Dp = 48.dp)
object KElevation { val dockShadow = ShadowSpec(blur = 8.dp, alpha = 0.06f, offsetY = 2.dp) }   // the only shadow in the system
@Immutable data class KMotion(val reduced: Boolean) {
  val press = 90; val quick = 160; val move = 240; val reducedCrossfade = 120                        // ms
  val standard = CubicBezierEasing(0.2f, 0f, 0f, 1f); val emphasizedDecelerate = CubicBezierEasing(0.05f, 0.7f, 0.1f, 1f)
  val sheetSpring = spring<Float>(dampingRatio = 0.85f, stiffness = 380f)
  val stitchPeriodMs = 600 /* one dash+gap cycle */
  fun <T> tween(ms: Int): FiniteAnimationSpec<T> = if (reduced) snap() else tween(ms, easing = standard)
  fun screenEnter(): EnterTransition; fun screenExit(): ExitTransition   // reduced → fadeIn/Out(120) only
}
interface KHaptics { fun tick(); fun confirm(); fun complete(); fun reject() }
```

**Haptics mapping** (all via `View.performHapticFeedback`, which respects the system setting):

| Call | Constant | Fallback |
|------|----------|----------|
| `tick` | `SEGMENT_TICK` (34+) | `CLOCK_TICK` |
| `confirm` | `CONFIRM` (30+) | `VIRTUAL_KEY` |
| `complete` | two `CLOCK_TICK`s, 80 ms apart | — |
| `reject` | `REJECT` (30+) | `LONG_PRESS` |

**Reduced motion:** when `KMotion.reduced` is true:
- All transitions become a 120 ms crossfade.
- `KStitchLine` renders static.
- Shake animations become a color flash.
- Shared-element transforms are disabled.

### 3.5 One-accent rule (enforcement)

- `KScreen` provides `LocalPrimaryActionGuard`. Each `KPrimaryButton` registers while composed.
- **Debug builds:** more than one registered button in the same `KScreen` triggers `error("KPrimaryButton: max one per screen")` in tests and a logcat warning at runtime.
- **Release builds:** no-op.
- `KSendButton` counts as the screen's primary.

### 3.6 Icons (`KIcons`, 24 dp grid, 1.75 dp stroke, round caps; `*Filled` variant for selected states)

**Navigation and actions:** Desk, Library, Agents, You, Back, Close, More, Search, Send, Stop, Plus, Camera, Photo, File, Copy, Regenerate, Lens, ThumbUp, ThumbDown, Share, Pin, Unpin, Edit, Delete, Undo, Archive, Download, Expand, Collapse, Fullscreen, WrapText, ChevronUp, ChevronDown, ChevronStart, ChevronEnd, ArrowDown, Tune, Refresh, Upload, Logout, QrCode, Invite.

**Modes:** Chat, Write, Code, Image, Docs, Agent, Weave, Knot, Branch.

**Commerce and settings:** Wallet, Plan, Usage, Settings, Security, Lock, Fingerprint, Bell, Language, Theme, DataSaver, Privacy, Export, Help, Info, Device, Workspace, Card, MobileWallet.

**Status:** Check, Warning, ErrorCircle, Shield, Clock, CloudOff, Flag (report), Citation, Tool, Star.

**Capabilities:** CapVision, CapFiles, CapCode, CapReasoning, CapImages, CapBangla, CapTools, CapFast.

**Aspect ratios:** Aspect1x1, Aspect4x5, Aspect16x9, Aspect9x16.

**Stitch variants** (dashed strokes, in-progress states): SendStitch, UploadStitch, SyncStitch.

Total: 85 vectors.

- **Model glyphs:** `KModelGlyphs.forFamily(family: String): ImageVector`. There are 8 abstract geometric marks (knot, prism, arc, lattice, petal, chevron-stack, orbit, grid), mapped by a catalog-provided family key. Unknown families get the knot. **No provider logos** (APP-D5).
- **Illustrations:** `KIllustration` = OnboardingMany, OnboardingCost, OnboardingPay, EmptyThreads, EmptyImages, EmptyFiles, EmptyAgents, NoResults, Offline. Each is an `AnimatedImageVector`, two-tone (brand lines and one accent knot), played once, and static when reduced.

### 3.7 Components (complete list per 02 §8; all `modifier: Modifier = Modifier`)

```kotlin
// ACTIONS
@Composable fun KPrimaryButton(text: String, onClick: () -> Unit, modifier: Modifier, icon: ImageVector? = null, enabled: Boolean = true, loading: Boolean = false)
@Composable fun KBrandButton(text: String, onClick: () -> Unit, modifier: Modifier, icon: ImageVector? = null, enabled: Boolean = true, loading: Boolean = false)
@Composable fun KGhostButton(text: String, onClick: () -> Unit, modifier: Modifier, icon: ImageVector? = null, enabled: Boolean = true, destructive: Boolean = false)
@Composable fun KIconButton(icon: ImageVector, contentDescription: String, onClick: () -> Unit, modifier: Modifier, enabled: Boolean = true,
                            tint: Color = KTheme.colors.inkMuted, selected: Boolean = false, tooltip: String? = contentDescription)
@Immutable sealed interface SendButtonState { data class Idle(val enabled: Boolean) : SendButtonState; data object Sending : SendButtonState
    data object Streaming : SendButtonState; data class Cooldown(val remainingSec: Int, val totalSec: Int) : SendButtonState }
@Immutable data class CostHaloState(val fraction: Float /*0..1 of balance*/, val label: String /*"about 12 credits"*/, val high: Boolean /*>0.25*/)
@Composable fun KSendButton(state: SendButtonState, onSend: () -> Unit, onStop: () -> Unit, modifier: Modifier,
                            halo: CostHaloState? = null, onLongPress: (() -> Unit)? = null, onDark: Boolean = true)
// INPUTS
@Composable fun KTextField(value: TextFieldValue, onValueChange: (TextFieldValue) -> Unit, modifier: Modifier, placeholder: String? = null,
    leading: (@Composable () -> Unit)? = null, trailing: (@Composable () -> Unit)? = null, error: String? = null, singleLine: Boolean = false,
    maxLines: Int = 6, mono: Boolean = false, onDark: Boolean = false, keyboardOptions: KeyboardOptions = KeyboardOptions.Default,
    keyboardActions: KeyboardActions = KeyboardActions.Default, enabled: Boolean = true)
@Composable fun KOtpField(code: String, onCodeChange: (String) -> Unit, modifier: Modifier, length: Int = 6, error: Boolean = false, enabled: Boolean = true)
@Composable fun KSearchField(query: String, onQueryChange: (String) -> Unit, onSearch: () -> Unit, modifier: Modifier, placeholder: String)
@Composable fun KToggle(checked: Boolean, onCheckedChange: (Boolean) -> Unit, label: String, modifier: Modifier, icon: ImageVector? = null, enabled: Boolean = true)
@Immutable data class KSegment<T>(val value: T, val label: String, val icon: ImageVector? = null)
@Composable fun <T> KSegmented(options: ImmutableList<KSegment<T>>, selected: T, onSelect: (T) -> Unit, modifier: Modifier)
@Composable fun KSlider(value: Float, onValueChange: (Float) -> Unit, label: String, modifier: Modifier, valueRange: ClosedFloatingPointRange<Float> = 0f..1f, steps: Int = 0, valueLabel: (Float) -> String)
enum class KChipVariant { Filter, Mode, Aspect, Style }
@Composable fun KChip(label: String?, onClick: () -> Unit, modifier: Modifier, icon: ImageVector? = null, selected: Boolean = false,
                      variant: KChipVariant = KChipVariant.Filter, swatch: Painter? = null, enabled: Boolean = true, contentDescription: String? = label)
// COMPOSER
@Immutable data class KLensBarState(val modelName: String, val glyph: ImageVector, val modeIcon: ImageVector, val modeLabel: String, val degraded: Boolean)
@Composable fun KLensBar(state: KLensBarState, onClick: () -> Unit, onSwipeMode: (forward: Boolean) -> Unit, modifier: Modifier)
@Composable fun KComposerDock(text: TextFieldValue, onTextChange: (TextFieldValue) -> Unit, lens: KLensBarState, send: SendButtonState,
    onSend: () -> Unit, onStop: () -> Unit, onAttach: () -> Unit, onLensClick: () -> Unit, onSwipeMode: (Boolean) -> Unit, modifier: Modifier,
    halo: CostHaloState? = null, onSendLongPress: (() -> Unit)? = null, collapsed: Boolean = false, onExpand: (() -> Unit)? = null,
    placeholder: String, mono: Boolean = false, accessory: (@Composable () -> Unit)? = null, attachments: (@Composable RowScope.() -> Unit)? = null)
@Immutable data class KLensCard(val id: String, val name: String, val glyph: ImageVector, val badges: ImmutableList<KCapability>,
    val speed: Int, val quality: Int, val cost: Int /*1..5*/, val locked: Boolean, val lockLabel: String?, val degraded: Boolean)
@Immutable data class KLensGroup(val title: String, val cards: ImmutableList<KLensCard>)
@Composable fun KModelLensSheet(groups: ImmutableList<KLensGroup>, selectedId: String, onSelect: (String) -> Unit, onLockedClick: (String) -> Unit,
    onTune: () -> Unit, modeSegments: (@Composable () -> Unit)?, modifier: Modifier, asList: Boolean = false)  // content only; host in KSheet/KSheetSurface
enum class KAttachmentStatus { Uploading, Processing, Ready, Rejected }
@Composable fun KAttachmentChip(name: String, icon: ImageVector, status: KAttachmentStatus, modifier: Modifier, progress: Float? = null, onRemove: (() -> Unit)? = null)
// MESSAGES
enum class KSendStatus { Sent, Queued, Failed }
@Composable fun KUserTag(text: String, modifier: Modifier, status: KSendStatus = KSendStatus.Sent, attachments: (@Composable () -> Unit)? = null)
@Composable fun KAiResponse(live: Boolean, modifier: Modifier, header: (@Composable () -> Unit)? = null, footer: (@Composable () -> Unit)? = null,
                            content: @Composable ColumnScope.() -> Unit)   // leading stitch rule: live→animated accent; done→hairline + end knot
@Composable fun KCodeBlock(code: AnnotatedString, language: String?, onCopy: () -> Unit, modifier: Modifier, wrap: Boolean = false,
                           onToggleWrap: () -> Unit = {}, onExpand: (() -> Unit)? = null, collapsedMaxLines: Int = 30)
@Composable fun KCitationStitch(n: Int, onClick: () -> Unit, contentDescription: String, modifier: Modifier)
enum class KToolState { Running, Done, Error }
@Composable fun KToolStep(name: String, icon: ImageVector, state: KToolState, modifier: Modifier, summary: String? = null, expanded: Boolean = false, onToggle: () -> Unit = {})
@Composable fun KKnotSwitcher(index: Int, count: Int, onPrevious: () -> Unit, onNext: () -> Unit, modifier: Modifier)
@Immutable data class KAction(val icon: ImageVector, val label: String, val onClick: () -> Unit, val enabled: Boolean = true)
@Composable fun KMessageActions(actions: ImmutableList<KAction>, modifier: Modifier)
// KMarkdown → :core:ui (see its SPEC)
// PROGRESS
enum class KStitchOrientation { Horizontal, Vertical }
@Composable fun KStitchLine(modifier: Modifier, progress: Float? = null /*null = indeterminate*/, color: Color = KTheme.colors.accent,
    orientation: KStitchOrientation = KStitchOrientation.Horizontal, thickness: Dp = 2.dp, dash: Dp = 6.dp, gap: Dp = 4.dp, animated: Boolean = true, endKnot: Boolean = false)
@Composable fun KStitchRing(modifier: Modifier, progress: Float? = null, size: Dp = 24.dp, contentDescription: String? = null)
@Composable fun KStitchSkeleton(modifier: Modifier, lines: Int = 3, showAfterMs: Long = 150)
enum class KMeterKind { Daily, Plan, Promo, Topup }
@Immutable data class KMeterSegment(val fraction: Float, val kind: KMeterKind, val expiryKnotAt: Float? = null)
@Composable fun KCreditMeter(segments: ImmutableList<KMeterSegment>, valueLabel: String, low: Boolean, onClick: () -> Unit, modifier: Modifier)
@Composable fun KCooldownRing(remainingSec: Int, totalSec: Int, modifier: Modifier, size: Dp = 40.dp)
// CONTAINERS
@Composable fun KCard(modifier: Modifier, fold: KFold = KFold.TopStart, color: Color = KTheme.colors.surface, onClick: (() -> Unit)? = null,
                      onLongClick: (() -> Unit)? = null, onClickLabel: String? = null, content: @Composable ColumnScope.() -> Unit)
@Composable fun KSheet(onDismiss: () -> Unit, modifier: Modifier, title: String? = null, showHandle: Boolean = true, content: @Composable ColumnScope.() -> Unit)        // self-hosting (Dialog)
@Composable fun KSheetSurface(onDismiss: () -> Unit, modifier: Modifier, title: String? = null, showHandle: Boolean = true, content: @Composable ColumnScope.() -> Unit) // for nav dialog destinations
@Composable fun KDialog(title: String, text: String, confirmLabel: String, onConfirm: () -> Unit, dismissLabel: String, onDismiss: () -> Unit, destructive: Boolean = true)
@Composable fun KTopBar(modifier: Modifier, title: String? = null, onBack: (() -> Unit)? = null, onTitleClick: (() -> Unit)? = null, tinted: Boolean = false, actions: @Composable RowScope.() -> Unit = {})
@Immutable data class KNavItem(val icon: ImageVector, val selectedIcon: ImageVector, val label: String, val badge: Boolean = false)
@Composable fun KNavBar(items: ImmutableList<KNavItem>, selectedIndex: Int, onSelect: (Int) -> Unit, modifier: Modifier)
@Composable fun KNavRail(items: ImmutableList<KNavItem>, selectedIndex: Int, onSelect: (Int) -> Unit, modifier: Modifier, header: (@Composable () -> Unit)? = null)
enum class KBannerKind { Offline, Maintenance, Limited, Stale, Info }
@Composable fun KBanner(kind: KBannerKind, text: String, modifier: Modifier, action: KAction? = null)
// CONTENT
@Composable fun KThreadCard(title: String, preview: String, glyph: ImageVector, timeLabel: String, onClick: () -> Unit, modifier: Modifier, pinned: Boolean = false, onLongClick: (() -> Unit)? = null, onMore: (() -> Unit)? = null)
@Composable fun KAgentCard(name: String, purpose: String, avatar: ImageVector, avatarTint: Color, modelGlyph: ImageVector, onClick: () -> Unit, modifier: Modifier, onLongClick: (() -> Unit)? = null, onMore: (() -> Unit)? = null)
@Immutable data class KEntitlement(val icon: ImageVector, val label: String, val included: Boolean)
@Composable fun KPlanCard(name: String, priceLabel: String, periodLabel: String, entitlements: ImmutableList<KEntitlement>, onSelect: () -> Unit, modifier: Modifier, current: Boolean = false, recommended: Boolean = false, hero: Boolean = false)
@Composable fun KPaymentMethodTile(name: String, onClick: () -> Unit, modifier: Modifier, logo: Painter? = null, fallbackIcon: ImageVector = KIcons.Card, selected: Boolean = false, enabled: Boolean = true)
@Composable fun KImageTile(painter: Painter?, blurHash: String?, aspectRatio: Float, contentDescription: String, onClick: () -> Unit, modifier: Modifier, progress: Float? = null, onLongClick: (() -> Unit)? = null)
@Composable fun KModelGlyph(family: String, modifier: Modifier, size: Dp = 20.dp, tint: Color = KTheme.colors.brand)
enum class KCapability { Vision, Files, Code, Reasoning, Images, Bangla, Tools, Fast }
@Composable fun KCapabilityBadge(capability: KCapability, label: String, modifier: Modifier, showLabel: Boolean = false)
@Composable fun KAvatar(modifier: Modifier, initials: String? = null, painter: Painter? = null, glyph: ImageVector? = null, size: Dp = 32.dp, contentDescription: String?)
// FEEDBACK
@Composable fun KSnackbarHost(state: SnackbarHostState, modifier: Modifier)   // KSnackbar visuals; Undo action; 5 s default
@Composable fun KEmptyState(illustration: KIllustration, line: String, modifier: Modifier, actionLabel: String? = null, onAction: (() -> Unit)? = null)
@Composable fun KErrorState(icon: ImageVector, title: String, actionLabel: String, onAction: () -> Unit, modifier: Modifier, details: String? = null)
@Composable fun KTooltip(text: String, modifier: Modifier, content: @Composable () -> Unit)
// DATA VIZ → KBarChart, KDonut, KSparkline in :core:ui (DS supplies KChartPalette)
```

## 4. State model

- Components are stateless. Callers hoist all state.
- Internal UI-only state (pressed, tooltip visibility, sheet drag offset, OTP focus index) is held with `remember` and never leaks out.
- Every parameter type is `@Immutable` or `@Stable`, and lists use `ImmutableList`. The Compose compiler report must show **all components skippable** (§12).

## 5. UI composition

**60-30-10 role per component:**
- **Dominant (60%):** `KAiResponse`, `KCard`, `KSheet`, `KTextField` (default), `KEmptyState`, lists.
- **Brand (30%):**
  - `KComposerDock` (`brandStrong`, `foldTopEnd`, dockShadow).
  - `KUserTag` (`brandSurface`, `foldBottomEnd`).
  - `KNavBar`/`KNavRail` (`brandSurface`).
  - `KTopBar(tinted)`.
  - `KChip(selected)` (`brandSurface` fill, brand text).
  - `KPlanCard(hero)` (`brandStrong`).
  - `KBrandButton`.
- **Accent (10%):**
  - Fills: `KPrimaryButton`, `KSendButton`, `KCreditMeter` fill, the `KNavBar` active knot dot, live `KStitchLine`.
  - `accentStrong` for: Cost Halo when `high`, low meter, `KCooldownRing` on light.

**Component specifics:**
- **`KSendButton`:**
  - 48 dp circle with an `accent` fill and `onAccent` icon.
  - **Cost Halo:** a 2 dp ring drawn in `drawBehind` around the button. Sweep = `fraction × 360°` in `accent`, or `accentStrong` when `high`.
  - **Stop morph:** `Streaming` state crossfades Send to Stop in 160 ms and morphs the shape from a circle to a `sm`-rounded square.
  - `Cooldown` renders `KCooldownRing` inside and disables the button.
  - `Sending` shows `SendStitch` spinning (static when reduced).
  - Long-press triggers `onLongPress` (Weave entry or exact estimate).
- **`KStitchLine`:**
  - Drawn with `Modifier.drawWithCache` + `PathEffect.dashPathEffect(floatArrayOf(dash, gap), phase)`.
  - `phase` comes from `rememberInfiniteTransition().animateFloat(…)` and is **read only inside the draw lambda**, so it invalidates draw and never triggers recomposition or relayout.
  - `endKnot` draws a 4 dp filled circle at the end.
  - Determinate `progress` clips the path length.
- **`KAiResponse`:** no container. A 2 dp leading rule with 12 dp spacing to the content. Content width is capped at `readingMaxWidth`.
- **`KComposerDock`:**
  - Input auto-grows up to 6 lines, then scrolls. Hardware `Enter` sends and `Shift+Enter` inserts a newline (`onPreviewKeyEvent`).
  - `collapsed = true` renders a single-line, tap-to-expand pill (Desk).
  - The `accessory` slot hosts mode controls (aspect and style chips for Image).
  - `onDark` text field colors are `onBrandStrong` and `brandSurface` @12%.
- **`KSheet` and `KSheetSurface`:**
  - `sheet` shape, `surface` color, `scrim` backdrop, handle 32×4 dp.
  - Drag to dismiss via `AnchoredDraggable`.
  - Insets: `navigationBars` + `ime`.
  - `KSheet` wraps a `Dialog(usePlatformDefaultWidth = false, decorFitsSystemWindows = false)`. `KSheetSurface` is the same visual without the `Dialog`, used inside nav `dialog<>` destinations.
- **`KNavBar`:** 4 items, icon + label. The selected item uses the filled icon in `brand` plus a 6 dp accent knot under the icon. 80 dp tall + insets.

## 6. Interactions & states

| Component | States | Gesture | Accessible alternative |
|-----------|--------|---------|------------------------|
| Buttons | enabled · pressed (90 ms scale 0.97 + tone) · focused (2 dp focusRing) · disabled (38% alpha) · loading (stitch ring, label kept for a11y) | tap | `Role.Button` |
| KIconButton | + selected | tap · long-press tooltip | `contentDescription` required (non-null) |
| KLensBar | normal · degraded (warning dot) | tap opens sheet · horizontal swipe changes mode (fling > 48 dp) | `customActions`: "Next mode", "Previous mode" |
| KOtpField | empty · typing · error (shake 3× 6 dp, or a danger flash when reduced) · disabled | paste fills all | One `TextField` semantics, `ContentType.SmsOtpCode` |
| KKnotSwitcher | first · middle · last | tap arrows | "Version 2 of 3", previous/next buttons |
| KCard | normal · pressed · long-press (haptic tick) | tap · long-press (Peek) | `onClickLabel`, overflow `onMore` always present |
| KSheet | settling · expanded · dismissing | drag · scrim tap · back | Close via back or Escape |
| KStitchSkeleton | hidden (< 150 ms) · shimmer | — | `contentDescription` "Loading" (single node) |

## 7. Data & dependencies

N/A. This module has no data layer.

Callers map `:core:model` types to primitives using mappers in `:core:ui` (`ModelInfo.toLensCard()`, `Wallet.toMeterSegments()`).

## 8. Accessibility & localization

- Every icon-only component **requires** a `contentDescription` parameter (non-null `String`).
- Touch targets are ≥ 48 dp (`Modifier.minimumInteractiveComponentSize()`).
- Color is never the only signal: the degraded state has a dot glyph, the error state has an icon, and selected chips have a check glyph.
- Font scale up to 2.0: components wrap instead of truncating labels, `KNavBar` labels shrink to caption at scale ≥ 1.5, and the dock grows vertically.
- RTL-safe: all shapes and paddings use start/end.
- bn: `kType(bangla = true)` applies line-height × 1.1. Button labels are measured in bn at 2.0 scale in screenshot tests.
- Live regions: `KAiResponse(live)` exposes `liveRegion = Polite` with the stateDescription "Responding…" and then "Response complete".

## 9. Performance

- **Fonts:**
  - Bundled (no downloadable fonts, so the first frame is correct offline).
  - Subset by the Gradle task `:core:designsystem:subsetFonts`, which runs fonttools `pyftsubset` in CI and commits the outputs.
  - Unicode ranges: U+0000–00FF, U+0980–09FF (Bengali incl. ৳ U+09F3), U+200C–200D, U+2010–2027, U+2030–206F, U+20B9, U+25CC (dotted circle).
  - `--layout-features='*'` keeps Bengali shaping (GSUB/GPOS).
  - Budget: ≤ 180 KB per file, ≤ 700 KB total.
  - Anek Bangla is variable; weights come from `FontVariation.Settings(FontVariation.weight(n))`.
- **Zero allocations in draw loops:** paths and `PathEffect`s are cached in `drawWithCache`.
- **BlurHash:** decoded on `Dispatchers.Default` at 32×32, cached in an LRU (64 entries).
- No Lottie. Illustrations are `AnimatedImageVector`.
- All public components are skippable and restartable. The Compose compiler stability report runs in CI (02 §16.2).

## 10. Security & abuse

- `KCodeBlock`, `KCitationStitch`, and `KUserTag` never interpret HTML or links themselves. Link handling is the caller's responsibility (`:core:ui`, APP-SEC-11).
- `KPaymentMethodTile` logos are used only per the gateway's brand guidelines (02 §19).

## 11. Analytics

N/A. Components never log.

## 12. Tests & acceptance checklist

- [ ] Every token value in §3.2 and §3.3 matches 02 §3.2 and §3.3. This is a unit test over `KColors.Light`/`Dark` and `kType()`.
- [ ] Contrast unit test (WCAG formula): ink/canvas ≥ 7, inkMuted/canvas ≥ 4.5, onAccent/accent ≥ 4.5, accentStrong/canvas ≥ 4.5, brand/canvas ≥ 4.5, in both themes.
- [ ] Roborazzi: every component × {light, dark} × {en, bn} × {font 1.0, 2.0} × every state in §6. Golden files are committed.
- [ ] `KStitchLine` animating for 2 s produces **0 recompositions** of its caller (recomposition counter test) and only draw invalidations.
- [ ] Two `KPrimaryButton`s in one `KScreen` throw in a debug test. One `KPrimaryButton` plus one `KSendButton` also throws.
- [ ] Reduced motion: transitions report `snap`/120 ms fade; `KStitchLine` is static (`animated` ignored).
- [ ] Every `KIconButton` call site has a non-empty `contentDescription` (lint rule in build-logic).
- [ ] Compose compiler report: 0 unstable parameters in `ai.tthoron.core.designsystem.component.*`.
- [ ] Font subsets render all Bengali conjunct test strings (fixture of 120 clusters) identically to the full fonts (pixel diff in Roborazzi).
- [ ] Total font payload ≤ 700 KB. Icon count = 85. Illustrations = 9.
- [ ] Raw `Color(0x…)` appears only in `theme/KColors.kt` (detekt rule `NoRawColors`).
