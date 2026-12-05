package ai.tthoron.app.shell

import ai.tthoron.app.R
import ai.tthoron.core.designsystem.theme.KSpacing
import ai.tthoron.core.designsystem.theme.KTheme
import ai.tthoron.core.navigation.AccountRoute
import ai.tthoron.core.navigation.AppearanceRoute
import ai.tthoron.core.navigation.ThreadRoute
import ai.tthoron.feature.desk.DeskDrawerSheet
import ai.tthoron.feature.settings.settingsScreens
import ai.tthoron.feature.thread.threadScreen
import androidx.activity.compose.BackHandler
import androidx.compose.foundation.background
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.foundation.layout.imePadding
import androidx.compose.foundation.layout.navigationBarsPadding
import androidx.compose.foundation.layout.padding
import androidx.compose.material3.DrawerValue
import androidx.compose.material3.ModalNavigationDrawer
import androidx.compose.material3.Snackbar
import androidx.compose.material3.SnackbarHost
import androidx.compose.material3.SnackbarHostState
import androidx.compose.material3.rememberDrawerState
import androidx.compose.runtime.Composable
import androidx.compose.runtime.getValue
import androidx.compose.runtime.remember
import androidx.compose.runtime.rememberCoroutineScope
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.platform.LocalContext
import androidx.compose.ui.unit.dp
import androidx.navigation.NavController
import androidx.navigation.NavDestination.Companion.hasRoute
import androidx.navigation.compose.NavHost
import androidx.navigation.compose.currentBackStackEntryAsState
import androidx.navigation.compose.rememberNavController
import androidx.navigation.toRoute
import kotlinx.coroutines.launch

/**
 * Chat-first shell (04 §8): the thread is home, everything else hangs off the modal drawer.
 * No bottom navigation bar.
 */
@Composable
fun TthoronAppShell() {
    val nav = rememberNavController()
    val drawerState = rememberDrawerState(DrawerValue.Closed)
    val snackbar = remember { SnackbarHostState() }
    val scope = rememberCoroutineScope()
    val context = LocalContext.current
    val colors = KTheme.colors

    val entry by nav.currentBackStackEntryAsState()
    val onThread = entry?.destination?.hasRoute<ThreadRoute>() == true
    val selectedConversation = if (onThread) entry?.toRoute<ThreadRoute>()?.conversationId else null

    fun closeDrawerThen(action: () -> Unit) {
        scope.launch { drawerState.close() }
        action()
    }

    val comingSoon: () -> Unit = {
        scope.launch {
            drawerState.close()
            snackbar.currentSnackbarData?.dismiss()
            snackbar.showSnackbar(context.getString(R.string.coming_soon))
        }
    }

    BackHandler(enabled = drawerState.isOpen) { scope.launch { drawerState.close() } }

    ModalNavigationDrawer(
        drawerState = drawerState,
        gesturesEnabled = onThread || drawerState.isOpen,
        scrimColor = colors.scrim,
        drawerContent = {
            DeskDrawerSheet(
                selectedConversationId = selectedConversation,
                onNewChat = { closeDrawerThen { nav.navigateToThread(null) } },
                onOpenConversation = { id -> closeDrawerThen { nav.navigateToThread(id) } },
                onExplore = { comingSoon() },
                onOpenAccount = { closeDrawerThen { nav.navigate(AccountRoute) } },
                onConversationDeleted = { id -> if (id == selectedConversation) nav.navigateToThread(null) },
            )
        },
    ) {
        Box(Modifier.fillMaxSize().background(colors.background)) {
            NavHost(navController = nav, startDestination = ThreadRoute()) {
                threadScreen(
                    onOpenDrawer = { scope.launch { drawerState.open() } },
                    onNewChat = { nav.navigateToThread(null) },
                    onComingSoon = comingSoon,
                )
                settingsScreens(
                    onBack = { nav.popBackStack() },
                    onOpenAppearance = { nav.navigate(AppearanceRoute) },
                    onComingSoon = comingSoon,
                )
            }
            SnackbarHost(
                hostState = snackbar,
                modifier = Modifier
                    .align(Alignment.BottomCenter)
                    .navigationBarsPadding()
                    .imePadding()
                    .padding(bottom = 72.dp, start = KSpacing.gutter, end = KSpacing.gutter),
            ) { data ->
                Snackbar(data, containerColor = colors.inverse, contentColor = colors.onInverse)
            }
        }
    }
}

/** Opens a thread as the only screen on the stack (chat is home). */
private fun NavController.navigateToThread(conversationId: String?) {
    navigate(ThreadRoute(conversationId)) {
        popUpTo(graph.id) { inclusive = true }
        launchSingleTop = true
    }
}
