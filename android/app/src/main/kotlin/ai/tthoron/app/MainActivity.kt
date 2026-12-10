package ai.tthoron.app

import ai.tthoron.core.designsystem.icon.KIcons
import ai.tthoron.app.shell.TthoronAppShell
import ai.tthoron.core.designsystem.theme.KTheme
import ai.tthoron.core.designsystem.brand.TthoronSplash
import androidx.compose.animation.AnimatedVisibility
import androidx.compose.animation.EnterTransition
import androidx.compose.animation.core.tween
import androidx.compose.animation.fadeOut
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.runtime.LaunchedEffect
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.saveable.rememberSaveable
import androidx.compose.runtime.setValue
import androidx.compose.ui.Modifier
import kotlinx.coroutines.delay
import ai.tthoron.core.model.ThemeMode
import ai.tthoron.core.designsystem.component.KBlockerScreen
import ai.tthoron.core.model.AppStatus
import android.content.Intent
import android.content.pm.ApplicationInfo
import android.graphics.Color
import android.net.Uri
import androidx.compose.ui.res.stringResource
import android.os.Bundle
import androidx.activity.ComponentActivity
import androidx.activity.SystemBarStyle
import androidx.activity.enableEdgeToEdge
import androidx.activity.viewModels
import androidx.compose.foundation.isSystemInDarkTheme
import androidx.compose.runtime.DisposableEffect
import androidx.compose.runtime.getValue
import androidx.core.splashscreen.SplashScreen.Companion.installSplashScreen
import androidx.lifecycle.compose.collectAsStateWithLifecycle
import androidx.activity.compose.setContent
import dagger.hilt.android.AndroidEntryPoint

@AndroidEntryPoint
class MainActivity : ComponentActivity() {

    private val viewModel: MainViewModel by viewModels()

    override fun onCreate(savedInstanceState: Bundle?) {
        // The system splash is just the night background; TthoronSplash takes over on the first frame.
        installSplashScreen()
        super.onCreate(savedInstanceState)
        enableEdgeToEdge()
        applyDebugStatus()

        setContent {
            val mode by viewModel.themeMode.collectAsStateWithLifecycle()
            val session by viewModel.session.collectAsStateWithLifecycle()
            val systemDark = isSystemInDarkTheme()
            val dark = when (mode) {
                ThemeMode.Light -> false
                ThemeMode.Dark -> true
                ThemeMode.System, null -> systemDark
            }

            // Splash: once per launch (not on rotation), for at least one load-bar sweep and until
            // the theme and session are known.
            var splash by rememberSaveable { mutableStateOf(savedInstanceState == null) }
            val ready = mode != null && session != null
            LaunchedEffect(ready) {
                if (splash && ready) {
                    delay(SPLASH_MIN_MS)
                    splash = false
                }
            }
            val barsDark = dark || splash

            // Keep status/navigation bar icons readable when the in-app theme differs from the system one.
            DisposableEffect(barsDark) {
                enableEdgeToEdge(
                    statusBarStyle = SystemBarStyle.auto(Color.TRANSPARENT, Color.TRANSPARENT) { barsDark },
                    navigationBarStyle = SystemBarStyle.auto(Color.TRANSPARENT, Color.TRANSPARENT) { barsDark },
                )
                onDispose {}
            }

            val status by viewModel.status.collectAsStateWithLifecycle()
            val retrying by viewModel.retrying.collectAsStateWithLifecycle()
            KTheme(darkTheme = dark) {
                Box(Modifier.fillMaxSize()) {
                    if (ready) when (status) {
                        AppStatus.Ok -> session?.let { TthoronAppShell(it) }
                        AppStatus.UpdateRequired -> KBlockerScreen(
                            icon = KIcons.Update,
                            title = stringResource(R.string.update_title),
                            body = stringResource(R.string.update_body),
                            actionLabel = stringResource(R.string.update_action),
                            onAction = ::openStoreListing,
                        )
                        AppStatus.Maintenance -> KBlockerScreen(
                            icon = KIcons.Maintenance,
                            title = stringResource(R.string.maintenance_title),
                            body = stringResource(R.string.maintenance_body),
                            actionLabel = stringResource(R.string.maintenance_action),
                            onAction = viewModel::retry,
                            loading = retrying,
                        )
                    }
                    AnimatedVisibility(splash, enter = EnterTransition.None, exit = fadeOut(tween(300))) {
                        TthoronSplash()
                    }
                }
            }
        }
    }

    override fun onNewIntent(intent: Intent) {
        super.onNewIntent(intent)
        setIntent(intent)
        applyDebugStatus()
    }

    /**
     * Debug builds only: force-stop the app, then
     * `adb shell am start -n <pkg>/ai.tthoron.app.MainActivity --es debug_app_status Maintenance`
     * previews the blocker screens without remote config.
     */
    private fun applyDebugStatus() {
        if (applicationInfo.flags and ApplicationInfo.FLAG_DEBUGGABLE == 0) return
        val value = intent?.getStringExtra("debug_app_status") ?: return
        AppStatus.entries.firstOrNull { it.name.equals(value, ignoreCase = true) }?.let(viewModel::debugOverride)
    }

    private companion object {
        /** The wordmark has risen in by 1.3 s; then hold the full lockup a moment. */
        const val SPLASH_MIN_MS = 2200L
    }

    private fun openStoreListing() {
        val market = Intent(Intent.ACTION_VIEW, Uri.parse("market://details?id=$packageName"))
        runCatching { startActivity(market) }.onFailure {
            startActivity(Intent(Intent.ACTION_VIEW, Uri.parse("https://play.google.com/store/apps/details?id=$packageName")))
        }
    }
}
