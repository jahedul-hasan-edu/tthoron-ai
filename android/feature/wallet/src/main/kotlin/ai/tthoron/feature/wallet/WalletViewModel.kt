package ai.tthoron.feature.wallet

import ai.tthoron.core.domain.AccountRepository
import ai.tthoron.core.domain.BillingRepository
import ai.tthoron.core.model.PaymentMethod
import ai.tthoron.core.model.TopUpPack
import ai.tthoron.core.model.WalletTransaction
import androidx.lifecycle.ViewModel
import androidx.lifecycle.viewModelScope
import dagger.hilt.android.lifecycle.HiltViewModel
import java.util.Calendar
import javax.inject.Inject
import kotlinx.coroutines.flow.MutableStateFlow
import kotlinx.coroutines.flow.SharingStarted
import kotlinx.coroutines.flow.StateFlow
import kotlinx.coroutines.flow.combine
import kotlinx.coroutines.flow.stateIn
import kotlinx.coroutines.flow.update
import kotlinx.coroutines.launch

internal sealed interface PaymentStep {
    data object None : PaymentStep
    data object ChooseMethod : PaymentStep
    data class Processing(val method: PaymentMethod) : PaymentStep
    data class Success(val credits: Int) : PaymentStep
    data class Failed(val method: PaymentMethod) : PaymentStep
}

internal data class WalletUiState(
    val balance: Long = 0,
    val usedThisMonth: Long = 0,
    val packs: List<TopUpPack> = emptyList(),
    val selectedPackId: String? = null,
    val transactions: List<WalletTransaction> = emptyList(),
    val step: PaymentStep = PaymentStep.None,
) {
    val selectedPack: TopUpPack? get() = packs.firstOrNull { it.id == selectedPackId } ?: packs.getOrNull(1)
}

private data class Local(val selectedPackId: String? = null, val step: PaymentStep = PaymentStep.None)

@HiltViewModel
internal class WalletViewModel @Inject constructor(
    private val billing: BillingRepository,
    accounts: AccountRepository,
) : ViewModel() {
    private val local = MutableStateFlow(Local())

    val state: StateFlow<WalletUiState> = combine(local, accounts.account, billing.topUpPacks, billing.transactions) { l, account, packs, txs ->
        val monthStart = Calendar.getInstance().apply {
            set(Calendar.DAY_OF_MONTH, 1); set(Calendar.HOUR_OF_DAY, 0); set(Calendar.MINUTE, 0); set(Calendar.SECOND, 0)
        }.timeInMillis
        WalletUiState(
            balance = account.credits,
            usedThisMonth = txs.filter { it.credits < 0 && !it.refunded && it.epochMs >= monthStart }.sumOf { -it.credits },
            packs = packs,
            selectedPackId = l.selectedPackId,
            transactions = txs,
            step = l.step,
        )
    }.stateIn(viewModelScope, SharingStarted.WhileSubscribed(5_000), WalletUiState())

    fun selectPack(id: String) = local.update { it.copy(selectedPackId = id) }
    fun startTopUp() = local.update { it.copy(step = PaymentStep.ChooseMethod) }
    fun dismiss() = local.update { it.copy(step = PaymentStep.None) }

    fun pay(method: PaymentMethod) {
        val pack = state.value.selectedPack ?: return
        viewModelScope.launch {
            local.update { it.copy(step = PaymentStep.Processing(method)) }
            val ok = billing.topUp(pack.id, method)
            local.update { it.copy(step = if (ok) PaymentStep.Success(pack.credits) else PaymentStep.Failed(method)) }
        }
    }
}
