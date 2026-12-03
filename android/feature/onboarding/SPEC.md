# :feature:onboarding — Implementation Spec

> Folder: `android/feature/onboarding/` · Parent: 02 §2.1, §3.7, §3.8, §7, §21 · Screens: APP-SCR-01, APP-SCR-02 · Backlog: APP-101 · Status: Draft v0.1

## 1. Purpose & scope
- **Owns:**
  - The 3-panel onboarding (APP-SCR-02).
  - The first-run analytics-consent choice.
- **Does NOT own:**
  - **The launch decision.** It is `AppGate` from `ObserveAppGateUseCase` (`:core:domain` §4), consumed by `:app`'s `MainViewModel`, which keeps the splash on screen while the gate is `Loading`. There is no separate launch ViewModel here.
  - The SplashScreen install call and the NavHost. Both live in `:app`. `MainActivity` is an `AppCompatActivity`.
  - The force-update and maintenance screens: `SystemRoute` belongs to `:feature:settings`.
  - Sign-in, which belongs to `:feature:auth`.

## 2. Package & file layout
```
ai.tthoron.feature.onboarding/
  navigation/OnboardingNavigation.kt   # NavGraphBuilder.onboardingScreen(navigator)
  ui/OnboardingScreen.kt               # stateful: hiltViewModel + effects
  ui/OnboardingContent.kt              # stateless, previewable
  ui/components/OnboardingPanel.kt     # illustration + ≤12-word line
  ui/components/ConsentRow.kt
  OnboardingViewModel.kt
  OnboardingContract.kt
```

## 3. Public API
```kotlin
fun NavGraphBuilder.onboardingScreen(navigator: AppNavigator)          // registers OnboardingRoute (inside AuthGraph)
```
- Onboarding is shown when `AppGate == Onboarding` (`!settings.onboardingDone && SignedOut`; precedence in `:core:domain` §4). `ProfileSetupRoute` is entered by `:feature:auth` right after a first sign-in, not by the gate.

## 4. State model
```kotlin
@Immutable data class OnboardingUiState(
    val page: Int = 0,
    val pageCount: Int = 3,
    val analyticsConsent: Boolean,            // default = ClientConfig.analyticsConsentDefault (legal-driven, D-03); explicit toggle
    val reducedMotion: Boolean,
)
sealed interface OnboardingIntent {
    data object Next : OnboardingIntent; data object Back : OnboardingIntent; data object Skip : OnboardingIntent
    data class PageSettled(val index: Int) : OnboardingIntent
    data class SetConsent(val enabled: Boolean) : OnboardingIntent
    data object Finish : OnboardingIntent
}
sealed interface OnboardingEffect { data object GoToSignIn : OnboardingEffect }
```
- `Finish` and `Skip` both persist `onboardingDone = true` and the consent value through `SettingsRepository.update`. Then they emit `GoToSignIn`, which navigates `SignInRoute` with `popUpToRoot = true`.
- **Skip still records the consent value shown.** The consent row is visible on every panel's footer, so skipping never bypasses the choice.

## 5. UI composition

> Screen root is `KScreen`.
- **Panels** (`HorizontalPager`, 3 pages). Each panel is a stitch-style `AnimatedImageVector` illustration (indigo lines plus one marigold knot) and one `Title` line of ≤ 12 words:
  1. *Many minds, one place*
  2. *See cost first*
  3. *Pay with bKash*
- **Footer:** page knots (filled = current), `ConsentRow` (`KToggle` plus a one-line label and a "Privacy" link), and the primary action.
  - Pages 1–2 show "Next". Page 3 shows "Start". This is `KPrimaryButton`, the only accent on the screen.
  - "Skip" is a `KGhostButton` at top-end.
- **60-30-10 roles:**
  - 60%: `canvas` background.
  - 30%: `brandSurface` behind each illustration (a fold-corner card) plus the indigo illustration lines.
  - 10%: marigold knots, the active page dot, and the primary button.
- Layout is wireframe-agnostic: the illustration sits in the upper ~55%, the text below it, and the footer is pinned to the bottom.

## 6. Interactions & states
- Swipe between panels, or use Next/Back. System back on page 0 exits the app. On pages > 0 it goes to the previous page.
- **Reduced motion** (system "Remove animations" or the in-app setting):
  - Illustrations render their final static frame.
  - The pager uses instant page changes with a 120 ms crossfade.
  - The knot dots don't animate.
- **Launch:**
  - Offline at launch: use the cached `ClientConfig` and `AuthState`. Never block on network.
  - Config fetch takes more than 400 ms: decide using the cache. A late update-required result is enforced later by `:app`, which observes the config.
- Loading, empty, and error states: N/A for panels, because everything is local.

## 7. Data & dependencies
- `ConfigRepository.config` and `ConfigRepository.refresh()` (`GET /v1/config`, via ETag).
- `AuthRepository.authState`.
- `ProfileRepository.me()`.
- `SettingsRepository.settings` and `SettingsRepository.update` (`onboardingDone`, `analyticsConsent`).

## 8. Accessibility & localization
- The pager announces "Page n of 3". Each panel is a merged semantics node with its line as the description. Illustrations are decorative (`contentDescription = null`).
- Next, Back, and Skip remain usable buttons, so swiping is never required. Focus order: panel, consent toggle, Skip, primary button.
- Bangla copy is written natively, with line height × 1.1. Tested at 200% font scale: text wraps, and the illustration shrinks before the text truncates.

## 9. Performance
- The launch decision runs on `Dispatchers.Default` and reads Room and DataStore in parallel (`combine`). It must not add more than 400 ms (p95) over cold start.
- Illustrations are vector-only. Nothing heavy loads before the first frame. Pager pages are prefetched (`beyondViewportPageCount = 1`).

## 10. Security & abuse
- No network writes in this feature. The consent value gates `:core:analytics` before any event leaves the device (02 §21).

## 11. Analytics
- `onboarding_step{index, action = next|back|skip|finish}`. Events are buffered and **dropped if consent is off** when the user finishes.
- `app_open` is emitted by `:app`, not by this feature.

## 12. Tests & acceptance checklist
- [ ] Launch routing is covered by `ObserveAppGateUseCaseTest` (`:core:domain`) and `MainViewModelTest` (`:app`). This module only tests that `AppGate.Onboarding` renders the onboarding panels.
- [ ] Skip and Finish persist `onboardingDone = true` and the visible consent value (Turbine + `FakeSettingsRepository`).
- [ ] Roborazzi: 3 panels × light/dark × en/bn × font 1.0/2.0. Reduced-motion variant.
- [ ] UI test: swipe through all panels, toggle consent off, Start, and land on `SignInRoute`, which cannot be popped back to onboarding.
- [ ] Accessibility Test Framework (ATF) checks pass. Touch targets ≥ 48 dp.
- [ ] Cold-start Macrobenchmark with onboarding as the start destination stays within the 02 §16.1 budget.
