package ai.tthoron.app.shell

import ai.tthoron.app.R
import ai.tthoron.core.designsystem.theme.KSpacing
import ai.tthoron.core.designsystem.theme.KTheme
import ai.tthoron.app.SessionState
import ai.tthoron.core.navigation.AccountRoute
import ai.tthoron.core.navigation.AppearanceRoute
import ai.tthoron.core.navigation.OnboardingRoute
import ai.tthoron.core.navigation.OtpRoute
import ai.tthoron.core.navigation.PhoneSignInRoute
import ai.tthoron.core.navigation.PlansRoute
import ai.tthoron.core.navigation.SignInRoute
import ai.tthoron.core.navigation.ThreadRoute
import ai.tthoron.core.navigation.UsageRoute
import ai.tthoron.core.navigation.WalletRoute
import ai.tthoron.feature.auth.authScreens
import ai.tthoron.core.navigation.AgentsRoute
import ai.tthoron.core.navigation.DocsRoute
import ai.tthoron.core.navigation.ImagesRoute
import ai.tthoron.core.navigation.LensRoute
import ai.tthoron.core.navigation.LibraryRoute
import ai.tthoron.core.navigation.WorkspaceRoute
import ai.tthoron.core.navigation.WorkspacesRoute
import ai.tthoron.feature.agents.agentsScreen
import ai.tthoron.feature.desk.DeskDrawerSheet
import ai.tthoron.feature.desk.ExploreDestination
import ai.tthoron.feature.docs.docsScreen
import ai.tthoron.feature.image.imagesScreen
import ai.tthoron.feature.lens.lensScreen
import ai.tthoron.feature.library.libraryScreen
import ai.tthoron.feature.workspace.workspaceScreens
import ai.tthoron.feature.onboarding.onboardingScreen
import ai.tthoron.feature.plans.plansScreen
import ai.tthoron.feature.settings.AccountActions
import ai.tthoron.feature.settings.settingsScreens
import ai.tthoron.feature.usage.usageScreen
import ai.tthoron.feature.wallet.walletScreen
import android.content.Intent
import android.net.Uri
import androidx.compose.runtime.LaunchedEffect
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
fun TthoronAppShell(session: SessionState) {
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

    val showMessage: (String) -> Unit = { msg ->
        scope.launch {
            snackbar.currentSnackbarData?.dismiss()
            snackbar.showSnackbar(msg)
        }
    }

    // First screen is chosen once from the restored session; later sign-in / sign-out moves the whole stack.
    val startDestination: Any = remember {
        when {
            session.signedIn -> ThreadRoute()
            !session.onboardingDone -> OnboardingRoute
            else -> SignInRoute
        }
    }
    LaunchedEffect(session.signedIn) {
        val current = nav.currentDestination ?: return@LaunchedEffect
        if (session.signedIn && !current.hasRoute<ThreadRoute>() && current.isAuthFlow()) nav.navigateToThread(null)
        if (!session.signedIn && !current.isAuthFlow()) {
            drawerState.close()
            nav.navigate(SignInRoute) { popUpTo(nav.graph.id) { inclusive = true } }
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
                onExplore = { dest ->
                    closeDrawerThen {
                        nav.navigate(
                            when (dest) {
                                ExploreDestination.Images -> ImagesRoute
                                ExploreDestination.Docs -> DocsRoute
                                ExploreDestination.Lens -> LensRoute
                                ExploreDestination.Agents -> AgentsRoute
                                ExploreDestination.Library -> LibraryRoute
                                ExploreDestination.Workspaces -> WorkspacesRoute
                            },
                        )
                    }
                },
                onOpenAccount = { closeDrawerThen { nav.navigate(AccountRoute) } },
                onConversationDeleted = { id -> if (id == selectedConversation) nav.navigateToThread(null) },
            )
        },
    ) {
        Box(Modifier.fillMaxSize().background(colors.background)) {
            NavHost(navController = nav, startDestination = startDestination) {
                onboardingScreen(onDone = { nav.navigate(SignInRoute) { popUpTo(OnboardingRoute) { inclusive = true } } })
                authScreens(
                    onBack = { nav.popBackStack() },
                    onPhone = { nav.navigate(PhoneSignInRoute) },
                    onCodeSent = { phone, channel -> nav.navigate(OtpRoute(phone, channel.name)) },
                    onOpenLink = { url -> context.startActivity(Intent(Intent.ACTION_VIEW, Uri.parse(url))) },
                )
                threadScreen(
                    onOpenDrawer = { scope.launch { drawerState.open() } },
                    onNewChat = { nav.navigateToThread(null) },
                    onComingSoon = comingSoon,
                )
                settingsScreens(
                    AccountActions(
                        onBack = { nav.popBackStack() },
                        onOpenAppearance = { nav.navigate(AppearanceRoute) },
                        onOpenPlans = { nav.navigate(PlansRoute) },
                        onOpenWallet = { nav.navigate(WalletRoute) },
                        onOpenUsage = { nav.navigate(UsageRoute) },
                        onComingSoon = comingSoon,
                    ),
                )
                plansScreen(onBack = { nav.popBackStack() }, onMessage = showMessage, onComingSoon = comingSoon)
                walletScreen(onBack = { nav.popBackStack() })
                usageScreen(onBack = { nav.popBackStack() })
                imagesScreen(onBack = { nav.popBackStack() }, onTopUp = { nav.navigate(WalletRoute) }, onComingSoon = comingSoon)
                docsScreen(onBack = { nav.popBackStack() }, onOpenConversation = { nav.navigateToThread(it) }, onComingSoon = comingSoon)
                agentsScreen(onBack = { nav.popBackStack() }, onOpenConversation = { nav.navigateToThread(it) })
                libraryScreen(onBack = { nav.popBackStack() })
                lensScreen(onBack = { nav.popBackStack() }, onOpenConversation = { nav.navigateToThread(it) })
                workspaceScreens(onBack = { nav.popBackStack() }, onOpen = { nav.navigate(WorkspaceRoute(it)) }, onComingSoon = comingSoon)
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

private fun androidx.navigation.NavDestination.isAuthFlow(): Boolean =
    hasRoute<OnboardingRoute>() || hasRoute<SignInRoute>() || hasRoute<PhoneSignInRoute>() || hasRoute<OtpRoute>()

/** Opens a thread as the only screen on the stack (chat is home). */
private fun NavController.navigateToThread(conversationId: String?) {
    navigate(ThreadRoute(conversationId)) {
        popUpTo(graph.id) { inclusive = true }
        launchSingleTop = true
    }
}
