# :core:common — Implementation Spec
> Folder: `android/core/common/` · Parent: 02 §12.2 · Screens: — · Backlog: APP-001 · Status: Draft v0.1

## 1. Purpose & scope
- **Owns:** dependency-free primitives that every module may use:
  - dispatcher qualifiers
  - `Clock`
  - `UuidV7`
  - the `AppLog` facade
  - backoff and retry math
  - small Flow operators
- **Does NOT own:**
  - `Outcome`. It lives in `:core:model` because it references `AppError`. Placing it here would create a `common → model` cycle; see `:core:model` SPEC §3.
  - Android implementations: Hilt dispatcher bindings live in `:core:data`, and Timber/Crashlytics trees live in `:app`.
- Pure Kotlin/JVM. Dependencies: `kotlinx-coroutines-core`, `kotlinx-datetime`, `javax.inject`.

## 2. Package & file layout
```
ai.tthoron.core.common/
  Dispatchers.kt     AppDispatchers enum + @Dispatcher qualifier
  Clock.kt           Clock interface + SystemClock
  UuidV7.kt          RFC 9562 UUIDv7 generator
  AppLog.kt          logging facade (no-op default), LogTree interface
  Backoff.kt         ExponentialBackoff, retryWithBackoff()
  FlowExt.kt         throttleFirst, sampleFrames, retryWhenOnline
  Text.kt            graphemeSafeTake(), estimateTokens(chars) helper
```

## 3. Public API (android/SPEC §5 names verbatim)
```kotlin
enum class AppDispatchers { IO, Default }
@Qualifier @Retention(AnnotationRetention.BINARY) annotation class Dispatcher(val value: AppDispatchers)

interface Clock { fun now(): Instant }
object SystemClock : Clock { override fun now(): Instant = kotlinx.datetime.Clock.System.now() }

object UuidV7 { fun new(): String }   // 48-bit unix ms | ver 7 | 12-bit rand_a | var 10 | 62-bit rand_b, SecureRandom, lowercase hex 8-4-4-4-12

object AppLog {
    fun install(tree: LogTree); fun d(tag: String, msg: () -> String); fun w(tag: String, msg: () -> String, t: Throwable? = null)
    fun e(tag: String, msg: () -> String, t: Throwable? = null)
}
interface LogTree { fun log(priority: Int, tag: String, message: String, t: Throwable?) }

data class ExponentialBackoff(val initial: Duration = 500.milliseconds, val max: Duration = 8.seconds, val factor: Double = 2.0,
                              val jitter: Double = 0.2, val maxAttempts: Int = 6) { fun delayFor(attempt: Int, random: Random = Random.Default): Duration }
suspend fun <T> retryWithBackoff(policy: ExponentialBackoff, shouldRetry: (Throwable) -> Boolean, wake: Flow<Unit>? = null, block: suspend (attempt: Int) -> T): T

fun <T> Flow<T>.throttleFirst(window: Duration): Flow<T>   // debounce taps (regenerate, weave, image generate)
fun <T> Flow<T>.sampleFrames(frame: Duration = 33.milliseconds): Flow<T> // conflate() + sample(); streaming UI slice (02 §14 step 3)
fun estimateTokens(chars: Int): Int = ceil(chars / 3.2 * 1.15).toInt()   // matches backend hold estimate (01 §4.5)
fun String.graphemeSafeTake(n: Int): String   // never cuts a Bangla conjunct / surrogate pair (previews, titles)
```

- `retryWithBackoff` waits `delayFor(attempt)`. If `wake` emits during the wait (e.g., connectivity regained), it retries **immediately**, as 02 §14 step 5 requires.
- `delayFor` returns `min(max, initial × factor^attempt) ± jitter`. With the defaults, the sequence is 0.5, 1, 2, 4, 8, 8 s across the 6 attempts.

## 4. State model
N/A (stateless utilities).

## 5. UI composition
N/A.

## 6. Interactions & states
N/A.

## 7. Data & dependencies
- Used by all modules.
- Hilt bindings: `@Provides @Dispatcher(IO) = Dispatchers.IO` and `@Dispatcher(Default) = Dispatchers.Default` in `:core:data` `DispatchersModule`. `Clock` is bound to `SystemClock`.
- Tests replace these through `:core:testing` (`TestDispatchersModule`, `TestClock`).

## 8. Accessibility & localization
`graphemeSafeTake` uses `java.text.BreakIterator.getCharacterInstance()` so Bangla clusters stay intact in truncated previews.

## 9. Performance
- `AppLog` takes **lambda messages**, so release builds pay nothing (no-op tree). R8 `-assumenosideeffects` strips `AppLog.d` (see build-logic).
- `UuidV7.new()` allocates one 16-byte array. It must be safe to call on the main thread (< 5 µs).

## 10. Security & abuse
- `UuidV7` uses `SecureRandom` because the values serve as idempotency keys and install IDs. They must be unguessable (APP-SEC-17 hygiene).
- `AppLog` must never receive prompts, outputs, tokens, phone numbers, or emails. The lint rule `LogUsage` (build-logic) bans `android.util.Log`, so everything goes through this facade, which is scrubbed in `:app`'s trees (APP-SEC-18).

## 11. Analytics
N/A.

## 12. Tests & acceptance checklist
- [ ] `UuidV7Test`: version nibble = 7, variant = `10`. 10k IDs in a tight loop are strictly non-decreasing by time prefix. 1M IDs are unique.
- [ ] `ExponentialBackoffTest`: sequence 0.5→1→2→4→8→8 s (jitter 0), jitter bounds respected, `maxAttempts` enforced.
- [ ] `RetryWithBackoffTest` (virtual time): a `wake` emission short-circuits the delay. A non-retryable exception propagates immediately.
- [ ] `ThrottleFirstTest` / `SampleFramesTest`: emissions per window ≤ 1. The last value is never lost for `sampleFrames` after completion.
- [ ] `EstimateTokensTest`: matches the backend formula for 0, 1, 320, and 100k chars.
- [ ] `GraphemeSafeTakeTest`: Bangla conjuncts (e.g., "ক্ষ") and emoji are never split.
- [ ] Module builds with `tthoron.jvm.library`. No Android imports (enforced by plugin).
