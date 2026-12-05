package ai.tthoron.feature.settings

import ai.tthoron.core.navigation.AccountRoute
import ai.tthoron.core.navigation.AppearanceRoute
import androidx.navigation.NavGraphBuilder
import androidx.navigation.compose.composable

fun NavGraphBuilder.settingsScreens(
    onBack: () -> Unit,
    onOpenAppearance: () -> Unit,
    onComingSoon: () -> Unit,
) {
    composable<AccountRoute> { AccountScreen(onBack = onBack, onOpenAppearance = onOpenAppearance, onComingSoon = onComingSoon) }
    composable<AppearanceRoute> { AppearanceScreen(onBack = onBack) }
}
