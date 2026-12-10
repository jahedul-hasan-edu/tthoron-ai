package ai.tthoron.feature.settings

import ai.tthoron.core.designsystem.component.KBackTopBar
import ai.tthoron.core.designsystem.component.KCreditsPill
import ai.tthoron.core.designsystem.component.KSectionHeader
import ai.tthoron.core.designsystem.component.KSettingsGroup
import ai.tthoron.core.designsystem.component.KSettingsRow
import ai.tthoron.core.designsystem.icon.KIcons
import ai.tthoron.core.designsystem.theme.KSpacing
import ai.tthoron.core.designsystem.theme.KTheme
import ai.tthoron.core.model.ThemeMode
import androidx.compose.foundation.background
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.Spacer
import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.foundation.layout.height
import androidx.compose.foundation.layout.navigationBarsPadding
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.size
import androidx.compose.foundation.rememberScrollState
import androidx.compose.foundation.selection.selectableGroup
import androidx.compose.foundation.shape.CircleShape
import androidx.compose.foundation.verticalScroll
import androidx.compose.material3.HorizontalDivider
import androidx.compose.material3.MaterialTheme
import androidx.compose.material3.RadioButton
import androidx.compose.material3.RadioButtonDefaults
import androidx.compose.material3.Text
import androidx.compose.runtime.Composable
import androidx.compose.runtime.getValue
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.draw.clip
import androidx.compose.ui.res.stringResource
import androidx.compose.ui.unit.dp
import androidx.hilt.navigation.compose.hiltViewModel
import androidx.lifecycle.compose.collectAsStateWithLifecycle
import java.text.NumberFormat

/** Account hub (04 §9.14). Rows for features not built yet route to [onComingSoon]. */
@Composable
internal fun AccountScreen(
    actions: AccountActions,
    viewModel: SettingsViewModel = hiltViewModel(),
) {
    val state by viewModel.uiState.collectAsStateWithLifecycle()
    val colors = KTheme.colors
    val scroll = rememberScrollState()
    val account = state.account
    val credits = account?.credits ?: 0
    val divider = @Composable { HorizontalDivider(color = colors.outline, modifier = Modifier.padding(start = 54.dp)) }

    Column(Modifier.fillMaxSize().background(colors.background)) {
        KBackTopBar(stringResource(R.string.settings_account), actions.onBack, scrolled = scroll.value > 0)
        Column(
            verticalArrangement = Arrangement.spacedBy(KSpacing.lg),
            modifier = Modifier
                .verticalScroll(scroll)
                .navigationBarsPadding()
                .padding(horizontal = KSpacing.gutter, vertical = KSpacing.lg),
        ) {
            Column(horizontalAlignment = Alignment.CenterHorizontally, modifier = Modifier.align(Alignment.CenterHorizontally)) {
                Box(Modifier.size(64.dp).clip(CircleShape).background(colors.primary), contentAlignment = Alignment.Center) {
                    Text(account?.name?.take(1)?.uppercase().orEmpty(), style = MaterialTheme.typography.headlineSmall, color = colors.onPrimary)
                }
                Spacer(Modifier.height(KSpacing.md))
                Text(account?.name.orEmpty(), style = MaterialTheme.typography.titleMedium, color = colors.onBackground)
                Text(
                    stringResource(R.string.settings_plan_badge, account?.plan.orEmpty()),
                    style = MaterialTheme.typography.bodySmall,
                    color = colors.onSurfaceVariant,
                )
            }

            KSettingsGroup {
                KSettingsRow(KIcons.Plan, stringResource(R.string.settings_plan), actions.onOpenPlans, value = account?.plan)
                divider()
                KSettingsRow(
                    KIcons.Wallet,
                    stringResource(R.string.settings_wallet),
                    actions.onOpenWallet,
                    trailing = { KCreditsPill(NumberFormat.getIntegerInstance().format(credits), low = credits < 100) },
                )
                divider()
                KSettingsRow(KIcons.Usage, stringResource(R.string.settings_usage), actions.onOpenUsage)
            }
            KSettingsGroup {
                KSettingsRow(KIcons.Personalize, stringResource(R.string.settings_personalization), actions.onComingSoon)
                divider()
                KSettingsRow(KIcons.Appearance, stringResource(R.string.settings_appearance), actions.onOpenAppearance, value = stringResource(state.themeMode.label()))
                divider()
                KSettingsRow(KIcons.Language, stringResource(R.string.settings_language), actions.onComingSoon)
                divider()
                KSettingsRow(KIcons.Notifications, stringResource(R.string.settings_notifications), actions.onComingSoon)
            }
            KSettingsGroup {
                KSettingsRow(KIcons.Help, stringResource(R.string.settings_help), actions.onComingSoon)
                divider()
                KSettingsRow(KIcons.About, stringResource(R.string.settings_about), actions.onComingSoon)
            }
            KSettingsGroup {
                KSettingsRow(KIcons.SignOut, stringResource(R.string.settings_sign_out), viewModel::signOut, destructive = true)
            }
        }
    }
}

/** Appearance (04 §9.15): System / Light / Dark, applied live. */
@Composable
internal fun AppearanceScreen(onBack: () -> Unit, viewModel: SettingsViewModel = hiltViewModel()) {
    val state by viewModel.uiState.collectAsStateWithLifecycle()
    val colors = KTheme.colors
    Column(Modifier.fillMaxSize().background(colors.background)) {
        KBackTopBar(stringResource(R.string.settings_appearance), onBack)
        Column(Modifier.padding(horizontal = KSpacing.gutter, vertical = KSpacing.sm)) {
            KSectionHeader(stringResource(R.string.settings_theme), Modifier.padding(bottom = KSpacing.xs))
            KSettingsGroup(Modifier.selectableGroup()) {
                ThemeMode.entries.forEachIndexed { i, mode ->
                    if (i > 0) HorizontalDivider(color = colors.outline, modifier = Modifier.padding(start = 54.dp))
                    KSettingsRow(
                        icon = mode.icon(),
                        title = stringResource(mode.label()),
                        value = if (mode == ThemeMode.System) stringResource(R.string.settings_theme_system_hint) else null,
                        onClick = { viewModel.setThemeMode(mode) },
                        showChevron = false,
                        trailing = {
                            RadioButton(
                                selected = state.themeMode == mode,
                                onClick = null,
                                colors = RadioButtonDefaults.colors(selectedColor = colors.onBackground, unselectedColor = colors.onSurfaceVariant),
                            )
                        },
                    )
                }
            }
        }
    }
}

private fun ThemeMode.label(): Int = when (this) {
    ThemeMode.System -> R.string.settings_theme_system
    ThemeMode.Light -> R.string.settings_theme_light
    ThemeMode.Dark -> R.string.settings_theme_dark
}

@androidx.compose.runtime.Composable
private fun ThemeMode.icon() = when (this) {
    ThemeMode.System -> KIcons.ThemeSystem
    ThemeMode.Light -> KIcons.ThemeLight
    ThemeMode.Dark -> KIcons.ThemeDark
}
