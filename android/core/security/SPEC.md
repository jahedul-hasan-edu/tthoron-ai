# :core:security — Implementation Spec

> Folder: `android/core/security/` · Parent: 02 §17 (APP-SEC-02, 04, 07, 08, 10, 13, 15), 01 §4.1, §10 · Backlog: APP-102, APP-116 · Status: Draft v0.1

## 1. Purpose & scope

**Owns:**
- The Keystore master key and Tink AEAD (`TokenCipher`).
- The `TokenStore` **interface**. It is declared here so `:core:network` can use it without depending on `:core:datastore`, which implements it.
- Play Integrity (`IntegrityTokenProvider`) and the request-hash helper.
- The App Lock **controller** (non-UI) and `authenticate()` (system `BiometricPrompt`). The lock-screen composables (`BiometricGate`, `LockScreen`) live in **`:app`**. This module therefore has **no Compose/designsystem dependency**, so `:core:network → :core:security` stays UI-free.
- `RecentsPrivacy` (app-wide hide-in-recents).
- `GoogleCredentialLauncher` (Credential Manager → Google ID token) and the sensitive clipboard helper.

**Does NOT own:**
- `SecureScreen {}` (FLAG_SECURE) and `Modifier.obscuredTouchGuard()`. They involve no crypto, so they live in **`:core:ui`**, where every feature can use them without depending on this module.
- Persistence of tokens (`:core:datastore`).
- Network calls (`:core:network`/`:core:data`).
- Root or emulator heuristics. **Only the server-side integrity verdict counts** (APP-SEC-15). There is no local root detection.

**Dependencies:** `:core:common`, `:core:model` (`IntegrityAction`), Tink (`tink-android`), `androidx.biometric`, `androidx.credentials` + `googleid`, Play Integrity, `androidx.lifecycle-process`.

## 2. Package & file layout

```
ai.tthoron.core.security/
  crypto/     MasterKey.kt (Keystore alias, StrongBox fallback), TinkCipher.kt (TokenCipher impl), KeysetLocation.kt
  token/      TokenStore.kt (interface only)
  integrity/  PlayIntegrityTokenProvider.kt, IntegrityHash.kt, IntegrityThrottle.kt
  lock/       AppLockController.kt, LockPolicy.kt, BiometricAuthenticator.kt (BiometricPrompt / KeyguardManager fallback)
  screen/     RecentsPrivacy.kt
  credential/ GoogleCredentialLauncher.kt
  clipboard/  SensitiveClipboard.kt
  di/         SecurityModule.kt
```

## 3. Public API

```kotlin
// canonical (android/README §5)
interface TokenCipher { fun encrypt(plain: ByteArray, aad: ByteArray): ByteArray; fun decrypt(cipher: ByteArray, aad: ByteArray): ByteArray }
interface IntegrityTokenProvider { suspend fun token(action: IntegrityAction, requestHash: String): String? }
interface TokenStore { suspend fun refreshToken(): String?; suspend fun save(refresh: String); suspend fun clear() }   // declared here; impl :core:datastore

// additions
object IntegrityHash { fun of(action: IntegrityAction, installId: String, vararg fields: String): String } // = backend RequestHash; base64url(SHA-256)
interface IntegrityWarmUp { suspend fun warmUp() }                 // called by :app after first frame
class AppLockController : DefaultLifecycleObserver {
    val locked: StateFlow<Boolean>
    fun configure(policy: LockPolicy)                               // from UserSettings: Off | Immediately | After(1|5|15 min)
    fun onUnlocked(); fun lockNow()
    suspend fun authenticate(activity: FragmentActivity, reason: AuthReason): Boolean   // system BiometricPrompt; used by :app LockScreen and :feature:settings
}
// BiometricGate / LockScreen composables → :app (android/app SPEC, "App lock")
// SecureScreen {} and Modifier.obscuredTouchGuard() → :core:ui (see core/ui SPEC)
object RecentsPrivacy { fun apply(activity: Activity, hide: Boolean) }   // setRecentsScreenshotEnabled (33+) / FLAG_SECURE fallback
class GoogleCredentialLauncher @Inject constructor(...) { suspend fun getIdToken(activity: Activity, nonce: String?): Outcome<String> }
object SensitiveClipboard { fun copy(context: Context, label: String, text: String) }
fun Context.findActivity(): Activity
```

## 4. State model

| Component | State |
|-----------|-------|
| `AppLockController` | `locked: StateFlow<Boolean>`, `lastBackgroundAt: Instant?`, `policy: LockPolicy`. Starts locked on cold start if the policy is ≠ Off. |
| `PlayIntegrityTokenProvider` | `provider: StandardIntegrityTokenProvider?` (prepared), `preparing: Mutex`, `lastByAction: Map<IntegrityAction, Instant>` |
| `MasterKey` | Alias `tt_master_aead_v1`, Keystore AES-256-GCM. `strongBox` flag recorded for diagnostics. |

## 5. UI composition

N/A. This module has no UI. The `LockScreen` and `BiometricGate` composables are specified in `android/app/SPEC.md` (App lock). Per-screen `FLAG_SECURE` and tapjacking guards live in `:core:ui` (`SecureScreen` / `obscuredTouchGuard`).

## 6. Interactions & states

### 6.1 Keys and Tink (APP-SEC-02)
1. On first use, create the Keystore key `tt_master_aead_v1`:
   - `KeyGenParameterSpec(PURPOSE_ENCRYPT|DECRYPT)`, `BLOCK_MODE_GCM`, `ENCRYPTION_PADDING_NONE`, 256-bit.
   - `setIsStrongBoxBacked(true)` on API 28+. On `StrongBoxUnavailableException`, retry without StrongBox.
   - No user authentication is required (the refresh token is needed in the background for WorkManager).
2. Tink: `AndroidKeysetManager.Builder().withSharedPref(ctx, "tt_keyset", "tt_keyset_prefs").withKeyTemplate(KeyTemplates.get("AES256_GCM")).withMasterKeyUri("android-keystore://tt_master_aead_v1").build()` → `Aead`.
3. `TinkCipher.encrypt(plain, aad)` uses `aad = "tt:refresh:v1" + installId`, which binds the ciphertext to the purpose and install.
4. **Keyset loss** (backup restore or Keystore invalidation) → `GeneralSecurityException`. Wipe the keyset prefs and **sign the user out cleanly** (no crash).
5. `tt_keyset_prefs` and the Keystore are **excluded from backup** (APP-SEC-06; the rules live in `:app`).

### 6.2 Play Integrity (APP-SEC-04)
- **Warm-up:** `IntegrityWarmUp.warmUp()` runs after the first frame. It calls `IntegrityManagerFactory.createStandard(ctx).prepareIntegrityToken(PrepareIntegrityTokenRequest.builder().setCloudProjectNumber(BuildConfig.GCP_PROJECT_NUMBER).build())`.
- **`token(action, hash)`:**
  1. Ensure the provider is prepared (once per process, under a `Mutex`).
  2. `provider.request(StandardIntegrityTokenRequest.builder().setRequestHash(hash).build())` with a **3 s timeout**.
  3. On `INTEGRITY_TOKEN_PROVIDER_INVALID`, re-prepare **once** and retry.
  4. Any other error, timeout, or missing Play services returns **`null`**. The server then decides (typically the `limited` risk tier). Never throw.
- **Actions** (`IntegrityAction` from `:core:model`): SignIn, OtpSend, FreeCredit, PaymentIntent, SessionRefresh. They serialize to the backend strings `sign_in`, `otp_send`, `free_credit`, `payment_intent`, `refresh` (the `wire` property on the enum).
- **Quota-aware throttle:**
  - Never per message.
  - SessionRefresh at most once per 24 h (enforced by `:core:network`).
  - Other actions at most once per 30 s each. A throttled call returns `null`. PaymentIntent is exempt (each intent gets a fresh token).
- **`IntegrityHash.of`** must be **identical to the backend `RequestHash`** (backend/internal/platform/integrity SPEC §3): `base64url(SHA-256(action.wire + "\n" + installId + "\n" + canonical_payload))`. The canonical payload depends on the action:

  | Action | Canonical payload |
  |--------|-------------------|
  | `sign_in` | provider + `\n` + sha256hex(destination, or the Google ID-token `jti`) |
  | `otp_send` | channel + `\n` + E.164 or lowercase email |
  | `refresh` | session ID |
  | `free_credit` | workspace ID + `\n` + `YYYY-MM-DD` (Asia/Dhaka) |
  | `payment_intent` | purpose + `\n` + ref_id + `\n` + gateway + `\n` + Idempotency-Key |

### 6.3 App Lock (APP-SEC-08)
- `ProcessLifecycleOwner` `onStop` records `lastBackgroundAt`. `onStart` locks if `now - lastBackgroundAt ≥ policy.timeout`. `Immediately` locks on every start.
- **`BiometricPrompt` authenticators:**
  - API 30+: `BIOMETRIC_STRONG or DEVICE_CREDENTIAL`.
  - API 28–29: `BIOMETRIC_WEAK or DEVICE_CREDENTIAL` (STRONG + credential is unsupported there).
  - API 26–27: `KeyguardManager.createConfirmDeviceCredentialIntent` fallback.
- **Requirement:** `MainActivity` extends `AppCompatActivity`. That is a `FragmentActivity`, so `BiometricPrompt` works, and it also provides the per-app locale backport.
- Enabling App Lock requires one successful authentication first. Disabling it requires authentication too.
- While locked, notifications still post (content is IDs-only text anyway), and deep links are queued until unlocked.

### 6.4 Google sign-in credential
- `GetGoogleIdOption.Builder().setServerClientId(BuildConfig.GOOGLE_SERVER_CLIENT_ID).setFilterByAuthorizedAccounts(false).setAutoSelectEnabled(true).setNonce(nonce)` → `CredentialManager.getCredential(activity, request)` → `GoogleIdTokenCredential.createFrom(cred.data).idToken`.
- Cancellation returns `Outcome.Err(AppError.Unknown("google.cancelled"))`, which the UI treats silently. "No credential" falls back to the sign-in UI.
- **Note for the backend:** the token's `aud` is the **server (web) client ID** passed here. Backend config `GOOGLE_OAUTH_CLIENT_IDS` must include it.

### 6.5 Clipboard (APP-SEC-13)
`SensitiveClipboard.copy`:
- Builds a `ClipData` and sets `ClipDescription.EXTRA_IS_SENSITIVE = true` (API 33+; the extra key string is used on lower APIs, harmless).
- Shows no clipboard preview toast of its own.
- Used for BYOK keys and invite tokens.

## 7. Data & dependencies

- Consumed by:
  - `:core:datastore` (`TokenCipher` → `TokenStore` impl).
  - `:core:network` (`TokenStore`, `IntegrityTokenProvider`).
  - `:core:data` (integrity on SignIn, OtpSend, FreeCredit, PaymentIntent, SessionRefresh).
  - `:feature:auth` (`GoogleCredentialLauncher`).
  - `:feature:settings` (`AppLockController.authenticate` to enable or disable the lock, `configure`).
  - `:app` (`AppLockController` behind its own `BiometricGate`/`LockScreen`, and `RecentsPrivacy`).
- BuildConfig fields: `GCP_PROJECT_NUMBER`, `GOOGLE_SERVER_CLIENT_ID`, defined per flavor in `build-logic`.

## 8. Accessibility & localization

- `BiometricPrompt` title and subtitle come from string resources (en/bn).
- The lock screen's FLAG_SECURE doesn't affect TalkBack. It blocks screenshots and recordings but not accessibility services.

## 9. Performance

- The master key is created lazily on the first `TokenCipher` use, never on the main thread (`Dispatchers.IO`). The Tink keyset load takes about 10–30 ms once and is then cached.
- Integrity warm-up happens after the first frame, so it adds nothing to TTID. The token request is ≤ 3 s with a timeout and runs in parallel with UI progress.
- `AppLockController.locked` changes only on lifecycle events, never per frame.

## 10. Security & abuse

- Covers APP-SEC-02, 04, 07, 08, 10, 13, 15.
- No local root or emulator checks, no attestation logic, and no hidden kill switches. Trust decisions are **server-side** from the integrity verdict.
- Never log tokens, integrity tokens, hashes, or Google ID tokens. The `:core:analytics` scrubber also catches JWT-shaped strings as a backstop.
- `findActivity()` is used to get the window for `LockWindowFlags` and `RecentsPrivacy`. If no activity is found (previews), it is a no-op.

## 11. Analytics

None directly. `:core:data` emits `sign_in_fail{method, code}`, including `integrity` codes.

## 12. Tests & acceptance checklist

- [ ] `TinkCipher` round-trips. Tampered ciphertext or a wrong AAD throws. A wiped keyset leads to a clean sign-out path (unit + instrumented).
- [ ] The master key is StrongBox-backed on a StrongBox device and falls back gracefully elsewhere (instrumented on two devices).
- [ ] `IntegrityHash.of` matches the backend `RequestHash` golden vectors for all 5 actions (shared fixture `api/components/examples/integrity_hash.json`).
- [ ] Integrity: unavailable Play services → `null` without throwing. Provider-invalid triggers one re-prepare. The throttle returns `null` within 30 s for the same action, except PaymentIntent.
- [ ] App Lock: `After(5 min)` stays unlocked after 4 min in background and locks after 6 min. `Immediately` locks on every start.
- [ ] The lock screen sets FLAG_SECURE while locked and clears it on unlock.
- [ ] `SensitiveClipboard` sets `EXTRA_IS_SENSITIVE` on API 33+.
- [ ] Google credential: success, cancel, and no-credential paths map to the defined `Outcome`s (fake CredentialManager).
