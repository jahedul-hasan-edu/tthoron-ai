# :core:testing — Implementation Spec
> Folder: `android/core/testing/` (+ `android/tools/color-coverage/`) · Parent: 02 §3.2, §22 · Screens: all (test support) · Backlog: APP-002 · Status: Draft v0.1

## 1. Purpose & scope
- **Owns:**
  - Shared test infrastructure: fakes for **every** `:core:domain` repository and service, `FakeStreamingApi`, coroutine rules, Turbine helpers.
  - Roborazzi screenshot configuration and the matrix helper.
  - The MockWebServer **SSE script DSL**.
  - The **60-30-10 color-coverage tool**.
- **Does NOT own:** tests themselves (each module owns its tests) or benchmark fixtures (`:benchmark`).
- Consumed as `testImplementation`/`androidTestImplementation` only. It is never on a release classpath (the module-graph check enforces this).

## 2. Package & file layout
```
ai.tthoron.core.testing/
  rules/        MainDispatcherRule (JUnit4), MainDispatcherExtension (JUnit5), TestDispatchersModule (Hilt @TestInstallIn)
  time/         TestClock (settable Instant), advanceBy helpers
  fakes/        FakeAuthRepository, FakeCatalogRepository, FakeConfigRepository, FakeConversationRepository, FakeMessageRepository,
                FakeCompareRepository, FakeLensStore, FakeWalletRepository, FakeBillingRepository, FakeFileRepository,
                FakeImageRepository, FakeAgentRepository, FakeUsageRepository, FakeProfileRepository, FakeSessionRepository,
                FakeSettingsRepository, FakeReportRepository, FakeNetworkMonitor, FakeLocalDataWiper, FakeStreamingApi,
                FakeIntegrityTokenProvider, FakeTokenCipher, FakeTokenStore
  data/         TestData (builders: aModel(), aWallet(), aConversation(), aMessage(), aPlan(), anAgent(), … with sane defaults)
  turbine/      FlowTestExt.kt (awaitState, awaitEffect, expectNoEvents helpers for MviViewModel)
  sse/          SseScript DSL + SseDispatcher (MockWebServer)
  screenshot/   ScreenshotMatrix, RoborazziDefaults, @ScreenshotTest annotation, captureMatrix()
android/tools/color-coverage/   JVM CLI + Gradle task `colorCoverage` (§4.1)
```

## 3. Public API

### 3.1 Fakes (pattern)
```kotlin
class FakeMessageRepository : MessageRepository {
    val sent = mutableListOf<SendRequest>()                       // call recorder
    var sendScript: (SendRequest) -> Flow<StreamEvent> = { flowOf(StreamEvent.Done(1, 0, DoneStatus.Complete)) }
    val threads = MutableStateFlow<Map<ConversationId, List<Message>>>(emptyMap())
    override fun send(request: SendRequest) = sendScript(request).onStart { sent += request }
    /* every other android/SPEC §5 method implemented with recorder + controllable result (Outcome) */
}
```
- **Every fake implements its interface fully** (compile-checked).
  - Commands return a `var next<Method>: Outcome<T>` that tests can set.
  - Observables are `MutableStateFlow`s.
- `TestData` builders use defaults that are valid against the `:core:model` field rules (e.g., `aWallet(available = Credits.ofCredits(500))`).

### 3.2 Coroutines and Turbine
```kotlin
class MainDispatcherRule(val dispatcher: TestDispatcher = UnconfinedTestDispatcher()) : TestWatcher()
suspend fun <S : Any> ReceiveTurbine<S>.awaitState(predicate: (S) -> Boolean): S   // skips intermediate states
fun <S : Any, I : Any, E : Any> MviViewModel<S, I, E>.test(block: suspend StateEffectTurbines<S, E>.() -> Unit)
```
- `TestDispatchersModule` replaces `@Dispatcher(IO/Default)` with the rule's `TestDispatcher`, which enables virtual-time tests of backoff, checkpoints, and polling.

### 3.3 SSE script DSL (MockWebServer)
```kotlin
val server = MockWebServer().apply { dispatcher = SseDispatcher {
    onSend(path = "/v1/conversations/{id}/messages") { req ->
        assertHeader("Idempotency-Key"); assertHeader("X-Device-Id")
        meta(generationId = "g1", messageId = "m1", modelId = "lite-a", holdMc = 45_000)
        delta("Hel"); delta("lo"); pause(200.milliseconds)
        dropConnection()                                  // abrupt close → client reattach path
    }
    onReattach(generationId = "g1") { lastEventId ->     // GET /v1/generations/g1/stream, Last-Event-ID asserted
        check(lastEventId == 3L)
        delta(" world"); citation(n = 1, fileId = "f1", page = 4, snippet = "…")
        usage(inTokens = 10, outTokens = 3, creditsMc = 1_200); done("complete")
    }
    heartbeatEvery(15.seconds)                            // ": hb" comments
    onProblem(path = "/v1/compare", status = 402, code = "credits.insufficient", meta = mapOf("required_mc" to 90_000, "available_mc" to 10_000))
}}
```
- Event IDs auto-increment per generation and match the wire format of 01 §6.3 exactly (`event:`, `id:`, `data:` JSON).
- Helpers: `malformed(raw)`, `duplicate(lastN)`, `stall(duration)` (no heartbeat, for the watchdog test), `reconnectHint()` (`event: reconnect`), `lane(n) { … }` (Weave).

### 3.4 Screenshot matrix (Roborazzi + Robolectric)
```kotlin
enum class ScreenshotTheme { Light, Dark };  enum class ScreenshotLocale(val tag: String) { En("en"), Bn("bn") }
data class ScreenshotVariant(val theme: ScreenshotTheme, val locale: ScreenshotLocale, val fontScale: Float /* 1.0f, 2.0f */)
val FullMatrix: List<ScreenshotVariant>   // 2 × 2 × 2 = 8 variants
fun captureMatrix(name: String, variants: List<ScreenshotVariant> = FullMatrix, content: @Composable () -> Unit)
```
- Uses `RuntimeEnvironment.setQualifiers("+night|+notnight", "+b+bn|+en")` and `setFontScale`.
- Files are named `<module>/<Name>_<state>_<theme>_<locale>_<scale>.png` under `src/test/screenshots/`. They are committed and verified in CI (`verifyRoborazzi*`).
- Defaults: `RoborazziOptions(compareOptions = CompareOptions(changeThreshold = 0.01f))`, `@GraphicsMode(NATIVE)`, `@Config(sdk = [34], qualifiers = "w411dp-h891dp-xxhdpi")`.
- `KTheme` is wrapped with `reduceMotion = true`, so animations settle deterministically.

## 4. State model

### 4.1 60-30-10 color-coverage tool (02 §3.2)
- **Input:** Roborazzi PNGs (`build/outputs/roborazzi/**` or committed `src/test/screenshots/**`, `fontScale = 1.0` only) plus the token palette.
- **Palette source:** `kantha-tokens.json` exported by a `:core:designsystem` unit test task (`exportTokens`) from the Kotlin tokens. Shape: `{ "light": { "canvas": "#F7F5F0", … }, "dark": {…}, "families": { "canvas": "dominant", "brand": "brand", "accent": "accent", "success": "semantic", … } }`. The tool fails fast if the file is missing; it never falls back to stale hard-coded values.
- **Algorithm (per image):**
  1. Convert each pixel to CIELAB.
  2. Find the nearest token of the image's theme by ΔE2000.
  3. If ΔE ≤ 6, count it toward that token's family. Otherwise count it as `other` (anti-aliasing, photos, blurhash). The status bar region is ignored.
  4. Compute shares over the counted pixels: `dominant`, `brand`, `accent + semantic` (the 10% budget), and `other`.
- **Archetype targets** come from `color-coverage-targets.yaml`. Screen-name prefix → archetype, ±5 percentage points tolerance:
  - `Desk*` 60/30/10
  - `Thread*` 62/30/8
  - `Wallet*` and `Plans*` 55/35/10
  - `Settings*` 70/27/3
  - Components (`K*`) are skipped.
- **Output:** `build/reports/color-coverage/report.{json,md}`. The CI step posts the markdown as a PR comment. **Non-blocking (warn)**, per 02 §3.2. Any screen with an `accent` share > 15% is highlighted as "accent overuse".

## 5. UI composition
N/A.

## 6. Interactions & states
N/A.

## 7. Data & dependencies
- `junit4`, `junit-jupiter` (+ `android-junit5` plugin for JVM modules), `kotlinx-coroutines-test`, `app.cash.turbine`, `okhttp-mockwebserver`, `robolectric`, `roborazzi` (+ compose and junit rule artifacts), `androidx.compose.ui:ui-test-junit4`, `hilt-android-testing`, `androidx.work:work-testing`, `androidx.room:room-testing`, `androidx.test.ext:junit`.
- `:core:domain`, `:core:model`, `:core:common`, `:core:ui` (for `MviViewModel` helpers), `:core:designsystem` (for `KTheme` in screenshots), and `:core:network` (`FakeStreamingApi` implements `StreamingApi`).

## 8. Accessibility & localization
- `captureMatrix` always includes `bn` at `fontScale 2.0`, which is the most layout-hostile combination (02 §10).
- `AccessibilityChecks.enable()` (ATF) is applied by `ComposeA11yRule` for Compose UI tests, wrapping `createAndroidComposeRule` with ATF validation and `setRunChecksFromRootView(true)`.

## 9. Performance
- Fakes are synchronous and allocation-light. There are no real delays, only virtual time via `TestDispatcher`.
- The color tool samples every 2nd pixel on images > 1 MP. Its runtime must stay under 30 s for 400 screenshots in CI.

## 10. Security & abuse
- Never depended on by `main` source sets (module-graph rule).
- No real secrets: `FakeTokenCipher` is reversible XOR, clearly named, and in test only.
- SSE fixtures contain no real user data.

## 11. Analytics
- `FakeAnalytics` records events so ViewModel tests can assert taxonomy compliance with 02 §21.
- It lives here and implements the `:core:analytics` API.

## 12. Tests & acceptance checklist
- [ ] Every interface in android/SPEC §5 (plus the `:core:domain` additions) has a fake. The compile-time check is `FakesCompletenessTest`, which instantiates all fakes via reflection list.
- [ ] `SseDispatcher` self-tests: wire format matches 01 §6.3 (golden file). `dropConnection` causes `IOException` client-side. `Last-Event-ID` assertion fails on a mismatch.
- [ ] `captureMatrix` produces 8 files with the expected names. The `bn` variant actually renders Bengali glyphs (pixel diff vs `en` > threshold).
- [ ] Color tool: synthetic images with known 60/30/10 shares are reported within ±1 pp. A missing palette file causes a hard failure.
- [ ] `MainDispatcherRule` + `TestDispatchersModule` let a 6-step backoff (31.5 s total) complete instantly in virtual time.
