# :core:datastore — Implementation Spec
> Folder: `android/core/datastore/` · Parent: 02 §15, §17 · Screens: — · Backlog: APP-006, APP-115, APP-117 · Status: Draft v0.1

## 1. Purpose & scope
- **Owns:**
  - Proto DataStore files for user settings, device identity, and consent.
  - The `TokenStore` implementation: the refresh token encrypted through `TokenCipher` (android/SPEC §5).
  - The backup-exclusion list for these files.
- **Does NOT own:**
  - The access token (in memory only, `AccessTokenHolder` in `:core:network`).
  - Tink keysets and Keystore keys (`:core:security`).
  - Cached server data (Room).

## 2. Package & file layout
```
android/core/datastore/
  src/main/proto/        user_settings.proto, device.proto, consent.proto, secure_tokens.proto
  ai.tthoron.core.datastore/
    serializer/          UserSettingsSerializer, DeviceSerializer, ConsentSerializer, SecureTokensSerializer (Serializer<T>, defaultValue)
    SettingsDataSource.kt     Flow<UserSettings> + update(transform)  (maps proto ↔ :core:model UserSettings)
    DeviceDataSource.kt       installId(): String (create-once), pushToken state
    ConsentDataSource.kt      analytics consent state + policy version
    EncryptedTokenStore.kt    TokenStore impl
    di/DataStoreModule.kt     Hilt singletons; files under filesDir/datastore/*.pb
```
Build: `com.google.protobuf` Gradle plugin with `javalite` codegen (`protobuf-kotlin-lite`), applied via `tthoron.android.library` plus a local `protobuf { }` block.

## 3. Public API
```kotlin
class SettingsDataSource @Inject constructor(...) { val settings: Flow<UserSettings>; suspend fun update(transform: (UserSettings) -> UserSettings) }
class DeviceDataSource @Inject constructor(...) { suspend fun installId(): String /* UuidV7, generated once */; suspend fun setPushToken(t: String); val pushTokenSynced: Flow<Boolean>; suspend fun markPushSynced() }
class ConsentDataSource @Inject constructor(...) { val analytics: Flow<ConsentState>; suspend fun set(state: ConsentState, policyVersion: Int) }
enum class ConsentState { Unknown, Granted, Denied }
class EncryptedTokenStore @Inject constructor(cipher: TokenCipher, device: DeviceDataSource, ...) : TokenStore   // android/SPEC §5
```
- `SettingsRepository` (`:core:data`) wraps `SettingsDataSource`.
- `X-Device-Id` is read from `DeviceDataSource.installId()` by `:core:network` through `:core:data` wiring.

## 4. State model (proto schemas)
```proto
syntax = "proto3";
option java_package = "ai.tthoron.core.datastore.proto";
option java_multiple_files = true;

enum ThemeModeProto { THEME_SYSTEM = 0; THEME_LIGHT = 1; THEME_DARK = 2; }
enum LanguageProto  { LANG_SYSTEM = 0; LANG_EN = 1; LANG_BN = 2; }
enum DataSaverProto { SAVER_AUTO = 0; SAVER_ON = 1; SAVER_OFF = 2; }

message UserSettingsProto {            // file: user_settings.pb   (backed up: yes)
  ThemeModeProto theme = 1;  LanguageProto language = 2;  bool reduce_motion = 3;  DataSaverProto data_saver = 4;
  bool haptics_off = 5;      // inverted so proto default (false) = haptics ON
  bool hide_in_recents = 6;  bool app_lock_enabled = 7;  int32 app_lock_timeout_sec = 8;  // → AppLockPref(enabled, LockTimeout by seconds; unknown → OneMin)
  bool confirm_expensive_off = 9;  repeated string dismissed_cost_confirms = 10;
  bool bangla_digits = 11;  bool onboarding_done = 12;  string last_model_id = 13;
  float text_scale = 14;                 // 0 → 1.0
  string last_mode = 15;                 // Mode name; empty → null
  repeated string recent_searches = 16;  // ≤ 10, newest first
  LensLayoutProto lens_layout = 17;      // CAROUSEL = 0, LIST = 1
}
enum LensLayoutProto { LENS_CAROUSEL = 0; LENS_LIST = 1; }
// UserSettings.analyticsConsent is mapped from ConsentProto (Unknown → null), not stored here.
message DeviceProto {                  // file: device.pb   (backed up: NO — identity must not move devices)
  string install_id = 1;  int64 created_at_ms = 2;  string push_token = 3;  bool push_token_synced = 4;
}
enum ConsentStateProto { CONSENT_UNKNOWN = 0; CONSENT_GRANTED = 1; CONSENT_DENIED = 2; }
message ConsentProto {                 // file: consent.pb   (backed up: yes)
  ConsentStateProto analytics = 1;  int64 decided_at_ms = 2;  int32 policy_version = 3;
}
message SecureTokensProto {            // file: secure_tokens.pb   (backed up: NO)
  bytes refresh_ciphertext = 1;  int32 keyset_version = 2;  int64 saved_at_ms = 3;
}
```
- Defaults are chosen so that a fresh install equals `UserSettings()` defaults in `:core:model`, which is why the inverted booleans exist.
- Proto fields are **append-only**. A field number is never reused, and removed fields are marked `reserved`.

### 4.1 `EncryptedTokenStore` behavior
```
save(refresh):  aad = "refresh|" + installId;  ct = cipher.encrypt(refresh.utf8, aad.utf8);  updateData { refresh_ciphertext = ct; saved_at = now }
refreshToken(): read ct; if empty → null; try cipher.decrypt(ct, aad) → String
                on GeneralSecurityException (key invalidated, restored backup, lock-screen removed) → clear(); return null  → user re-auths
clear():        updateData { clear() }   // and is a WipeHook
```
- Writes are atomic (DataStore). Concurrent `save` calls during refresh rotation are serialized by `AccessTokenHolder`'s Mutex upstream.

## 5. UI composition
N/A.

## 6. Interactions & states
- **First launch:** `installId()` creates a UUIDv7 exactly once, under DataStore's atomic `updateData`.
- **Corruption:** every DataStore uses a `ReplaceFileCorruptionHandler`. Settings and consent reset to defaults. Device data regenerates the install ID (treated like a new device server-side). Tokens are cleared, which forces sign-in.

## 7. Data & dependencies
- Dependencies: `androidx.datastore:datastore` (proto), `protobuf-kotlin-lite`, `:core:security` (`TokenCipher`), `:core:model`, `:core:common`.
- Consumers: `:core:data` (repositories) and `:core:network` (install ID via the data wiring).

## 8. Accessibility & localization
- `language` drives the per-app locale: `:app` applies it with `AppCompatDelegate.setApplicationLocales`.
- `reduce_motion` and `haptics_off` feed `KTheme`/`KMotion` and `KHaptics` (02 §3.7).

## 9. Performance
- One DataStore instance per file, as a process-wide singleton. Never create one per call.
- The first read is off the main thread. `:app` pre-warms `settings` during startup (App Startup initializer), so the theme is known before the first frame (no flash of the wrong theme).
- Serializers use the lite runtime. Each file is < 2 KB.

## 10. Security & abuse
- **APP-SEC-02:** the refresh token is stored **only** as Tink AEAD ciphertext, with AAD bound to the install ID. It is never logged.
- **APP-SEC-06:** `device.pb` and `secure_tokens.pb` are **excluded** from `cloud-backup` and `device-transfer`. The rules live in `:app` `res/xml/data_extraction_rules.xml` and `backup_rules.xml`, and the paths are owned here:
  `<exclude domain="file" path="datastore/device.pb"/>`, `<exclude domain="file" path="datastore/secure_tokens.pb"/>`.
  `user_settings.pb` and `consent.pb` may be backed up.
- `DataStoreWipeHook : WipeHook` resets `secure_tokens` and `device.push_token`, and resets settings to defaults. The install ID is **kept**, so device caps stay meaningful server-side. Consent is kept.

## 11. Analytics
The consent state gates `:core:analytics`. With `Unknown` or `Denied`, nothing is sent (02 §21).

## 12. Tests & acceptance checklist
- [ ] Serializer round-trip tests for all 4 protos. Defaults map to `UserSettings()` exactly.
- [ ] `installId()` called concurrently from 20 coroutines returns a single value that persists across process restart (Robolectric).
- [ ] `EncryptedTokenStore` round-trip uses a fake `TokenCipher`. A decrypt failure clears the store and returns null. AAD mismatch (different install ID) fails.
- [ ] Corruption handler: a garbage file resets to defaults without crashing.
- [ ] Backup rules test (lint or unit): the two excluded paths are present in both XML files.
- [ ] Wipe hook: tokens and push token are cleared, and the install ID is preserved.
