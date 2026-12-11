# Android (Kotlin + Jetpack Compose)

## Setup

Install Android Studio with Android SDK 36. It bundles JDK 17+ and Gradle.

## Configure

Nothing to configure. The app runs on built-in fake data and doesn't call the backend yet.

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
