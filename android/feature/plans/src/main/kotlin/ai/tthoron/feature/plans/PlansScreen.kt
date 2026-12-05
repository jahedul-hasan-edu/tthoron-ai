package ai.tthoron.feature.plans

import ai.tthoron.core.designsystem.component.KBackTopBar
import ai.tthoron.core.designsystem.component.KPrimaryButton
import ai.tthoron.core.designsystem.icon.KIcons
import ai.tthoron.core.designsystem.theme.KShapes
import ai.tthoron.core.designsystem.theme.KSpacing
import ai.tthoron.core.designsystem.theme.KTheme
import ai.tthoron.core.domain.AccountRepository
import ai.tthoron.core.domain.BillingRepository
import ai.tthoron.core.model.Plan
import ai.tthoron.core.navigation.PlansRoute
import androidx.compose.foundation.BorderStroke
import androidx.compose.foundation.background
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.PaddingValues
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.Spacer
import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.height
import androidx.compose.foundation.layout.navigationBarsPadding
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.size
import androidx.compose.foundation.layout.width
import androidx.compose.foundation.pager.HorizontalPager
import androidx.compose.foundation.pager.rememberPagerState
import androidx.compose.material3.Icon
import androidx.compose.material3.MaterialTheme
import androidx.compose.material3.SegmentedButton
import androidx.compose.material3.SegmentedButtonDefaults
import androidx.compose.material3.SingleChoiceSegmentedButtonRow
import androidx.compose.material3.Surface
import androidx.compose.material3.Text
import androidx.compose.material3.TextButton
import androidx.compose.runtime.Composable
import androidx.compose.runtime.LaunchedEffect
import androidx.compose.runtime.getValue
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.res.stringResource
import androidx.compose.ui.unit.dp
import androidx.hilt.navigation.compose.hiltViewModel
import androidx.lifecycle.ViewModel
import androidx.lifecycle.compose.collectAsStateWithLifecycle
import androidx.lifecycle.viewModelScope
import androidx.navigation.NavGraphBuilder
import androidx.navigation.compose.composable
import dagger.hilt.android.lifecycle.HiltViewModel
import java.text.NumberFormat
import javax.inject.Inject
import kotlinx.coroutines.flow.MutableStateFlow
import kotlinx.coroutines.flow.SharingStarted
import kotlinx.coroutines.flow.StateFlow
import kotlinx.coroutines.flow.combine
import kotlinx.coroutines.flow.stateIn
import kotlinx.coroutines.flow.update
import kotlinx.coroutines.launch

fun NavGraphBuilder.plansScreen(onBack: () -> Unit, onMessage: (String) -> Unit, onComingSoon: () -> Unit) {
    composable<PlansRoute> { PlansScreen(onBack, onMessage, onComingSoon) }
}

internal data class PlansUiState(
    val plans: List<Plan> = emptyList(),
    val currentPlanName: String = "",
    val yearly: Boolean = false,
    val purchasing: Boolean = false,
)

@HiltViewModel
internal class PlansViewModel @Inject constructor(
    private val billing: BillingRepository,
    accounts: AccountRepository,
) : ViewModel() {
    private val local = MutableStateFlow(PlansUiState())
    val state: StateFlow<PlansUiState> = combine(local, billing.plans, accounts.account) { s, plans, account ->
        s.copy(plans = plans, currentPlanName = account.plan)
    }.stateIn(viewModelScope, SharingStarted.WhileSubscribed(5_000), PlansUiState())

    fun setYearly(yearly: Boolean) = local.update { it.copy(yearly = yearly) }

    fun subscribe(plan: Plan, onDone: () -> Unit) {
        if (local.value.purchasing) return
        viewModelScope.launch {
            local.update { it.copy(purchasing = true) }
            val ok = billing.subscribe(plan.id, local.value.yearly)
            local.update { it.copy(purchasing = false) }
            if (ok) onDone()
        }
    }
}

/** Plans (04 §9.16): billing period toggle, swipeable cards with peek, sticky upgrade button. */
@Composable
internal fun PlansScreen(onBack: () -> Unit, onMessage: (String) -> Unit, onComingSoon: () -> Unit, viewModel: PlansViewModel = hiltViewModel()) {
    val state by viewModel.state.collectAsStateWithLifecycle()
    val colors = KTheme.colors
    val pager = rememberPagerState { state.plans.size }

    // Open on the recommended plan so the default action is the upgrade most people want.
    LaunchedEffect(state.plans.isNotEmpty()) {
        state.plans.indexOfFirst { it.recommended }.takeIf { it >= 0 }?.let { pager.scrollToPage(it) }
    }
    val selected = state.plans.getOrNull(pager.currentPage)
    val isCurrent = selected?.name.equals(state.currentPlanName, ignoreCase = true)
    val doneMessage = selected?.let { stringResource(R.string.plans_done, it.name) }.orEmpty()

    Column(Modifier.fillMaxSize().background(colors.background)) {
        KBackTopBar(stringResource(R.string.plans_title), onBack)
        SingleChoiceSegmentedButtonRow(Modifier.align(Alignment.CenterHorizontally).padding(vertical = KSpacing.md)) {
            val segColors = SegmentedButtonDefaults.colors(
                activeContainerColor = colors.surfaceContainerHigh,
                activeContentColor = colors.onBackground,
                inactiveContainerColor = colors.background,
                inactiveContentColor = colors.onSurfaceVariant,
                activeBorderColor = colors.outline,
                inactiveBorderColor = colors.outline,
            )
            SegmentedButton(
                selected = !state.yearly,
                onClick = { viewModel.setYearly(false) },
                shape = SegmentedButtonDefaults.itemShape(0, 2),
                colors = segColors,
            ) { Text(stringResource(R.string.plans_monthly)) }
            SegmentedButton(
                selected = state.yearly,
                onClick = { viewModel.setYearly(true) },
                shape = SegmentedButtonDefaults.itemShape(1, 2),
                colors = segColors,
            ) {
                Row(verticalAlignment = Alignment.CenterVertically) {
                    Text(stringResource(R.string.plans_yearly))
                    Spacer(Modifier.width(KSpacing.xs))
                    Text(stringResource(R.string.plans_save), style = MaterialTheme.typography.labelSmall, color = colors.success)
                }
            }
        }
        HorizontalPager(
            state = pager,
            contentPadding = PaddingValues(horizontal = KSpacing.gutter * 2),
            pageSpacing = KSpacing.md,
            verticalAlignment = Alignment.Top,
            modifier = Modifier.weight(1f),
        ) { page ->
            val plan = state.plans[page]
            PlanCard(plan, state.yearly, current = plan.name.equals(state.currentPlanName, ignoreCase = true))
        }
        Column(
            horizontalAlignment = Alignment.CenterHorizontally,
            modifier = Modifier.fillMaxWidth().navigationBarsPadding().padding(KSpacing.gutter),
        ) {
            KPrimaryButton(
                text = when {
                    selected == null -> ""
                    isCurrent -> stringResource(R.string.plans_is_current, selected.name)
                    selected.monthlyBdt == 0 -> stringResource(R.string.plans_switch, selected.name)
                    else -> stringResource(R.string.plans_upgrade, selected.name)
                },
                onClick = { selected?.let { viewModel.subscribe(it) { onMessage(doneMessage); onBack() } } },
                enabled = selected != null && !isCurrent,
                loading = state.purchasing,
                modifier = Modifier.fillMaxWidth(),
            )
            TextButton(onClick = onComingSoon) {
                Text(stringResource(R.string.plans_restore), color = colors.onSurfaceVariant, style = MaterialTheme.typography.labelLarge)
            }
        }
    }
}

@Composable
private fun PlanCard(plan: Plan, yearly: Boolean, current: Boolean) {
    val colors = KTheme.colors
    val bdt = NumberFormat.getIntegerInstance()
    Surface(
        shape = KShapes.large,
        color = colors.surface,
        border = if (plan.recommended) BorderStroke(2.dp, colors.primary) else BorderStroke(1.dp, colors.outline),
        modifier = Modifier.fillMaxWidth().padding(vertical = KSpacing.sm),
    ) {
        Column(Modifier.padding(KSpacing.xxl), verticalArrangement = Arrangement.spacedBy(KSpacing.md)) {
            Row(verticalAlignment = Alignment.CenterVertically, horizontalArrangement = Arrangement.spacedBy(KSpacing.sm)) {
                Text(plan.name, style = MaterialTheme.typography.titleLarge, color = colors.onBackground, modifier = Modifier.weight(1f))
                if (plan.recommended) Tag(stringResource(R.string.plans_popular), colors.primary, colors.onPrimary)
                if (current) Tag(stringResource(R.string.plans_current), colors.surfaceContainerHigh, colors.onBackground)
            }
            Row(verticalAlignment = Alignment.Bottom) {
                if (plan.monthlyBdt == 0) {
                    Text(stringResource(R.string.plans_free_price), style = MaterialTheme.typography.headlineSmall, color = colors.onBackground)
                } else {
                    val price = if (yearly) plan.yearlyBdt else plan.monthlyBdt
                    Text("৳${bdt.format(price)}", style = MaterialTheme.typography.headlineSmall, color = colors.onBackground)
                    Text(
                        stringResource(if (yearly) R.string.plans_per_year else R.string.plans_per_month),
                        style = MaterialTheme.typography.bodyMedium,
                        color = colors.onSurfaceVariant,
                        modifier = Modifier.padding(start = KSpacing.xxs, bottom = 3.dp),
                    )
                }
            }
            Spacer(Modifier.height(KSpacing.xs))
            plan.features.forEach { feature ->
                Row(verticalAlignment = Alignment.CenterVertically) {
                    Icon(KIcons.Check, contentDescription = null, tint = colors.success, modifier = Modifier.size(18.dp))
                    Spacer(Modifier.width(KSpacing.md))
                    Text(feature, style = MaterialTheme.typography.bodyMedium, color = colors.onBackground)
                }
            }
        }
    }
}

@Composable
private fun Tag(text: String, container: androidx.compose.ui.graphics.Color, content: androidx.compose.ui.graphics.Color) {
    Surface(shape = KShapes.pill, color = container) {
        Text(text, style = MaterialTheme.typography.labelSmall, color = content, modifier = Modifier.padding(horizontal = KSpacing.sm, vertical = KSpacing.xxs))
    }
}
