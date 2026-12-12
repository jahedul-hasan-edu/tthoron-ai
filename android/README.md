# Android (Kotlin + Jetpack Compose)

## Setup

Install Android Studio with Android SDK 36. It bundles JDK 17+ and Gradle.

## Configure

Nothing to configure. The app runs on built-in fake data and doesn't call the backend yet.

## Configure

`android/.env` (gitignored) is this app's own env file, separate from `backend/.env` and `web/.env`.
It holds one variable, `APP_CONFIG`: a JSON object with a `debug` and a `release` section. Each value
becomes a `BuildConfig` field (`APP_ENV`, `API_BASE_URL`, `WEB_URL`); empty values use the defaults.

```powershell
Copy-Item .env.example .env
```

`10.0.2.2` is your PC as seen from the emulator; on a phone use your PC's LAN IP. Values ship inside
the APK, so never put secrets here. Re-sync Gradle after editing. CI can pass `APP_CONFIG` as an
environment variable instead (it wins over the file).

## Run

**Android Studio:**
1. Choose **File → Open** and open this `android/` folder.
2. Pick an emulator or a phone (API 26+).
3. Run the **app** configuration.

**Command line:**

```powershell
$env:JAVA_HOME = "C:\Program Files\Android\Android Studio\jbr"
.\gradlew.bat :app:assembleDebug
adb install -r app\build\outputs\apk\debug\app-debug.apk
```

Tests: `.\gradlew.bat testDebugUnitTest`
