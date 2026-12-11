# build-logic — Implementation Spec
> Folder: `android/build-logic/` (+ `android/lint-rules/`, `android/gradle/`, `.github/workflows/android-*.yml`) · Parent: 02 §12.1, §16.2, §23 · Backlog: APP-001, APP-002 · Status: Draft v0.1

## 1. Purpose & scope
- **Owns:**
  - Gradle convention plugins (an included build).
  - The version catalog, flavors and build types, R8 policy.
  - Custom lint rules (`:lint-rules`), detekt and spotless configuration.
  - The module-graph check, the Compose stability gate, and the merged-manifest permission audit.
  - The GitHub Actions workflows, Play publishing, and staged rollout.
- **Does NOT own:** module source code, benchmark tests (`:benchmark`), or MobSF rules content (security team).

## 2. Package & file layout
```
android/
  settings.gradle.kts            includeBuild("build-logic"); dependencyResolutionManagement { versionCatalogs }; all modules
  gradle.properties              org.gradle.configuration-cache=true, caching=true, parallel=true, jvmargs=-Xmx4g,
                                 android.nonTransitiveRClass=true, kotlin.code.style=official
  gradle/libs.versions.toml      [versions] [libraries] [bundles] [plugins]  (single source of versions)
  gradle/verification-metadata.xml   dependency verification (APP-SEC-17)
  compose_compiler_config.conf   stability config: ai.tthoron.core.model.**, kotlinx.datetime.*, kotlinx.collections.immutable.*
  build-logic/convention/src/main/kotlin/
    AndroidApplicationConventionPlugin.kt, AndroidApplicationComposeConventionPlugin.kt, AndroidLibraryConventionPlugin.kt,
    AndroidLibraryComposeConventionPlugin.kt, AndroidFeatureConventionPlugin.kt, AndroidHiltConventionPlugin.kt,
    AndroidRoomConventionPlugin.kt, JvmLibraryConventionPlugin.kt, AndroidTestConventionPlugin.kt,
    QualityConventionPlugin.kt (detekt+spotless+lint), ModuleGraphPlugin.kt (+ ModuleGraphRules.kt), ManifestAuditPlugin.kt,
    ComposeStabilityGatePlugin.kt, Flavors.kt, KotlinAndroid.kt, AndroidCompose.kt
  lint-rules/                    JVM module `:lint-rules` (com.android.lint:lint-api), consumed via lintChecks(project(":lint-rules"))
.github/workflows/  android-ci.yml, android-nightly.yml, android-release.yml, android-promote.yml
```

## 3. Public API — plugin IDs

| Plugin ID | Applies to | Configures |
|---|---|---|
| `tthoron.android.application` | `:app` | AGP app, `compileSdk` latest stable (36), `minSdk 26`, `targetSdk 36`, Java 17 toolchain, flavors (§4), build types, R8, `versionCode` from CI (`GITHUB_RUN_NUMBER` + offset), BuildConfig fields, signing (release from env) |
| `tthoron.android.application.compose` | `:app` | Kotlin Compose compiler plugin, stability config, compiler reports when `-PcomposeReports` |
| `tthoron.android.library` | Android `core` libs | Same SDK/toolchain, `consumer-rules.pro`, flavor-less (`missingDimensionStrategy`), resource prefix off, unit-test Robolectric options |
| `tthoron.android.library.compose` | `designsystem`, `ui`, `billing`, `security` (UI helpers) | Compose + previews + Roborazzi plugin |
| `tthoron.android.feature` | every `:feature:*` | library + library.compose + hilt. **Adds the default deps exactly per android/SPEC §4** (`:core:{common, model, domain, ui, designsystem, navigation, analytics}`), `hilt-navigation-compose`, `lifecycle-runtime-compose`, `kotlinx-serialization` (routes). Test deps from `:core:testing`. |
| `tthoron.android.hilt` | modules with DI | KSP + Hilt (`com.google.dagger.hilt.android`) |
| `tthoron.android.room` | `:core:database` | Room Gradle plugin, `schemaDirectory("$projectDir/schemas")`, KSP |
| `tthoron.jvm.library` | `:core:{common, model, domain}` | `kotlin("jvm")`, Java 17. **Fails the build if any `com.android`/`androidx` (non-JVM) artifact is on the classpath** (allowlist: `androidx.paging:paging-common`). |
| `tthoron.android.test` | `:benchmark` | `com.android.test`, `targetProjectPath = ":app"`, `androidx.baselineprofile` |
| `tthoron.quality` | root (applied to all) | detekt (+ `io.nlopez.compose.rules:detekt`), spotless (ktlint), Android Lint (`warningsAsErrors` for custom IDs, `lintChecks(project(":lint-rules"))`, `abortOnError = true`, baseline per module) |
| `tthoron.module.graph` | root | Task `checkModuleGraph`: walks `project` dependencies and fails on any edge not allowed by android/SPEC §4 (rules encoded in `ModuleGraphRules.kt`). Also `generateModuleGraph` (Mermaid, `docs/module-graph.md`). |
| `tthoron.manifest.audit` | `:app` | Task `auditMergedManifest` per variant: the permission set must equal `:app` SPEC §4.1 plus the library allowlist. Every component except `MainActivity` must have `exported = false`. |
| `tthoron.compose.stability` | root | Task `checkComposeStability`: parses compiler reports (`*-composables.txt`) for `:core:designsystem` and `:core:ui`. Fails on any `restartable` and non-`skippable` composable with an `unstable` parameter not listed in `compose-stability-baseline.txt`. |

## 4. State model — flavors and build types
```kotlin
flavorDimensions += "env"
productFlavors {
  create("dev")     { applicationIdSuffix = ".dev";     buildConfigField("String","API_BASE_URL","\"https://api.dev.<domain>/v1/\"");     manifestPlaceholders["appLinkHost"]="app.dev.<domain>" }
  create("staging") { applicationIdSuffix = ".staging"; buildConfigField("String","API_BASE_URL","\"https://api.staging.<domain>/v1/\""); manifestPlaceholders["appLinkHost"]="app.staging.<domain>" }
  create("prod")    {                                   buildConfigField("String","API_BASE_URL","\"https://api.<domain>/v1/\"");         manifestPlaceholders["appLinkHost"]="app.<domain>" }
}
// per-flavor BuildConfig: CERT_PINS (comma-separated sha256/ SPKI, ≥2), PINS_EXPIRE ("YYYY-MM-DD"), GOOGLE_SERVER_CLIENT_ID,
//                        PLAY_INTEGRITY_PROJECT_NUMBER (Long), STRICT_FATAL (false; true for instrumented test runs)
buildTypes {
  debug     { isDebuggable = true; applicationIdSuffix appended ".debug" only for dev }
  release   { isMinifyEnabled = true; isShrinkResources = true; proguardFiles(getDefaultProguardFile("proguard-android-optimize.txt"), "proguard-rules.pro") }
  create("benchmark") { initWith(getByName("release")); signingConfig = signingConfigs["debug"]; matchingFallbacks += "release"; isProfileable = true }
}
```
- Module placeholder: `ai.tthoron.app` (D-07).
- The app icon and name differ per flavor through `src/<flavor>/res`.

### 4.1 R8 policy (APP-SEC-05)
- AGP 8+ runs **R8 full mode** by default. It must not be disabled (`android.enableR8.fullMode` stays at its default).
- **Keep rules come from library consumer rules** (kotlinx-serialization, Retrofit, OkHttp, Room, Tink, Play services). App-level `proguard-rules.pro` holds only:
  - `-assumenosideeffects class ai.tthoron.core.common.AppLog { public void d(...); }`
  - `-keepattributes SourceFile,LineNumberTable` and `-renamesourcefileattribute SourceFile`, so Crashlytics deobfuscates.
  - Nothing else.
- **Forbidden:** `-keep class ai.tthoron.**` and `-dontobfuscate`. The `checkProguardRules` grep task fails on either.
- `mapping.txt` is uploaded to Crashlytics (Gradle plugin) and Play (bundle).

### 4.2 Custom lint rules (`:lint-rules`)

| ID | Severity | Detects |
|---|---|---|
| `RawColorUsage` | error | `Color(0x…)`, `Color(r,g,b[,a])`, or `Color.Red`-style constants outside `ai.tthoron.core.designsystem` (02 §3.2) |
| `HardcodedComposeText` | error | String literal passed to `Text(text=…)`, `K*` component `text`/`label`/`contentDescription` params, outside `@Preview` functions and test source sets |
| `MaterialThemeAccess` | warning | `MaterialTheme.colorScheme/typography/shapes` outside designsystem (use `KTheme`) |
| `GlobalScopeUsage` | error | `GlobalScope.` anywhere (02 §12.2) |
| `AndroidLogUsage` | error | `android.util.Log.*`. Use `AppLog` (APP-SEC-18). |
| `MutablePendingIntent` | error | `PendingIntent.get*` without `FLAG_IMMUTABLE` (APP-SEC-09) |
| `WebViewInFeature` | error | `android.webkit.WebView` usage anywhere (APP-SEC-11/12) |

## 5. UI composition
N/A.

## 6. Interactions & states
N/A.

## 7. Data & dependencies — CI workflows

| Workflow | Trigger | Jobs |
|---|---|---|
| `android-ci.yml` | PR touching `android/**` or `api/**` | **static**: `spotlessCheck detekt lintDevDebug checkModuleGraph auditMergedManifest checkProguardRules` · **unit**: `testDevDebugUnitTest verifyRoborazziDevDebug` (uploads diff images on failure), plus a `colorCoverage` report comment (non-blocking, `:core:testing`) · **build**: `bundleProdRelease`, then `bundletool get-size total` < 15 MB (02 §16.1) and `checkComposeStability` · **contract**: OpenAPI-generated client compiles against `api/openapi.yaml` · **mobsf**: MobSF static scan of `assembleProdRelease` APK. High findings fail. |
| `android-nightly.yml` | cron 02:00 Asia/Dhaka | Macrobenchmarks on Firebase Test Lab (device matrix in `:benchmark`), regression gate (>10%), Baseline Profile regeneration (opens a PR if changed), staging contract test |
| `android-release.yml` | tag `android-v*` | `bundleProdRelease` signed with the upload key (secrets: `UPLOAD_KEYSTORE_B64`, `UPLOAD_KEY_ALIAS`, `UPLOAD_KEY_PASSWORD`, `UPLOAD_STORE_PASSWORD`). Gradle Play Publisher (`com.github.triplet.play`) → **internal** track. Release notes from `android/app/src/main/play/release-notes/{en-US,bn-BD}/default.txt`. |
| `android-promote.yml` | `workflow_dispatch(track, userFraction)` | Promote internal → closed → production with `userFraction` 0.05 → 0.20 → 0.50 → 1.0. **Gate script:** queries the Play Developer Reporting API for crash-free users ≥ 99.5% and user-perceived ANR < 0.2% over the last 24 h on the current fraction, and refuses to promote otherwise. |

- Caching: Gradle build cache (GitHub cache), configuration cache, and the JDK 17 toolchain via `actions/setup-java`.
- Secrets are never echoed. Release signing happens only in `android-release.yml` on protected tags.

## 8. Accessibility & localization
- Lint `MissingTranslation` is promoted to error for `values-bn`.
- `HardcodedComposeText` enforces resources (02 §11).

## 9. Performance
- Configuration cache and build cache are enabled. Convention plugins avoid `afterEvaluate`.
- Compose compiler **strong skipping** stays on (Kotlin 2.x default). The stability config marks the model and datetime types as stable (02 §16.2).
- Baseline Profile packaging: the `androidx.baselineprofile` consumer is applied on `:app` (`baselineProfile(project(":benchmark"))`).

## 10. Security & abuse
- APP-SEC-17: `verification-metadata.xml` (SHA-256 for all artifacts). Renovate is grouped weekly. OWASP dependency-check runs in nightly.
- APP-SEC-05: R8 policy §4.1. APP-SEC-14: `auditMergedManifest`. APP-SEC-09/11/12: lint rules §4.2.
- The upload key exists only in CI secrets. Play App Signing holds the app signing key.

## 11. Analytics
N/A.

## 12. Tests & acceptance checklist
- [ ] Each convention plugin has a Gradle TestKit test applying it to a fixture module (SDK levels, toolchain, deps added).
- [ ] `checkModuleGraph` fails on a fixture where `:feature:thread` depends on `:feature:lens`, and passes on the real graph.
- [ ] `tthoron.jvm.library` fails when an `androidx.core` dependency is added to `:core:model`.
- [ ] Lint rule tests (`lint-tests` `TestLintTask`) for all 7 rules: positive and negative cases, including `@Preview` exemption.
- [ ] `auditMergedManifest` fails if a library adds `CAMERA`.
- [ ] `checkProguardRules` fails on `-dontobfuscate`.
- [ ] Bundle size job reports and fails when > 15 MB.
- [ ] A dry run of `android-promote.yml` against fake vitals refuses promotion below the thresholds.
