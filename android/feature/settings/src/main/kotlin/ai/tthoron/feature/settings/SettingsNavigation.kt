package ai.tthoron.feature.settings

import ai.tthoron.core.navigation.AccountRoute
import ai.tthoron.core.navigation.AppearanceRoute
import androidx.navigation.NavGraphBuilder
import androidx.navigation.compose.composable

class AccountActions(
    val onBack: () -> Unit,
    val onOpenAppearance: () -> Unit,
    val onOpenPlans: () -> Unit,
    val onOpenWallet: () -> Unit,
    val onOpenUsage: () -> Unit,
    val onComingSoon: () -> Unit,
)

fun NavGraphBuilder.settingsScreens(actions: AccountActions) {
    composable<AccountRoute> { AccountScreen(actions) }
    composable<AppearanceRoute> { AppearanceScreen(onBack = actions.onBack) }
}
