# :benchmark — Implementation Spec
> Folder: `android/benchmark/` · Parent: 02 §16, §22 · Screens: APP-SCR-06, 07 · Backlog: APP-007, APP-122 · Status: Draft v0.1

## 1. Purpose & scope
- **Owns:** Macrobenchmark tests, Baseline and Startup Profile generators, the benchmark device matrix, and the nightly regression gate.
- **Does NOT own:** app code. The `benchmark` build type and its seeding and fake-backend sources live in `:app` `src/benchmark/`; this spec defines what they must do.
- Module type: `com.android.test` via `tthoron.android.test`, `targetProjectPath = ":app"`, flavor `prod`, build type `benchmark` (profileable, R8 on, debug-signed).

## 2. Package & file layout
```
android/benchmark/
  devices.yaml                          FTL matrix (§7)
  baselines/                            last-accepted medians per device (JSON), updated by nightly on green
  src/main/kotlin/ai/tthoron/benchmark/
    StartupBenchmark.kt                 cold / warm / hot × CompilationMode
    DeskScrollBenchmark.kt              Desk carousel + list fling
    ThreadScrollBenchmark.kt            300-message thread with code blocks + markdown
    StreamingRenderBenchmark.kt         2,000-token fake stream render
    LensSheetBenchmark.kt               open/close Model Lens sheet (dialog destination)
    baselineprofile/BaselineProfileGenerator.kt   journeys (§4)
    util/Journeys.kt                    UiAutomator helpers (by resource-id test tags), seed/launch intents
    util/RegressionGate.kt              compares results JSON with baselines/
android/app/src/benchmark/kotlin/ai/tthoron/app/
    BenchmarkBackendInitializer.kt      starts in-process MockWebServer + points API base URL to it (benchmark build type only)
    BenchmarkSeeder.kt                  seeds Room from fixtures on intent extra `seed=<name>`
    fixtures/                           thread300.json, desk.json, stream2000.sse
```

## 3. Public API
N/A (test module). Its contract with `:app`:
- **Launch extras:** `seed=desk|thread300`, `stream=stream2000`, `skipAuth=true` (benchmark build type only; it fakes a signed-in session with a static fake token accepted only by the in-process server).
- **Test tags** used by UiAutomator, which must exist in features via `Modifier.testTag` with `testTagsAsResourceId = true` on the root:
  `desk_list`, `desk_dock`, `thread_list`, `composer_input`, `send_button`, `lens_bar`, `lens_sheet`.

## 4. State model — journeys and metrics

| Test | Scenario | Metrics | Modes |
|---|---|---|---|
| `StartupBenchmark` | Launch → Desk rendered from seeded Room (`reportFullyDrawn`) | `StartupTimingMetric` (TTID, TTFD) | `StartupMode.COLD`, `WARM`, `HOT` × `CompilationMode.None()`, `Partial(BaselineProfileMode.Require)` · 10 iterations |
| `DeskScrollBenchmark` | Seed `desk`, fling the continue carousel ×3 and the list ×5 | `FrameTimingMetric` | `Partial(Require)` · 10 iterations |
| `ThreadScrollBenchmark` | Seed `thread300` (300 messages, 40 code blocks, Bangla and English, tables) → fling up ×10, down ×10 | `FrameTimingMetric`, `TraceSectionMetric("Markdown.parse", Mode.Sum)` | `Partial(Require)` |
| `StreamingRenderBenchmark` | Seed thread, type a prompt, send. The fake server streams `stream2000.sse`: 2,000 tokens at ~60 tok/s, including 3 code blocks and a table. | `FrameTimingMetric`, `TraceSectionMetric("stream.render")`, `TraceSectionMetric("stream.tokenToFrame", Mode.Max)` | `Partial(Require)` |
| `LensSheetBenchmark` | Open and close the Lens sheet ×10 | `FrameTimingMetric` | `Partial(Require)` |

**Trace sections required in app code** (`androidx.tracing.trace("…")`):
- `stream.render` around the streaming-slice recomposition (`:feature:thread`).
- `stream.tokenToFrame`, measured from delta receipt (data layer timestamp) to the frame commit (feature `Choreographer` callback).
- `Markdown.parse` in `:core:ui`.
- `desk.firstEmission` in `:core:data`.

**`BaselineProfileGenerator`** (`BaselineProfileRule`, `includeInStartupProfile = true` for journey 1). The journeys:
1. Cold start → Desk.
2. Open a recent thread → scroll.
3. Type and send → stream complete (fake).
4. Open the Lens sheet → pick a model.
5. You → Wallet → Plans.
6. Library tab switch.

Output goes to `:app` `src/main/baseline-prof.txt`, and `startup-prof.txt` drives dex layout optimization.

## 5. UI composition
N/A.

## 6. Interactions & states
- The fake server (`BenchmarkBackendInitializer`) serves `/v1/config`, `/v1/models`, `/v1/plans`, `/v1/credits/wallet`, `/v1/conversations*`, and the SSE send and reattach endpoints from fixtures.
- Latency is fixed at 20 ms. No real network is used, so results are deterministic.

## 7. Data & dependencies
- `androidx.benchmark:benchmark-macro-junit4`, `androidx.test.uiautomator`, `androidx.baselineprofile`, `androidx.tracing`.
- **Device matrix** (`devices.yaml`, Firebase Test Lab physical devices chosen by class from the FTL catalog at setup time):

| Class | Spec | API | Gate |
|---|---|---|---|
| `low` | ≤ 3 GB RAM, 60 Hz | 26–29 | **Gating** (02 §16.1 low-end budgets) |
| `mid` | ~6 GB | 33 | **Gating** (mid-range budgets) |
| `high` | flagship, 90/120 Hz | 36 | Informational |

## 8. Accessibility & localization
- `thread300` and `stream2000` fixtures contain ≥ 40% Bangla text, so line-breaking and shaping costs are measured.
- One startup run uses `fontScale = 2.0` (adb `settings put system font_scale 2.0`) as an informational metric.

## 9. Performance — thresholds (fail the nightly when violated, from 02 §16.1)

| Metric | Low-end | Mid-range |
|---|---|---|
| Cold TTID (`Partial(Require)`), median | < 1,500 ms | < 800 ms |
| Warm TTID, median | < 700 ms | < 400 ms |
| `frameDurationCpuMs` P95, all scroll and stream tests | < 16.6 ms | < 16.6 ms |
| `frameOverrunMs` P99 | < 8 ms | < 4 ms |
| `stream.tokenToFrame` max (per sampled emission) | < 80 ms | < 50 ms |
| Baseline Profile benefit (cold, None vs Partial) | ≥ 15% improvement | ≥ 15% |

- **Regression gate** (`RegressionGate.kt`, run in CI after results are pulled): for each metric median, fail if it is **> 10% worse** than `baselines/<device>.json`.
- On a green run with improvement, the nightly updates the baseline file through a bot PR. It never auto-commits to main.

## 10. Security & abuse
- The `benchmark` build type and `src/benchmark` sources (fake backend, `skipAuth`, seeding) **must not exist in release**.
- `auditMergedManifest` and a unit test assert that the `prod/release` variant lacks `BenchmarkBackendInitializer`.
- The fake token is accepted only by the in-process MockWebServer.

## 11. Analytics
N/A. Analytics are disabled in the benchmark build type (consent forced to `Denied`).

## 12. Tests & acceptance checklist
- [ ] All five benchmarks run locally on an API 33 emulator (`-Pandroid.testInstrumentationRunnerArguments.androidx.benchmark.suppressErrors=EMULATOR` locally only) and on FTL in nightly.
- [ ] Baseline Profile generation produces non-empty `baseline-prof.txt` and `startup-prof.txt`. `StartupBenchmark` shows ≥ 15% cold-start gain with `Partial(Require)`.
- [ ] The trace sections listed in §4 are found in traces. A test fails if any section is missing.
- [ ] The regression gate fails a synthetic result 11% worse and passes one 9% worse.
- [ ] The release variant contains no benchmark classes (dexdump check in CI).
