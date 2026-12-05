package ai.tthoron.app

import ai.tthoron.app.shell.TthoronAppShell
import ai.tthoron.core.designsystem.theme.KTheme
import ai.tthoron.core.model.ThemeMode
import ai.tthoron.core.designsystem.component.KBlockerScreen
import ai.tthoron.core.model.AppStatus
import android.content.Intent
import android.content.pm.ApplicationInfo
import android.graphics.Color
import android.net.Uri
import androidx.compose.material.icons.Icons
import androidx.compose.material.icons.rounded.Construction
import androidx.compose.material.icons.rounded.SystemUpdate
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
        val splash = installSplashScreen()
        super.onCreate(savedInstanceState)
        splash.setKeepOnScreenCondition { viewModel.themeMode.value == null || viewModel.session.value == null }
        enableEdgeToEdge()
        applyDebugStatus()

        setContent {
            val mode by viewModel.themeMode.collectAsStateWithLifecycle()
            val systemDark = isSystemInDarkTheme()
            val dark = when (mode) {
                ThemeMode.Light -> false
                ThemeMode.Dark -> true
                ThemeMode.System, null -> systemDark
            }

            // Keep status/navigation bar icons readable when the in-app theme differs from the system one.
            DisposableEffect(dark) {
                enableEdgeToEdge(
                    statusBarStyle = SystemBarStyle.auto(Color.TRANSPARENT, Color.TRANSPARENT) { dark },
                    navigationBarStyle = SystemBarStyle.auto(Color.TRANSPARENT, Color.TRANSPARENT) { dark },
                )
                onDispose {}
            }

            val session by viewModel.session.collectAsStateWithLifecycle()
            val status by viewModel.status.collectAsStateWithLifecycle()
            val retrying by viewModel.retrying.collectAsStateWithLifecycle()
            KTheme(darkTheme = dark) {
                when (status) {
                    AppStatus.Ok -> session?.let { TthoronAppShell(it) }
                    AppStatus.UpdateRequired -> KBlockerScreen(
                        icon = Icons.Rounded.SystemUpdate,
                        title = stringResource(R.string.update_title),
                        body = stringResource(R.string.update_body),
                        actionLabel = stringResource(R.string.update_action),
                        onAction = ::openStoreListing,
                    )
                    AppStatus.Maintenance -> KBlockerScreen(
                        icon = Icons.Rounded.Construction,
                        title = stringResource(R.string.maintenance_title),
                        body = stringResource(R.string.maintenance_body),
                        actionLabel = stringResource(R.string.maintenance_action),
                        onAction = viewModel::retry,
                        loading = retrying,
                    )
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

    private fun openStoreListing() {
        val market = Intent(Intent.ACTION_VIEW, Uri.parse("market://details?id=$packageName"))
        runCatching { startActivity(market) }.onFailure {
            startActivity(Intent(Intent.ACTION_VIEW, Uri.parse("https://play.google.com/store/apps/details?id=$packageName")))
        }
    }
}
