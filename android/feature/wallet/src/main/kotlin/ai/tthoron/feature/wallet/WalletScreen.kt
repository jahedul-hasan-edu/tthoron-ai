package ai.tthoron.feature.wallet

import ai.tthoron.core.designsystem.component.KBackTopBar
import ai.tthoron.core.designsystem.component.KPrimaryButton
import ai.tthoron.core.designsystem.component.KSectionHeader
import ai.tthoron.core.designsystem.icon.KIcons
import ai.tthoron.core.designsystem.theme.KShapes
import ai.tthoron.core.designsystem.theme.KSpacing
import ai.tthoron.core.designsystem.theme.KTheme
import ai.tthoron.core.model.PaymentMethod
import ai.tthoron.core.model.TopUpPack
import ai.tthoron.core.model.WalletTransaction
import ai.tthoron.core.navigation.WalletRoute
import androidx.compose.animation.core.Animatable
import androidx.compose.animation.core.Spring
import androidx.compose.animation.core.spring
import androidx.compose.foundation.BorderStroke
import androidx.compose.foundation.background
import androidx.compose.foundation.clickable
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Box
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
import androidx.compose.foundation.lazy.LazyColumn
import androidx.compose.foundation.lazy.items
import androidx.compose.foundation.lazy.rememberLazyListState
import androidx.compose.foundation.selection.selectable
import androidx.compose.foundation.shape.CircleShape
import androidx.compose.material.icons.Icons
import androidx.compose.material.icons.outlined.CreditCard
import androidx.compose.material.icons.rounded.SouthWest
import androidx.compose.material.icons.rounded.NorthEast
import androidx.compose.material3.CircularProgressIndicator
import androidx.compose.material3.ExperimentalMaterial3Api
import androidx.compose.material3.HorizontalDivider
import androidx.compose.material3.Icon
import androidx.compose.material3.LinearProgressIndicator
import androidx.compose.material3.MaterialTheme
import androidx.compose.material3.ModalBottomSheet
import androidx.compose.material3.Surface
import androidx.compose.material3.Text
import androidx.compose.material3.TextButton
import androidx.compose.material3.rememberModalBottomSheetState
import androidx.compose.runtime.Composable
import androidx.compose.runtime.LaunchedEffect
import androidx.compose.runtime.getValue
import androidx.compose.runtime.remember
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.draw.scale
import androidx.compose.ui.graphics.Color
import androidx.compose.ui.res.stringResource
import androidx.compose.ui.semantics.Role
import androidx.compose.ui.text.font.FontWeight
import androidx.compose.ui.text.style.TextAlign
import androidx.compose.ui.unit.dp
import androidx.compose.ui.window.Dialog
import androidx.compose.ui.window.DialogProperties
import androidx.hilt.navigation.compose.hiltViewModel
import androidx.lifecycle.compose.collectAsStateWithLifecycle
import androidx.navigation.NavGraphBuilder
import androidx.navigation.compose.composable
import java.text.DateFormat
import java.text.NumberFormat
import java.util.Date

fun NavGraphBuilder.walletScreen(onBack: () -> Unit) {
    composable<WalletRoute> { WalletScreen(onBack) }
}

private val fmt: NumberFormat get() = NumberFormat.getIntegerInstance()

/** Wallet (04 §9.17): balance, top-up packs, payment sheet, result, history. */
@Composable
internal fun WalletScreen(onBack: () -> Unit, viewModel: WalletViewModel = hiltViewModel()) {
    val state by viewModel.state.collectAsStateWithLifecycle()
    val colors = KTheme.colors
    val list = rememberLazyListState()
    val pack = state.selectedPack

    Column(Modifier.fillMaxSize().background(colors.background)) {
        KBackTopBar(stringResource(R.string.wallet_title), onBack, scrolled = list.canScrollBackward)
        LazyColumn(
            state = list,
            modifier = Modifier.weight(1f),
            contentPadding = androidx.compose.foundation.layout.PaddingValues(horizontal = KSpacing.gutter, vertical = KSpacing.md),
        ) {
            item { BalanceCard(state.balance, state.usedThisMonth) }
            item {
                KSectionHeader(stringResource(R.string.wallet_top_up), Modifier.padding(top = KSpacing.xxl, bottom = KSpacing.sm))
                Row(horizontalArrangement = Arrangement.spacedBy(KSpacing.sm)) {
                    state.packs.forEach { p ->
                        PackTile(p, selected = p.id == pack?.id, onClick = { viewModel.selectPack(p.id) }, modifier = Modifier.weight(1f))
                    }
                }
            }
            item { KSectionHeader(stringResource(R.string.wallet_history), Modifier.padding(top = KSpacing.xxl, bottom = KSpacing.xs)) }
            items(state.transactions, key = { it.id }) { tx ->
                TransactionRow(tx)
                HorizontalDivider(color = colors.outline)
            }
        }
        if (pack != null) {
            KPrimaryButton(
                stringResource(R.string.wallet_top_up_cta, fmt.format(pack.credits), fmt.format(pack.priceBdt)),
                onClick = viewModel::startTopUp,
                modifier = Modifier.fillMaxWidth().navigationBarsPadding().padding(KSpacing.gutter),
            )
        }
    }

    when (val step = state.step) {
        PaymentStep.None -> Unit
        PaymentStep.ChooseMethod -> PaymentSheet(onPick = viewModel::pay, onDismiss = viewModel::dismiss)
        is PaymentStep.Processing, is PaymentStep.Success, is PaymentStep.Failed ->
            PaymentResult(step, onDone = viewModel::dismiss, onRetry = { if (step is PaymentStep.Failed) viewModel.pay(step.method) }, onChange = viewModel::startTopUp)
    }
}

@Composable
private fun BalanceCard(balance: Long, used: Long) {
    val colors = KTheme.colors
    Surface(shape = KShapes.large, color = colors.surfaceVariant, modifier = Modifier.fillMaxWidth()) {
        Column(Modifier.padding(KSpacing.xxl)) {
            Row(verticalAlignment = Alignment.CenterVertically) {
                Icon(KIcons.Credits, contentDescription = null, tint = colors.onSurfaceVariant, modifier = Modifier.size(20.dp))
                Spacer(Modifier.width(KSpacing.xs))
                Text(stringResource(R.string.wallet_credits), style = MaterialTheme.typography.labelLarge, color = colors.onSurfaceVariant)
            }
            Text(fmt.format(balance), style = MaterialTheme.typography.displaySmall, color = if (balance < 100) colors.warning else colors.onBackground)
            Spacer(Modifier.height(KSpacing.lg))
            val total = (balance + used).coerceAtLeast(1)
            LinearProgressIndicator(
                progress = { used.toFloat() / total },
                color = colors.onBackground,
                trackColor = colors.outline,
                drawStopIndicator = {},
                modifier = Modifier.fillMaxWidth().height(6.dp),
            )
            Spacer(Modifier.height(KSpacing.sm))
            Text(stringResource(R.string.wallet_used_month, fmt.format(used)), style = MaterialTheme.typography.bodySmall, color = colors.onSurfaceVariant)
        }
    }
}

@Composable
private fun PackTile(pack: TopUpPack, selected: Boolean, onClick: () -> Unit, modifier: Modifier = Modifier) {
    val colors = KTheme.colors
    Surface(
        shape = KShapes.medium,
        color = colors.surface,
        border = BorderStroke(if (selected) 2.dp else 1.dp, if (selected) colors.primary else colors.outline),
        modifier = modifier.selectable(selected, role = Role.RadioButton, onClick = onClick),
    ) {
        Box {
            Column(Modifier.padding(KSpacing.md).fillMaxWidth(), horizontalAlignment = Alignment.CenterHorizontally) {
                Spacer(Modifier.height(KSpacing.sm))
                Text(fmt.format(pack.credits), style = MaterialTheme.typography.titleLarge, color = colors.onBackground)
                Text(stringResource(R.string.wallet_credits), style = MaterialTheme.typography.bodySmall, color = colors.onSurfaceVariant)
                Spacer(Modifier.height(KSpacing.sm))
                Text("৳${fmt.format(pack.priceBdt)}", style = MaterialTheme.typography.labelLarge, color = colors.onBackground)
            }
            if (selected) {
                Icon(
                    KIcons.Check,
                    contentDescription = stringResource(R.string.wallet_selected_cd),
                    tint = colors.onPrimary,
                    modifier = Modifier.align(Alignment.TopEnd).padding(KSpacing.xs).size(18.dp).background(colors.primary, CircleShape).padding(2.dp),
                )
            }
        }
    }
}

@Composable
private fun TransactionRow(tx: WalletTransaction) {
    val colors = KTheme.colors
    val incoming = tx.credits > 0
    Row(verticalAlignment = Alignment.CenterVertically, modifier = Modifier.fillMaxWidth().padding(vertical = KSpacing.md)) {
        Box(Modifier.size(36.dp).background(colors.surfaceVariant, CircleShape), contentAlignment = Alignment.Center) {
            Icon(
                if (incoming) Icons.Rounded.SouthWest else Icons.Rounded.NorthEast,
                contentDescription = null,
                tint = if (incoming) colors.success else colors.onSurfaceVariant,
                modifier = Modifier.size(18.dp),
            )
        }
        Spacer(Modifier.width(KSpacing.md))
        Column(Modifier.weight(1f)) {
            Row(verticalAlignment = Alignment.CenterVertically) {
                Text(tx.title, style = MaterialTheme.typography.bodyLarge, color = colors.onBackground)
                if (tx.refunded) {
                    Spacer(Modifier.width(KSpacing.sm))
                    Surface(shape = KShapes.pill, color = colors.surfaceContainerHigh) {
                        Text(stringResource(R.string.wallet_refunded), style = MaterialTheme.typography.labelSmall, color = colors.onSurfaceVariant,
                            modifier = Modifier.padding(horizontal = KSpacing.sm, vertical = KSpacing.xxs))
                    }
                }
            }
            Text(DateFormat.getDateInstance(DateFormat.MEDIUM).format(Date(tx.epochMs)), style = MaterialTheme.typography.bodySmall, color = colors.onSurfaceVariant)
        }
        Text(
            (if (incoming) "+" else "−") + fmt.format(kotlin.math.abs(tx.credits)),
            style = MaterialTheme.typography.titleSmall,
            color = when {
                tx.refunded -> colors.onSurfaceVariant
                incoming -> colors.success
                else -> colors.onBackground
            },
        )
    }
}

@OptIn(ExperimentalMaterial3Api::class)
@Composable
private fun PaymentSheet(onPick: (PaymentMethod) -> Unit, onDismiss: () -> Unit) {
    val colors = KTheme.colors
    ModalBottomSheet(
        onDismissRequest = onDismiss,
        sheetState = rememberModalBottomSheetState(skipPartiallyExpanded = true),
        containerColor = colors.surface,
        shape = KShapes.sheet,
    ) {
        Column(Modifier.padding(horizontal = KSpacing.gutter).padding(bottom = KSpacing.xxl)) {
            Text(stringResource(R.string.wallet_pay_with), style = MaterialTheme.typography.titleMedium, color = colors.onBackground,
                modifier = Modifier.padding(bottom = KSpacing.md))
            PaymentMethod.entries.forEach { method ->
                Row(
                    verticalAlignment = Alignment.CenterVertically,
                    modifier = Modifier.fillMaxWidth().clickable { onPick(method) }.padding(vertical = KSpacing.md),
                ) {
                    MethodBadge(method)
                    Spacer(Modifier.width(KSpacing.lg))
                    Text(stringResource(method.label()), style = MaterialTheme.typography.bodyLarge, color = colors.onBackground, modifier = Modifier.weight(1f))
                    Icon(KIcons.ChevronRight, contentDescription = null, tint = colors.onSurfaceVariant)
                }
            }
        }
    }
}

/** Provider marks are placeholders (brand colour + initial) until the official logo assets are added. */
@Composable
private fun MethodBadge(method: PaymentMethod) {
    val (bg, text) = when (method) {
        PaymentMethod.Bkash -> Color(0xFFE2136E) to "b"
        PaymentMethod.Nagad -> Color(0xFFEC1C24) to "N"
        PaymentMethod.Card -> KTheme.colors.surfaceContainerHigh to null
    }
    Box(Modifier.size(40.dp).background(bg, KShapes.small), contentAlignment = Alignment.Center) {
        if (text != null) Text(text, color = Color.White, fontWeight = FontWeight.Bold, style = MaterialTheme.typography.titleMedium)
        else Icon(Icons.Outlined.CreditCard, contentDescription = null, tint = KTheme.colors.onBackground)
    }
}

@Composable
private fun PaymentResult(step: PaymentStep, onDone: () -> Unit, onRetry: () -> Unit, onChange: () -> Unit) {
    val colors = KTheme.colors
    Dialog(onDismissRequest = { if (step !is PaymentStep.Processing) onDone() }, properties = DialogProperties(dismissOnClickOutside = false)) {
        Surface(shape = KShapes.large, color = colors.surface) {
            Column(horizontalAlignment = Alignment.CenterHorizontally, modifier = Modifier.padding(KSpacing.xxl).fillMaxWidth()) {
                when (step) {
                    is PaymentStep.Processing -> {
                        CircularProgressIndicator(color = colors.onBackground, strokeWidth = 3.dp)
                        Spacer(Modifier.height(KSpacing.lg))
                        Text(stringResource(R.string.wallet_processing, stringResource(step.method.label())), style = MaterialTheme.typography.bodyLarge, color = colors.onBackground)
                    }
                    is PaymentStep.Success -> {
                        val scale = remember { Animatable(0.4f) }
                        LaunchedEffect(Unit) { scale.animateTo(1f, spring(dampingRatio = Spring.DampingRatioMediumBouncy)) }
                        Box(Modifier.size(64.dp).scale(scale.value).background(colors.success, CircleShape), contentAlignment = Alignment.Center) {
                            Icon(KIcons.Check, contentDescription = null, tint = Color.White, modifier = Modifier.size(36.dp))
                        }
                        Spacer(Modifier.height(KSpacing.lg))
                        Text(stringResource(R.string.wallet_success_title), style = MaterialTheme.typography.titleLarge, color = colors.onBackground)
                        Spacer(Modifier.height(KSpacing.sm))
                        Text(stringResource(R.string.wallet_success_body, fmt.format(step.credits)), style = MaterialTheme.typography.bodyMedium,
                            color = colors.onSurfaceVariant, textAlign = TextAlign.Center)
                        Spacer(Modifier.height(KSpacing.xxl))
                        KPrimaryButton(stringResource(R.string.wallet_done), onClick = onDone, modifier = Modifier.fillMaxWidth())
                    }
                    is PaymentStep.Failed -> {
                        Icon(KIcons.Error, contentDescription = null, tint = colors.danger, modifier = Modifier.size(56.dp))
                        Spacer(Modifier.height(KSpacing.lg))
                        Text(stringResource(R.string.wallet_fail_title), style = MaterialTheme.typography.titleLarge, color = colors.onBackground)
                        Spacer(Modifier.height(KSpacing.sm))
                        Text(stringResource(R.string.wallet_fail_body), style = MaterialTheme.typography.bodyMedium,
                            color = colors.onSurfaceVariant, textAlign = TextAlign.Center)
                        Spacer(Modifier.height(KSpacing.xxl))
                        KPrimaryButton(stringResource(R.string.wallet_retry), onClick = onRetry, modifier = Modifier.fillMaxWidth())
                        TextButton(onClick = onChange) { Text(stringResource(R.string.wallet_change_method), color = colors.onBackground) }
                    }
                    else -> Unit
                }
            }
        }
    }
}

private fun PaymentMethod.label(): Int = when (this) {
    PaymentMethod.Bkash -> R.string.wallet_bkash
    PaymentMethod.Nagad -> R.string.wallet_nagad
    PaymentMethod.Card -> R.string.wallet_card
}
