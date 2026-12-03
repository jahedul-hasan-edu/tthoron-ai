# :feature:auth — Implementation Spec

> Folder: `android/feature/auth/` · Parent: 02 §2.1, §7, §9, §11, §17 · API: 01 §4.1, §6.2 (Auth) · Screens: APP-SCR-03, 04, 05 · Backlog: APP-101, APP-102 · Status: Draft v0.1

## 1. Purpose & scope
- **Owns:**
  - Sign-in (phone with `+880`, Google, or email).
  - OTP verification, including autofill, cooldown, and lock.
  - First-time profile setup (name and language).
- **Does NOT own:**
  - Token storage and refresh, which live in `:core:data`, `:core:datastore`, and `:core:network`.
  - Integrity token acquisition. `AuthRepository` calls `IntegrityTokenProvider` internally.
  - The Google credential UI plumbing (`GoogleCredentialLauncher` in `:core:security`).
  - Step-up OTP for sensitive actions, which belongs to `:feature:settings`.

## 2. Package & file layout
```
ai.tthoron.feature.auth/
  navigation/AuthNavigation.kt          # signInScreen(), otpScreen(), profileSetupScreen()
  signin/SignInScreen.kt · SignInContent.kt · SignInViewModel.kt · SignInContract.kt
  otp/OtpScreen.kt · OtpContent.kt · OtpViewModel.kt · OtpContract.kt
  otp/SmsConsentReceiver.kt             # SMS User Consent API (no SMS permission)
  profile/ProfileSetupScreen.kt · ProfileSetupContent.kt · ProfileSetupViewModel.kt · ProfileSetupContract.kt
  domain/BdPhone.kt                     # normalize/validate BD mobile → E.164
  ui/components/AuthIllustration.kt · TermsRow.kt
```

## 3. Public API
```kotlin
fun NavGraphBuilder.signInScreen(navigator: AppNavigator)         // SignInRoute
fun NavGraphBuilder.otpScreen(navigator: AppNavigator)            // OtpRoute(challengeId, destination)
fun NavGraphBuilder.profileSetupScreen(navigator: AppNavigator)   // ProfileSetupRoute
```
Nothing else is exported.

## 4. State model
```kotlin
// ── Sign-in ──
enum class SignInMethod { Phone, Email }
@Immutable data class SignInUiState(
    val method: SignInMethod = SignInMethod.Phone,
    val input: String = "",                 // national digits for phone, raw for email
    val inputValid: Boolean = false,
    val termsAccepted: Boolean = false,
    val phase: SignInPhase = SignInPhase.Idle,
    val error: ErrorUx? = null,
    val limitedNotice: Boolean = false,     // AppError.IntegrityFailed
)
enum class SignInPhase { Idle, SendingOtp, Google }
sealed interface SignInIntent {
    data class InputChanged(val value: String) : SignInIntent
    data class SwitchMethod(val method: SignInMethod) : SignInIntent
    data class TermsChanged(val accepted: Boolean) : SignInIntent
    data object Continue : SignInIntent
    data object GoogleTapped : SignInIntent
    data class GoogleResult(val idToken: String?) : SignInIntent   // null = cancelled
    data object DismissError : SignInIntent
}
sealed interface SignInEffect { data object LaunchGoogle : SignInEffect; data class Haptic(val kind: HapticKind) : SignInEffect }

// ── OTP ──
@Immutable data class OtpUiState(
    val destinationMasked: String,          // "+880 17•• •••678" / "n••@mail.com"
    val digits: String = "",                // 0..6
    val phase: OtpPhase = OtpPhase.Entering,
    val resendInSec: Int = 30,
    val lockedForSec: Int? = null,          // AppError.Otp(locked = true)
    val error: ErrorUx? = null,
    val shakeTick: Int = 0,                 // increments on wrong code → shake (skipped if reduced motion)
)
enum class OtpPhase { Entering, Verifying, Locked, Success }
sealed interface OtpIntent {
    data class DigitsChanged(val value: String) : OtpIntent        // also paste/autofill
    data class SmsConsentCode(val code: String) : OtpIntent
    data object Resend : OtpIntent
    data object ChangeDestination : OtpIntent                      // back to SignInRoute
}
sealed interface OtpEffect { data object StartSmsConsent : OtpEffect; data class Haptic(val kind: HapticKind) : OtpEffect }

// ── Profile setup ──
@Immutable data class ProfileSetupUiState(
    val name: String = "", val nameValid: Boolean = false,
    val language: AppLanguage = AppLanguage.System,   // En | Bn | System
    val saving: Boolean = false, val error: ErrorUx? = null,
)
sealed interface ProfileSetupIntent {
    data class NameChanged(val v: String) : ProfileSetupIntent
    data class LanguageChanged(val l: AppLanguage) : ProfileSetupIntent
    data object Start : ProfileSetupIntent
}
sealed interface ProfileSetupEffect { data class ApplyLocale(val tag: String?) : ProfileSetupEffect }
```

**State machines:**
- **Sign-in:** `Idle` → `Continue` (valid input and terms accepted) → `SendingOtp` → `Ok(OtpChallenge)` → navigate `OtpRoute`. On `Err`, return to `Idle` with `error`.
- **Google:** `GoogleTapped` → `LaunchGoogle` → `GoogleResult(token)` → `signInWithGoogle` → post-auth routing (below).
- **OTP:** `Entering` → 6th digit → `Verifying` → `Ok` → `Success` → post-auth routing.
  - `Err(Otp(locked = false))`: shake, reject haptic, digits cleared, back to `Entering`.
  - `Err(Otp(locked = true, s))`: `Locked`, with a countdown of `s`, then `Entering`.
- **Post-auth routing:** read `ProfileRepository.me().first()`. A blank `displayName` goes to `ProfileSetupRoute`. Otherwise go to `DeskRoute`. Both use `popUpToRoot = true`.

## 5. UI composition

> Every screen root is `KScreen`, wrapped in `SecureScreen {}` (`:core:ui`) for Sign-in and OTP.
- **Sign-in (APP-SCR-03):**
  - Upper area: a brand stitch illustration.
  - Phone input (`KTextField` with a fixed `+880` prefix chip, numeric keyboard, `ContentType.PhoneNumber`).
  - `TermsRow` (checkbox, then "Terms · Privacy" links).
  - **Continue** (`KPrimaryButton`, the screen's only accent).
  - A divider knot.
  - **Google** (`KBrandButton` with the Google mark, per Google's branding guidelines).
  - An "Use email" `KGhostButton` that switches `method`.
  - 60/30/10 roles: `canvas` background, `brandSurface` behind the illustration and the Google button, marigold Continue.
- **OTP (APP-SCR-04):**
  - The masked destination, `KOtpField` (6 boxes, `ContentType.SmsOtpCode`), a resend control with `KCooldownRing`, and a "Change number" ghost link.
  - No primary button: the code auto-submits.
  - Locked state: the boxes are disabled, with a large `KCooldownRing` and the remaining time.
- **Profile setup (APP-SCR-05):**
  - One screen: a name field, then a language `KSegmented` (EN / বাংলা), each label written in its own script.
  - **Start** (`KPrimaryButton`).

## 6. Interactions & states
- **Phone normalization** (`BdPhone`):
  - Accepts `01XXXXXXXXX`, `1XXXXXXXXX`, `+8801XXXXXXXXX`, or `8801…`.
  - Valid when the result matches `^\+8801[3-9]\d{8}$`.
  - The UI shows national format (`017XX-XXXXXX`). The value sent is E.164.
- **Email:** RFC-light regex, lowercase and trimmed.
- **SMS User Consent API:**
  1. On entering OTP after `channel = sms`, emit `StartSmsConsent`.
  2. The screen calls `SmsRetriever.getClient(ctx).startSmsUserConsent(null)` and registers `SmsConsentReceiver` with `SmsRetriever.SEND_PERMISSION`.
  3. The receiver gets a consent `Intent` and launches it via `rememberLauncherForActivityResult(StartActivityForResult)`.
  4. On `RESULT_OK`, extract `\b(\d{6})\b` from `SmsRetriever.EXTRA_SMS_MESSAGE` and send `SmsConsentCode`, which auto-submits.
  5. The receiver unregisters in `DisposableEffect` `onDispose`.
  - **No SMS permission is declared.**
- **Paste:** `KOtpField` accepts a pasted 6-digit string. Email OTP relies on paste and the keyboard's suggestion strip.
- **Resend:** the countdown is 30 s, then 60 s, then 120 s, using the server `retryAfterSec` when present. Pressing Resend calls `sendOtp` again with the same destination and replaces the `challengeId` (an `OtpRoute` argument update via `SavedStateHandle`).
- **Wrong code:** shake (8 dp, 3 oscillations, 240 ms), plus `HapticKind.Reject`, plus field cleared and refocused. With reduced motion, there is no shake and the field gets the `danger` outline only.
- **Uniform error UX:** every `Err` is shown through `AppError.toUx()` as an inline `KErrorState` row under the input (icon, ≤ 6 words, one action). Responses never reveal whether an account exists; the server's uniform 202 is rendered the same way every time.
- `AppError.IntegrityFailed` shows a `limitedNotice` (`KBanner`): "Limited mode", plus a "Why?" sheet. Sign-in still proceeds; free credits are server-gated.
- **Offline:** Continue is disabled, and `KBanner` offline shows via `NetworkMonitor`.
- **Language change:** `ApplyLocale` triggers `AppCompatDelegate.setApplicationLocales(LocaleListCompat.forLanguageTags("bn-BD"|"en"))`. Activity recreation is expected, and the state survives via `SavedStateHandle`.

## 7. Data & dependencies
- `AuthRepository`: `sendOtp`, `verifyOtp`, `signInWithGoogle`, `authState`. These map to `POST /v1/auth/otp/send`, `/otp/verify`, and `/google`.
- `ProfileRepository`: `me()` and `update(ProfilePatch(displayName, locale))` (`PATCH /v1/me`).
- `SettingsRepository`: the language override is mirrored here.
- `GoogleCredentialLauncher` (`:core:security`): Credential Manager with Google ID, returning an ID token.
- `NetworkMonitor` (`:core:domain`).

## 8. Accessibility & localization
- OTP boxes form **one** semantics node: "Verification code, n of 6 digits entered". Not six separate fields.
- The cooldown ring is described as "Resend available in 24 seconds". Updates are announced politely only at 10 s and 0 s.
- Error rows use `liveRegion = Polite`. The terms checkbox and its links are separately focusable.
- Bangla strings are native. The OTP boxes stay ≥ 48 dp and wrap to a 3+3 layout at font scale ≥ 1.6.

## 9. Performance
- Sign-in is the cold-start target for new users and must stay within the TTID budget.
- Validation is pure and synchronous. Network calls run in `viewModelScope` on the injected IO dispatcher.

## 10. Security & abuse
- APP-SEC-07: OTP and sign-in screens are wrapped in `SecureScreen {}` from `:core:ui`.
- APP-SEC-04: integrity is attached by the repository on OTP send and Google sign-in.
- APP-SEC-14: no SMS or contacts permissions.
- Phone numbers and emails are **never** logged or sent to analytics. The destination is masked in the UI after submission.
- Client-side throttles mirror the server (01 §6.5 `auth-otp`). Repeated Continue taps are ignored while `SendingOtp`.

## 11. Analytics
- `sign_in_start{method=phone|google|email}`
- `sign_in_success{method}`
- `sign_in_fail{method, code}`
- `onboarding_step` is NOT emitted here.
- No PII in any property.

## 12. Tests & acceptance checklist
- [ ] `BdPhone` table tests: valid and invalid prefixes (`013`–`019` valid, `012` invalid), all accepted input shapes normalize to E.164.
- [ ] `SignInViewModel`:
  - [ ] Continue is disabled until the input is valid and terms are accepted.
  - [ ] `SendingOtp` debounces double taps.
  - [ ] `Err(IntegrityFailed)` sets `limitedNotice`.
  - [ ] Google cancel (`null`) returns to `Idle` without an error.
- [ ] `OtpViewModel`:
  - [ ] Auto-submit on the 6th digit.
  - [ ] Wrong code increments `shakeTick` and clears digits.
  - [ ] Locked countdown completes back to `Entering`.
  - [ ] Resend backoff runs 30, 60, then 120 s.
  - [ ] Post-auth routing goes to `ProfileSetupRoute` or `DeskRoute`.
- [ ] Robolectric: `SmsConsentReceiver` parses the code from a sample SMS and ignores messages without a 6-digit code.
- [ ] Roborazzi: sign-in (phone, email, limited), OTP (entering, error, locked), profile setup × light/dark × en/bn × font 1.0/2.0.
- [ ] UI test: phone, OTP (fake repository), profile, then Desk. System back from Desk does not return to auth.
- [ ] Manifest check: no `RECEIVE_SMS` or `READ_SMS` permission. ATF checks pass on all three screens.
