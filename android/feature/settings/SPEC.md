# :feature:settings — Implementation Spec

> Folder: `android/feature/settings/` · Parent: 02 §2.1, §3.7, §7, §10, §11, §15, §17, §20, §24 · Product: 00 PRD-F51–F53, F62 · Screens: APP-SCR-24 (Settings), APP-SCR-25 (Security), APP-SCR-26 (Privacy & data), APP-SCR-30 (System screens) · Backlog: APP-115, APP-116, APP-117, APP-119 · Status: Draft v0.1

## 1. Purpose and scope

**Owns:**
- **Settings**: Appearance (theme, text size with live preview, reduce motion), Language (per-app locale), Data saver, Notifications (channel status and system channel settings), Help, Legal, About.
- **Security**: biometric app lock and its timeout, sessions and devices (revoke, revoke all), sign out.
- **Privacy and data**: history retention, auto-fallback, analytics consent, hide in recents, export, **delete account** (step-up OTP + typed confirm).
- **System screens**: force update, maintenance, restricted (with an until-ring), limited mode.

**Does not own:**
- Deciding *when* a system screen shows. `:app` and `:core:data` route to `SystemRoute(kind)` on `426`, `maintenance`, restriction, or integrity status.
- Enforcing the app lock at launch and resume, applying the theme and text scale, and recents privacy. `:app` and `:core:security` read `UserSettings`.
- Biometric and credential plumbing (`:core:security` `AppLockController`; the lock-screen UI is in `:app`).
- `SecureScreen` / `obscuredTouchGuard` (`:core:ui`).
- Notification channels (`:core:notifications`).

## 2. Package and file layout

```
ai.tthoron.feature.settings/
├── navigation/SettingsNavigation.kt          # settingsScreen(), securityScreen(), privacyScreen(), systemScreen()
├── main/{SettingsContract, SettingsViewModel}.kt
├── main/ui/{SettingsScreen, SettingsContent}.kt + sections/{AppearanceSection, LanguageSection, DataSaverSection,
│        NotificationsSection, AboutSection}.kt + components/{SettingRow, TextScalePreview, ThemeSegmented}.kt
├── security/{SecurityContract, SecurityViewModel}.kt
├── security/ui/{SecurityScreen, SecurityContent, SessionRow, AppLockTimeoutSheet}.kt
├── privacy/{PrivacyContract, PrivacyViewModel, DeleteAccountMachine}.kt       # pure step machine
├── privacy/ui/{PrivacyScreen, PrivacyContent, RetentionSheet, ExportRow, DeleteAccountFlow}.kt
├── system/{SystemContract, SystemViewModel}.kt
├── system/ui/{ForceUpdateScreen, MaintenanceScreen, RestrictedScreen, LimitedModeScreen}.kt
└── locale/AppLocales.kt                      # AppCompatDelegate.setApplicationLocales wrapper
```

**External dependencies:** `androidx.appcompat` (per-app locales; `:app` declares the `autoStoreLocales` service), Play In-App Updates (`app-update-ktx`), plus `:core:security` and `:core:notifications` (android/SPEC §4 exceptions).

## 3. Public API

```kotlin
fun NavGraphBuilder.settingsScreen(navigator: AppNavigator)   // SettingsRoute
fun NavGraphBuilder.securityScreen(navigator: AppNavigator)   // SecurityRoute
fun NavGraphBuilder.privacyScreen(navigator: AppNavigator)    // PrivacyRoute
fun NavGraphBuilder.systemScreen(navigator: AppNavigator)     // SystemRoute(kind)
```

**Contracts used** (canonical in `:core:domain` §3 and `:core:model` §4.8):

```kotlin
AuthRepository.requestStepUp(): Outcome<OtpChallenge>                         // POST /v1/auth/step-up/send
AuthRepository.verifyStepUp(challengeId, code): Outcome<String>              // POST /v1/auth/step-up/verify → step-up token;
                                                                              // :core:data attaches it as X-Step-Up-Token to DELETE /v1/me
@Serializable enum class SystemScreen { ForceUpdate, Maintenance, Restricted, Limited }   // :core:model; SystemRoute(kind) is rendered here
```

- `UserSettings` fields used: `theme: ThemeMode (System|Light|Dark)`, `language: AppLanguage (System|En|Bn)`, `textScale: Float` (0.85–1.30, default 1.0, on top of the system scale), `reduceMotion: Boolean` (false = follow system), `dataSaver: DataSaverMode (Auto|On|Off)`, `hideInRecents`, `appLock: AppLockPref(enabled, timeout: LockTimeout (Immediate|OneMin|FiveMin|FifteenMin))`, `analyticsConsent: Boolean?`, `dismissedCostConfirms: Set<String>` (the "Reset cost confirmations" row clears it).
- `ProfilePatch(historyRetentionDays, clearHistoryRetention, allowFallback)`.
- `UserProfile`: `phoneMasked`, `emailMasked`, `planId`, `allowFallback`, `historyRetentionDays`, `restriction: Restriction?(level, until, category)`, `exportStatus: ExportStatus (None|Pending|Ready(url, expiresAt))`.

## 4. State model

```kotlin
// main
@Immutable data class SettingsUiState(val settings: UserSettings? = null, val locale: AppLanguage = AppLanguage.System /* System|En|Bn */,
    val notifications: ImmutableList<ChannelStatusUi> = persistentListOf(), val postNotificationsGranted: Boolean = true,
    val appVersion: String = "", val systemDataSaverOn: Boolean = false)
sealed interface SettingsIntent { data class SetTheme(val mode: ThemeMode) : SettingsIntent; data class SetTextScale(val scale: Float) : SettingsIntent
    data class SetReduceMotion(val on: Boolean) : SettingsIntent; data class SetLocale(val language: AppLanguage) : SettingsIntent
    data class SetDataSaver(val mode: DataSaverMode) : SettingsIntent; data class OpenChannel(val channelId: String) : SettingsIntent
    data object ResetCostConfirms : SettingsIntent
    data object RequestPostNotifications : SettingsIntent; data class OpenLink(val link: LegalLink) : SettingsIntent
    data object OpenSecurity : SettingsIntent; data object OpenPrivacy : SettingsIntent; data object OpenLicenses : SettingsIntent }
sealed interface SettingsEffect { data class Navigate(val route: Any) : SettingsEffect; data class OpenUrl(val url: String) : SettingsEffect
    data class OpenChannelSettings(val channelId: String) : SettingsEffect; data object RequestNotificationPermission : SettingsEffect }

// security
@Immutable data class SecurityUiState(val appLock: AppLockPref = AppLockPref(), val lockAvailable: LockAvailability = LockAvailability.Available /* | NoneEnrolled | Unsupported */,
    val sessions: ImmutableList<SessionRowUi> = persistentListOf(), val busySessionId: String? = null, val confirmRevokeAll: Boolean = false)
sealed interface SecurityIntent { data class ToggleAppLock(val on: Boolean) : SecurityIntent; data class SetTimeout(val t: LockTimeout) : SecurityIntent
    data class Revoke(val sessionId: String) : SecurityIntent; data object RevokeAll : SecurityIntent; data object ConfirmRevokeAll : SecurityIntent
    data object DismissRevokeAll : SecurityIntent; data object SignOut : SecurityIntent }
sealed interface SecurityEffect { data class Authenticate(val reason: AuthReason) : SecurityEffect   // BiometricGate prompt
    data class Navigate(val route: Any, val popUpToRoot: Boolean = false) : SecurityEffect; data class Snackbar(val message: String) : SecurityEffect }

// privacy
@Immutable data class PrivacyUiState(val retention: RetentionUi? = null /* options, selected, lockedByPlan */, val allowFallback: Boolean = true,
    val analyticsConsent: Boolean = false, val hideInRecents: Boolean = false, val export: ExportUi = ExportUi.Idle /* Idle|Requesting|Pending|Ready(expiresAt) */,
    val delete: DeleteStep? = null)
sealed interface DeleteStep { data object Explain : DeleteStep; data class Otp(val challenge: OtpChallenge, val code: String = "", val error: ErrorUx? = null, val resendAt: Instant?) : DeleteStep
    data class TypeConfirm(val typed: String = "", val word: String) : DeleteStep; data object Deleting : DeleteStep; data class Failed(val error: ErrorUx) : DeleteStep }
sealed interface PrivacyIntent { data class SetRetention(val days: Int?) : PrivacyIntent; data class SetAllowFallback(val on: Boolean) : PrivacyIntent
    data class SetAnalytics(val on: Boolean) : PrivacyIntent; data class SetHideInRecents(val on: Boolean) : PrivacyIntent
    data object RequestExport : PrivacyIntent; data object OpenExport : PrivacyIntent
    data object StartDelete : PrivacyIntent; data object ContinueDelete : PrivacyIntent; data class OtpChanged(val code: String) : PrivacyIntent
    data object ResendOtp : PrivacyIntent; data class TypedChanged(val text: String) : PrivacyIntent; data object ConfirmDelete : PrivacyIntent; data object CancelDelete : PrivacyIntent }

// system
@Immutable data class SystemUiState(val kind: SystemScreen, val message: String? = null, val eta: Instant? = null,
    val restrictedUntil: Instant? = null, val restrictionCategory: String? = null, val hasCache: Boolean = false, val retrying: Boolean = false)
sealed interface SystemIntent { data object Update : SystemIntent; data object Retry : SystemIntent; data object Continue : SystemIntent
    data object BrowseHistory : SystemIntent; data object LearnMore : SystemIntent }
sealed interface SystemEffect { data object StartImmediateUpdate : SystemEffect; data class OpenUrl(val url: String) : SystemEffect; data class Navigate(val route: Any) : SystemEffect }
```

### 4.1 Delete-account machine (`DeleteAccountMachine`, pure)

```
Explain ─Continue→ requestStepUp() ─Ok→ Otp ─6 digits + Confirm→ verifyStepUp() ─Ok(token)→ TypeConfirm(word = "DELETE" | "মুছুন")
                        └Err→ Failed            └ wrong code → Otp(error), locked → Otp(error, resendAt)
TypeConfirm ─typed == word (case-insensitive, trimmed)→ enables Confirm → Deleting → deleteAccount(code)   // :core:data sends X-Step-Up-Token
   Ok → :core:data wipes (Room, DataStore, Tink keyset, caches, WorkManager) → Navigate(SignInRoute, popUpToRoot)
   Err(auth.otp_invalid) → back to Otp(error) ; other Err → Failed(retry)
```

The **Explain** step lists, as icon rows:
- What is deleted: history, files, images, agents.
- The timeline: ≤ 30 days.
- That the subscription is cancelled and unused credits are forfeited.
- That invoices are retained for accounting.
- A one-line export suggestion with a link.

## 5. UI composition (wireframe-agnostic; Settings ≈ 70/27/3)

> Every screen root (Settings, Security, Privacy, System) is `KScreen`.

- **Settings:**
  - Grouped `SettingRow`s on canvas, each with an icon, a ≤ 3-word label, and the current value or a trailing control. Group headers use Label type.
  - **Appearance:** `ThemeSegmented` (System / Light / Dark), a text-size `KSlider` with a live `TextScalePreview` (a sample user tag and AI line rendered at the chosen scale), and a reduce-motion `KToggle`.
  - **Language:** a `KSegmented` with System / English / বাংলা. Each option is written in its own script.
  - **Data saver:** Auto / On / Off, with a glyph hint when the system saver is on.
  - **Notifications:** a row per channel (Jobs, Billing, Security) with its status ("On" / "Off") that opens the system channel settings. If `POST_NOTIFICATIONS` is denied, an "Allow notifications" row appears at the top.
  - **About:** version, licenses, Terms, Privacy, Help.
- **Security:**
  - An app-lock `KToggle`, plus a timeout row that opens `AppLockTimeoutSheet`.
  - A sessions list: `SessionRow` with a device glyph, model, app version, approximate location or IP region, and last active time. The current device shows a "This device" badge. A revoke icon (`danger`) sits on other rows.
  - "Sign out everywhere" is a `danger` text button. "Sign out" is a ghost button.
- **Privacy and data:** rows for retention (opens `RetentionSheet`), auto-fallback, analytics, hide in recents, Export (row state Idle → Pending ring → Ready "Download"), and **Delete account** at the bottom in `danger`.
- **System screens:**
  - Full-screen illustration + ≤ 6-word title + ≤ 12-word line + one primary action:
    - ForceUpdate: "Update" (accent).
    - Maintenance: "Retry" (brand), plus "Browse history" (ghost) when cache exists.
    - Restricted: a `KCooldownRing` counting down to `restrictedUntil`, plus a policy link.
    - Limited: "Continue" (brand) and "Why?" (expands 2 lines).
  - ForceUpdate is not dismissible: back exits the app.

**Accent use:** only the system-screen Update CTA and the active toggle tracks are accent. Settings has no primary CTA otherwise.

## 6. Interactions and states

| Interaction | Behavior |
|-------------|----------|
| Toggle app lock **on** | `Authenticate(EnableLock)` → `AppLockController.authenticate(activity, EnableLock)` (`BIOMETRIC_STRONG or DEVICE_CREDENTIAL`). Persist only after success. |
| Toggle app lock **off** | Authenticate first, then persist |
| App lock unavailable | `NoneEnrolled`: the row is disabled with "Set up screen lock" linking to system security settings. `Unsupported`: the row is hidden. |
| Revoke session | Optimistic removal with a spinner on the row, then `SessionRepository.revoke`. On error, restore the row and show a snackbar. **Revoking the current session** equals sign out, so a confirm sheet appears first. |
| Revoke all | One `KDialog` (allowed: irreversible, 02 §9) that says other devices sign out now and this device stays. Then `revokeAll()` and a snackbar. |
| Language change | `AppLocales.set(pref)`. AppCompat recreates the activity. Server-localized content refreshes through `Accept-Language` on the next request. |
| Text scale | Applied live through `LocalDensity` `fontScale × textScale` by `:app`. The slider snaps to 0.85 / 1.0 / 1.15 / 1.3. |
| Export | `requestExport()`, then Pending (disabled for 24 h while pending). Push or row "Ready" opens the signed URL with `OpenUrl`. |
| Retention (Bronze) | Shows "90 days" with a plan badge that opens `PlansRoute(source = "retention")`. Options are disabled. |
| Maintenance | Auto-retry `ConfigRepository.refresh()` every 60 s while visible. Exits to the previous route when maintenance ends. |
| Restricted | The ring counts down to `restrictedUntil`. At zero the profile refreshes and the screen returns to the previous route. |
| Offline | Local settings still apply. Server-backed rows (retention, auto-fallback, sessions, export, delete) are disabled with the offline banner. |

## 7. Data and dependencies

- `SettingsRepository.settings / update`
- `ProfileRepository.me / update / requestExport / deleteAccount`
- `AuthRepository.requestStepUp / signOut`
- `SessionRepository.sessions / revoke / revokeAll`
- `ConfigRepository.config` (maintenance message and ETA, help, legal, and Play URLs)
- `BillingRepository.subscription` (for the delete explanation)
- `:core:security`: `AppLockController`
- `:core:notifications`: channel IDs plus `channelSettingsIntent(channelId)`
- `:core:analytics`: consent gate
- **Endpoints:** `GET`/`PATCH /v1/me`, `POST /v1/me/export`, `POST /v1/auth/step-up/send`, `POST /v1/auth/step-up/verify`, `DELETE /v1/me` (`X-Step-Up-Token`), `GET /v1/me/sessions`, `DELETE /v1/me/sessions/{id}`, `POST /v1/me/sessions/revoke-all`, `POST /v1/auth/logout`, `GET /v1/config`

## 8. Accessibility and localization

- Each row is a single focusable item: "Theme, System". Toggles use `toggleable` semantics. Segmented controls use radio semantics.
- `TextScalePreview` announces "Preview at 115 percent".
- Delete flow: each step announces its title. The OTP field uses `KOtpField` semantics. The typed-confirm field labels the expected word explicitly ("Type DELETE to confirm").
- System screens: the title is a heading, and the countdown ring announces the remaining time every minute (polite), not every second.
- Language options are written in their own scripts (English, বাংলা). The typed-confirm word follows the active UI language.

## 9. Performance

- `SettingsRepository` is a Proto DataStore flow. The screen composes from it with no network dependency.
- The sessions list loads lazily on entering Security, and is never prefetched.
- The locale change recreation is handled by AppCompat. Keep `SavedStateHandle` minimal (only open sheet IDs).

## 10. Security and abuse

| Ref | Control |
|-----|---------|
| APP-SEC-07 | The `:core:ui` `SecureScreen` wrapper (`FLAG_SECURE`) on Security, Privacy (delete flow), and OTP entry |
| APP-SEC-08 | App lock changes require successful authentication |
| APP-SEC-10 | `obscuredTouchGuard` on Revoke all, Confirm delete, and Sign out everywhere |
| APP-SEC-16 | After delete or revoke-current, local data is wiped by `:core:data` before navigation |
| — | Step-up OTP is required for delete (01 §4.1). The OTP is never logged. The typed confirm prevents accidental taps. |
| — | Analytics consent defaults to **off** until chosen (02 §21). Turning it off stops the batcher and purges queued events. |

## 11. Analytics

Respects consent. Events: `settings_change{key}` (no values for sensitive keys), `app_lock_toggle{on}`, `session_revoke{current}`, `session_revoke_all`, `data_export_request`, `account_delete_step{step}`, `account_delete_result{result}`, `system_screen_view{kind}`, `force_update_start`, `error_shown{code}`.

## 12. Tests and acceptance checklist

- [ ] `DeleteAccountMachine`: full happy path. Wrong code returns to Otp with an error. Locked shows `resendAt`. The typed word is case-insensitive in en and exact in bn. Confirm is disabled until it matches. Cancel from any step returns to `null`.
- [ ] Delete success: wipe is invoked, then `Navigate(SignInRoute, popUpToRoot = true)`.
- [ ] App lock: the toggle persists only after an `Authenticate` success effect. `NoneEnrolled` disables the row.
- [ ] Revoke the current session shows a confirm, then sign out. Revoke-all shows the dialog, then `revokeAll()` once.
- [ ] Locale: `SetLocale(Bn)` calls `AppCompatDelegate.setApplicationLocales("bn-BD")`. Instrumented: the activity recreates in Bangla.
- [ ] Export: Requesting → Pending, disabled while pending. Ready opens the URL.
- [ ] Bronze retention is locked and links to Plans with `source = retention`.
- [ ] System: Maintenance auto-retries every 60 s (fake clock). Restricted counts down and exits at zero. ForceUpdate back press finishes the activity.
- [ ] Instrumented: `FLAG_SECURE` is set on Security and on the delete flow.
- [ ] Screenshots: Settings (all sections), Security (lock on/off/unavailable, sessions), Privacy (Bronze, paid, export states), each delete step, each system screen, in light/dark × en/bn × font 1.0/2.0.
- [ ] TalkBack: row semantics, delete step announcements, countdown announcements.

## Device-only images (overrides earlier sections)

Adds **Storage**: total image size and "Clear images" (per thread or all, with confirm and undo). Notes that images are kept on this device only and are not backed up.
