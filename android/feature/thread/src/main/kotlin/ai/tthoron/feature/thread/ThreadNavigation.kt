package ai.tthoron.feature.thread

import ai.tthoron.core.navigation.ThreadRoute
import androidx.navigation.NavGraphBuilder
import androidx.navigation.compose.composable

fun NavGraphBuilder.threadScreen(
    onOpenDrawer: () -> Unit,
    onNewChat: () -> Unit,
    onComingSoon: () -> Unit,
) {
    composable<ThreadRoute> {
        ThreadRouteScreen(onOpenDrawer = onOpenDrawer, onNewChat = onNewChat, onComingSoon = onComingSoon)
    }
}
