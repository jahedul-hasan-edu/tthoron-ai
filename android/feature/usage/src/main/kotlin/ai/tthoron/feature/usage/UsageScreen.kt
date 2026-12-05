package ai.tthoron.feature.usage

import ai.tthoron.core.designsystem.component.KBackTopBar
import ai.tthoron.core.designsystem.component.KSectionHeader
import ai.tthoron.core.designsystem.component.KSettingsGroup
import ai.tthoron.core.designsystem.icon.KIcons
import ai.tthoron.core.designsystem.theme.KSpacing
import ai.tthoron.core.designsystem.theme.KTheme
import ai.tthoron.core.domain.BillingRepository
import ai.tthoron.core.model.UsageFeature
import ai.tthoron.core.model.UsageReport
import ai.tthoron.core.navigation.UsageRoute
import androidx.compose.foundation.Canvas
import androidx.compose.foundation.background
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.Spacer
import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.height
import androidx.compose.foundation.layout.navigationBarsPadding
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.size
import androidx.compose.foundation.layout.width
import androidx.compose.foundation.rememberScrollState
import androidx.compose.foundation.verticalScroll
import androidx.compose.material3.HorizontalDivider
import androidx.compose.material3.Icon
import androidx.compose.material3.LinearProgressIndicator
import androidx.compose.material3.MaterialTheme
import androidx.compose.material3.SegmentedButton
import androidx.compose.material3.SegmentedButtonDefaults
import androidx.compose.material3.SingleChoiceSegmentedButtonRow
import androidx.compose.material3.Text
import androidx.compose.runtime.Composable
import androidx.compose.runtime.getValue
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.geometry.CornerRadius
import androidx.compose.ui.geometry.Offset
import androidx.compose.ui.geometry.Size
import androidx.compose.ui.res.stringResource
import androidx.compose.ui.semantics.contentDescription
import androidx.compose.ui.semantics.semantics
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
import kotlinx.coroutines.ExperimentalCoroutinesApi
import kotlinx.coroutines.flow.MutableStateFlow
import kotlinx.coroutines.flow.SharingStarted
import kotlinx.coroutines.flow.StateFlow
import kotlinx.coroutines.flow.flatMapLatest
import kotlinx.coroutines.flow.map
import kotlinx.coroutines.flow.stateIn

fun NavGraphBuilder.usageScreen(onBack: () -> Unit) {
    composable<UsageRoute> { UsageScreen(onBack) }
}

private val periods = listOf(7 to R.string.usage_7d, 30 to R.string.usage_30d, 90 to R.string.usage_90d)

internal data class UsageUiState(val days: Int = 7, val report: UsageReport? = null)

@OptIn(ExperimentalCoroutinesApi::class)
@HiltViewModel
internal class UsageViewModel @Inject constructor(billing: BillingRepository) : ViewModel() {
    private val days = MutableStateFlow(7)
    val state: StateFlow<UsageUiState> = days
        .flatMapLatest { d -> billing.usage(d).map { UsageUiState(d, it) } }
        .stateIn(viewModelScope, SharingStarted.WhileSubscribed(5_000), UsageUiState())

    fun setDays(value: Int) {
        days.value = value
    }
}

/** Usage (04 §9.18): period selector, daily bars (today highlighted), per-feature breakdown. */
@Composable
internal fun UsageScreen(onBack: () -> Unit, viewModel: UsageViewModel = hiltViewModel()) {
    val state by viewModel.state.collectAsStateWithLifecycle()
    val colors = KTheme.colors
    val scroll = rememberScrollState()
    val fmt = NumberFormat.getIntegerInstance()

    Column(Modifier.fillMaxSize().background(colors.background)) {
        KBackTopBar(stringResource(R.string.usage_title), onBack, scrolled = scroll.value > 0)
        Column(
            Modifier.verticalScroll(scroll).navigationBarsPadding().padding(horizontal = KSpacing.gutter, vertical = KSpacing.md),
        ) {
            SingleChoiceSegmentedButtonRow(Modifier.fillMaxWidth()) {
                periods.forEachIndexed { i, (d, label) ->
                    SegmentedButton(
                        selected = state.days == d,
                        onClick = { viewModel.setDays(d) },
                        shape = SegmentedButtonDefaults.itemShape(i, periods.size),
                        colors = SegmentedButtonDefaults.colors(
                            activeContainerColor = colors.surfaceContainerHigh,
                            activeContentColor = colors.onBackground,
                            inactiveContainerColor = colors.background,
                            inactiveContentColor = colors.onSurfaceVariant,
                            activeBorderColor = colors.outline,
                            inactiveBorderColor = colors.outline,
                        ),
                    ) { Text(stringResource(label)) }
                }
            }
            val report = state.report ?: return@Column
            Spacer(Modifier.height(KSpacing.xxl))
            Text(stringResource(R.string.usage_total, fmt.format(report.total)), style = MaterialTheme.typography.headlineSmall, color = colors.onBackground)
            Text(
                stringResource(R.string.usage_avg, fmt.format(report.total / report.daily.size), fmt.format(report.daily.last())),
                style = MaterialTheme.typography.bodySmall,
                color = colors.onSurfaceVariant,
            )
            Spacer(Modifier.height(KSpacing.lg))
            DailyBars(report.daily)
            KSectionHeader(stringResource(R.string.usage_by_feature), Modifier.padding(top = KSpacing.xxl, bottom = KSpacing.sm))
            KSettingsGroup {
                UsageFeature.entries.forEachIndexed { i, f ->
                    if (i > 0) HorizontalDivider(color = colors.outline)
                    FeatureRow(f, report.byFeature[f] ?: 0, report.total)
                }
            }
        }
    }
}

@Composable
private fun DailyBars(daily: List<Int>) {
    val colors = KTheme.colors
    val max = (daily.maxOrNull() ?: 0).coerceAtLeast(1)
    val cd = stringResource(R.string.usage_chart_cd, daily.size, max, daily.last())
    Canvas(Modifier.fillMaxWidth().height(160.dp).semantics { contentDescription = cd }) {
        val slot = size.width / daily.size
        val bar = (slot * 0.6f).coerceAtMost(24.dp.toPx())
        val radius = CornerRadius((bar / 2).coerceAtMost(4.dp.toPx()))
        // Baseline so empty days still read as "zero", not missing.
        drawLine(colors.outline, Offset(0f, size.height), Offset(size.width, size.height), strokeWidth = 1.dp.toPx())
        daily.forEachIndexed { i, v ->
            val h = (v.toFloat() / max) * (size.height - 4.dp.toPx())
            drawRoundRect(
                color = if (i == daily.lastIndex) colors.primary else colors.surfaceContainerHigh,
                topLeft = Offset(i * slot + (slot - bar) / 2, size.height - h),
                size = Size(bar, h),
                cornerRadius = radius,
            )
        }
    }
}

@Composable
private fun FeatureRow(feature: UsageFeature, credits: Int, total: Int) {
    val colors = KTheme.colors
    val share = if (total == 0) 0f else credits.toFloat() / total
    val (icon, label) = when (feature) {
        UsageFeature.Chat -> KIcons.NewChat to R.string.usage_chat
        UsageFeature.Images -> KIcons.Image to R.string.usage_images
        UsageFeature.Docs -> KIcons.Docs to R.string.usage_docs
    }
    Column(Modifier.padding(horizontal = KSpacing.lg, vertical = KSpacing.md)) {
        Row(verticalAlignment = Alignment.CenterVertically) {
            Icon(icon, contentDescription = null, tint = colors.onBackground, modifier = Modifier.size(20.dp))
            Spacer(Modifier.width(KSpacing.md))
            Text(stringResource(label), style = MaterialTheme.typography.bodyLarge, color = colors.onBackground, modifier = Modifier.weight(1f))
            Text("${NumberFormat.getIntegerInstance().format(credits)} · ${(share * 100).toInt()}%", style = MaterialTheme.typography.bodyMedium, color = colors.onSurfaceVariant)
        }
        Spacer(Modifier.height(KSpacing.sm))
        LinearProgressIndicator(
            progress = { share },
            color = colors.onBackground,
            trackColor = colors.outline,
            drawStopIndicator = {},
            modifier = Modifier.fillMaxWidth().height(4.dp).padding(start = 32.dp),
        )
    }
}
