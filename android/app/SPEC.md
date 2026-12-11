# :app — Implementation Spec
> Folder: `android/app/` · Parent: 02 §1, §5, §12, §17 · Screens: APP-SCR-01, 30 (gates) · Backlog: APP-001, APP-119 · Status: Draft v0.1

## 1. Purpose & scope
- **Owns:**
  - The application shell: `Application`, the single `MainActivity`, and the Hilt root.
  - Manifest, permissions, App Links, backup rules, and network security config.
  - App Startup initializers.
  - The `NavHost` assembly and the `AppNavigator` implementation.
  - The adaptive scaffold (bar or rail, list-detail).
  - Gating: force update, maintenance, restricted, limited.
  - Play In-App Updates.
- **Does NOT own:** any screen UI (features), design tokens (`:core:designsystem`), or business logic.

## 2. Package & file layout
```
android/app/
  src/main/AndroidManifest.xml
  src/main/res/xml/  network_security_config.xml, data_extraction_rules.xml, backup_rules.xml, locales_config.xml
  src/debug/res/xml/network_security_config.xml       # debug-only: trust user CAs (02 §13)
  src/benchmark/     BenchmarkBackendInitializer.kt, BenchmarkSeeder.kt   # only in `benchmark` build type (see :benchmark)
  ai.tthoron.app/
    TthoronApp.kt               @HiltAndroidApp, Configuration.Provider (HiltWorkerFactory)
    MainActivity.kt             AppCompatActivity: splash, edge-to-edge, setContent, intent → deep link
    MainViewModel.kt            AppGate + settings → MainUiState
    startup/                    LoggingInitializer, StrictModeInitializer (debug), SettingsPrewarmInitializer, LocaleInitializer
    nav/AppNavHost.kt           NavHost + feature graph registration
    nav/AppNavigatorImpl.kt     AppNavigator over NavHostController
    nav/DeepLinks.kt            uri patterns ↔ routes
    shell/AppScaffold.kt        NavigationSuiteScaffold (bar compact / rail medium+), visibility rules
    shell/SystemGate.kt         renders SystemRoute screens from AppGate
    update/InAppUpdater.kt      Play In-App Updates (flexible + immediate)
    wipe/AppCacheWipeHook.kt    Coil memory/disk cache clear (WipeHook)
    log/ScrubbingLogTree.kt     release: Crashlytics breadcrumbs w/o PII; debug: Logcat
```

## 3. Public API
None (leaf module).

## 4. State model
```kotlin
data class MainUiState(val gate: AppGate = AppGate.Loading, val theme: ThemeMode, val reduceMotion: Boolean,
                       val hideInRecents: Boolean, val appLockRequired: Boolean)
sealed interface MainIntent { data object UpdateClicked : MainIntent; data object RetryGate : MainIntent }
sealed interface MainEffect { data object LaunchImmediateUpdate : MainEffect }
```
- `MainViewModel` combines `ObserveAppGateUseCase(BuildConfig.VERSION_CODE)` and `SettingsRepository.settings`.

### 4.1 Manifest (APP-SEC-09, APP-SEC-14)
```xml
<uses-permission android:name="android.permission.INTERNET"/>
<uses-permission android:name="android.permission.ACCESS_NETWORK_STATE"/>     <!-- NetworkMonitor (02 §14) -->
<uses-permission android:name="android.permission.POST_NOTIFICATIONS"/>       <!-- requested in context only (02 §20) -->
<uses-permission android:name="android.permission.USE_BIOMETRIC"/>
<uses-permission android:name="android.permission.HIDE_OVERLAY_WINDOWS"/>     <!-- APP-SEC-10 setHideOverlayWindows -->
<!-- explicitly stripped if any library merges them -->
<uses-permission android:name="android.permission.CAMERA" tools:node="remove"/>
<uses-permission android:name="android.permission.READ_EXTERNAL_STORAGE" tools:node="remove"/>
<uses-permission android:name="android.permission.READ_MEDIA_IMAGES" tools:node="remove"/>
<uses-permission android:name="android.permission.READ_SMS" tools:node="remove"/>
<uses-permission android:name="com.google.android.gms.permission.AD_ID" tools:node="remove"/>

<application android:name=".TthoronApp" android:allowBackup="true"
    android:dataExtractionRules="@xml/data_extraction_rules" android:fullBackupContent="@xml/backup_rules"
    android:networkSecurityConfig="@xml/network_security_config" android:localeConfig="@xml/locales_config"
    android:enableOnBackInvokedCallback="true" android:supportsRtl="true" android:theme="@style/Theme.Tthoron.Splash">
  <activity android:name=".MainActivity" android:exported="true" android:launchMode="singleTask"
            android:windowSoftInputMode="adjustResize">
    <intent-filter><action android:name="android.intent.action.MAIN"/><category android:name="android.intent.category.LAUNCHER"/></intent-filter>
    <intent-filter android:autoVerify="true">
      <action android:name="android.intent.action.VIEW"/><category android:name="android.intent.category.DEFAULT"/>
      <category android:name="android.intent.category.BROWSABLE"/>
      <data android:scheme="https" android:host="${appLinkHost}"/>
      <data android:pathPrefix="/t/"/><data android:path="/pay/return"/><data android:pathPrefix="/invite/"/><data android:pathPrefix="/agents/"/>
    </intent-filter>
  </activity>
  <service android:name="androidx.appcompat.app.AppLocalesMetadataHolderService" android:enabled="false" android:exported="false">
    <meta-data android:name="autoStoreLocales" android:value="true"/>   <!-- per-app locale backport < API 33 -->
  </service>
  <provider android:name="androidx.startup.InitializationProvider" tools:node="merge">
    <meta-data android:name="androidx.work.WorkManagerInitializer" tools:node="remove"/>  <!-- Hilt WorkerFactory -->
  </provider>
  <!-- every other component: android:exported="false" (FCM service declared by :core:notifications, exported=false) -->
</application>
```
- This is exactly the APP-SEC-14 list (02 §17): `INTERNET`, `ACCESS_NETWORK_STATE`, `POST_NOTIFICATIONS`, `USE_BIOMETRIC`, `HIDE_OVERLAY_WINDOWS`.
- The **merged-manifest audit** (CI, build-logic) fails if any permission outside this list plus the library allowlist appears. The library allowlist is `WAKE_LOCK`, `RECEIVE_BOOT_COMPLETED`, `FOREGROUND_SERVICE` (WorkManager) and `com.google.android.c2dm.permission.RECEIVE` (FCM).
- `appLinkHost` is a flavor placeholder (e.g., `app.dev.<domain>`). `/.well-known/assetlinks.json` is served by the web/backend with the Play App Signing SHA-256.

**XML resources:**

| File | Content |
|---|---|
| `network_security_config.xml` (main) | `<base-config cleartextTrafficPermitted="false"><trust-anchors><certificates src="system"/></trust-anchors></base-config>`. Pinning is in OkHttp (`:core:network`), not XML, so the pins rotate with the flavor config. |
| `data_extraction_rules.xml` / `backup_rules.xml` | Exclude `database/tthoron.db*`, `file/datastore/device.pb`, `file/datastore/secure_tokens.pb`, `sharedpref/tthoron_keyset.xml` (Tink keyset, `:core:security`), and `file/coil_cache/`. Applies to both `cloud-backup` and `device-transfer`. |
| `locales_config.xml` | `en`, `bn` |

## 5. UI composition
- **`MainActivity : AppCompatActivity`** (a `FragmentActivity`, so `BiometricPrompt` works; AppCompat provides the per-app locale backport). **`onCreate`:**
  1. `installSplashScreen().setKeepOnScreenCondition { gate is Loading }`, with a hard cap of 400 ms extra (02 APP-SCR-01). After the cap, the Desk skeleton shows.
  2. `enableEdgeToEdge()`.
  3. `setContent { KTheme(theme, reduceMotion) { AppRoot() } }`.
- **`AppRoot`:**
  - `gate is System` → `SystemGate` (force update, maintenance, restricted). These screens are owned by `:feature:settings` and reached via `SystemRoute(kind)`. `AppNavHost` starts at it with `popUpToRoot`.
  - Otherwise `AppScaffold` + `AppNavHost` with two nested graphs: `AuthGraph` (Onboarding, SignIn, Otp, ProfileSetup) and `MainGraph` (everything else). Start destination: `when(gate) { Onboarding → OnboardingRoute; SignedOut → SignInRoute; else → DeskRoute }`.
  - `Ready(limited = true)` overlays a `KBanner` (limited mode) through `LocalBannerHost`.
- **`AppNavHost`** registers each feature through its `NavGraphBuilder.<name>Screen(navigator)` extension (android/SPEC §3). `LensRoute` is a `dialog<LensRoute>` destination with `DialogProperties(usePlatformDefaultWidth = false)`, which the lens feature renders with `KSheetSurface`.
- **`AppScaffold`:**
  - `NavigationSuiteScaffold`: bottom bar (`KNavBar`) on compact width, rail (`KNavRail`) on medium and expanded.
  - Destinations: Desk, Library, Agents, You.
  - The **bar is hidden** on `ThreadRoute`, `WeaveRoute`, `ImageStudioRoute`, `ImageViewerRoute`, `DocPreviewRoute`, `CheckoutRoute`, `PaymentResultRoute`, `AgentBuilderRoute`, and system routes.
  - Expanded width: Desk and Library render a `ListDetailPaneScaffold` (02 §5.3) whose detail pane hosts the thread content composable exported by the thread feature's navigation contract. The navigator still records `ThreadRoute` so back behavior works.
- **`AppNavigatorImpl`:**
  - `navigate(route, popUpToRoot)`: `launchSingleTop = true`. Top-level destinations save and restore state.
  - `back()`: `navController.navigateUp()`.
  - `openExternal(url)`: Custom Tabs. The caller has already shown the domain-confirm sheet (APP-SEC-11).
- **Deep links** (`DeepLinks.kt`):

  | Link | Route |
  |---|---|
  | `/t/{id}` | `ThreadRoute(id)` |
  | `/pay/return?intent={id}` | `PaymentResultRoute(id)` |
  | `/invite/{token}` | `InviteRoute(token)` (Phase 3) |
  | `/agents/{id}` | `AgentDetailRoute(id)` |

  IDs are validated against `^[0-9a-f-]{36}$`; invite tokens against `^[A-Za-z0-9_-]{16,128}$`. Anything else is ignored.
- **Notification taps** (`NotificationTarget` from `:core:notifications` → route, mapped here):

  | Target | Route |
  |---|---|
  | `Thread(conversationId)` | `ThreadRoute(conversationId)` |
  | `Image(imageId)` | `ImageViewerRoute(imageId)` |
  | `Docs(conversationId, fileId)` | `DocsRoute(conversationId)` (file ready / rejected) |
  | `PaymentResult(intentId)` | `PaymentResultRoute(intentId)` |
  | `Wallet` / `Security` | `WalletRoute` / `SecurityRoute` | When signed out, the pending deep link is stored in memory and replayed after sign-in.
- **Window flags:**
  - `hideInRecents` → `FLAG_SECURE` app-wide (APP-SEC-07, optional).
  - Per-screen `FLAG_SECURE` comes from the `:core:ui` `SecureScreen {}` wrapper used by features.

## 6. Interactions & states
- **Force update:**
  - When `AppGate.System(ForceUpdate)`, `InAppUpdater` checks `AppUpdateInfo`. If an update is available and immediate is allowed, it launches the immediate flow.
  - Otherwise it opens the Play listing.
  - **Flexible update:** offered on the You screen when `latestVersion > versionCode`, completed on next launch.
- **Maintenance:** history stays readable from cache when the user taps "View history" (Library in read-only mode via a flag).
- **App lock:** if `settings.appLock.enabled` and the app was backgrounded longer than `settings.appLock.timeout.seconds`, `BiometricGate` covers the content before the first frame on resume. `BiometricGate` and `LockScreen` live **here** (`ai.tthoron.app.lock`), so `:core:security` stays UI-free.
  - `@Composable fun BiometricGate(controller: AppLockController, content: @Composable () -> Unit)` renders `LockScreen` **instead of** the content while `controller.locked` is true. It replaces the content; it never overlays it with alpha.
  - `LockScreen` is a full-screen `canvas` with a centered brand knot mark, the `Fingerprint` icon, and a `KBrandButton("Unlock")`. The accent color is unused here. Tapping Unlock calls `controller.authenticate(activity, AuthReason.Unlock)`.
  - The window is set to `FLAG_SECURE` while locked, using `SecureScreen` from `:core:ui`.
  - Accessibility: the Unlock button is focused on start and announced as "App locked. Unlock". It works with TalkBack and device credentials.
- **Back:** predictive back is enabled. On a root destination, the system handles back.

## 7. Data & dependencies
- All `:feature:*` and `:core:*` modules.
- Uses `ObserveAppGateUseCase`, `SettingsRepository`, `ConfigRepository`, and `Play Core app-update-ktx`.
- **Startup initializers (App Startup), in order:**
  1. `LoggingInitializer` (installs the `AppLog` tree).
  2. `StrictModeInitializer` (debug only: `detectAll` with `penaltyLog`; `penaltyDeath` when `BuildConfig.STRICT_FATAL`, set in instrumented tests).
  3. `SettingsPrewarmInitializer` (first DataStore read on IO).
  4. `LocaleInitializer` (applies `AppLanguage` via `AppCompatDelegate.setApplicationLocales`).
  5. WorkManager via `Configuration.Provider`.
  6. Notification channels (`:core:notifications` initializer).
- **Deferred until after the first frame** (`ReportDrawn`): catalog/config refresh, FCM token sync, `StreamRecovery`.

## 8. Accessibility & localization
- The per-app language comes from `locales_config.xml`.
- `KTheme` receives `reduceMotion = settings.reduceMotion || animatorDurationScale == 0`.
- Splash text: none (logo only).

## 9. Performance
- **Cold start budget:** < 800 ms mid-range, < 1.5 s low-end (02 §16.1).
  - Nothing heavier than the DataStore pre-warm runs before the first frame.
  - Hilt graph creation is lazy: `@Singleton` providers are `Lazy<>` where expensive (OkHttp, Room).
- `reportFullyDrawn()` is called when the Desk's first Room emission renders. `ReportDrawnWhen` measures TTFD.
- Baseline and Startup Profiles from `:benchmark` are packaged here (`src/main/baseline-prof.txt`, generated).
- No `Application.onCreate` network I/O.

## 10. Security & abuse
- APP-SEC-05: `debuggable = false` in release. WebView debugging is never enabled. `ScrubbingLogTree` drops messages in release except a fixed allowlist of breadcrumb tags.
- APP-SEC-06: backup rules (§4.1). APP-SEC-07: secure flags. APP-SEC-09: App Links only, `exported = false` elsewhere, `PendingIntent.FLAG_IMMUTABLE` (lint).
- APP-SEC-14: merged-manifest permission audit.
- `AppCacheWipeHook`: Coil `memoryCache.clear()` and `diskCache.clear()` on wipe.

## 11. Analytics
- `app_open` (cold/warm) and `stream_reattach` (via data) are covered elsewhere.
- Emitted here: `app_open{start_type, ttid_ms}` after the first frame, consent-gated.

## 12. Tests & acceptance checklist
- [ ] Merged-manifest test: the permission set equals the declared + allowlist. All non-launcher components have `exported = false`. The `autoStoreLocales` service is present.
- [ ] `MainActivity` is an `AppCompatActivity` (compile-time check in a unit test); `BiometricPrompt` and `AppCompatDelegate.setApplicationLocales` both work on API 26 and 33.
- [ ] `assetlinks` autoVerify: an instrumented test resolves each App Link path to `MainActivity`. Deep-link parser unit tests cover valid and invalid IDs.
- [ ] `MainViewModelTest`: every `AppGate` maps to the right start destination or system screen. Pending deep links replay after sign-in.
- [ ] UI test: the bar is hidden on the full-screen routes listed in §5. The rail appears at 840 dp width (Robolectric qualifiers).
- [ ] Backup rules: unit test parses both XML files and asserts the 5 exclusions.
- [ ] StrictMode: the instrumented smoke test (`STRICT_FATAL`) passes through cold start → Desk → Thread.
- [ ] Macrobenchmark startup thresholds are met (see `:benchmark`).
- [ ] Force-update path: a fake `AppUpdateManager` (`FakeAppUpdateManager`) triggers the immediate flow when `minSupportedVersion > versionCode`.
