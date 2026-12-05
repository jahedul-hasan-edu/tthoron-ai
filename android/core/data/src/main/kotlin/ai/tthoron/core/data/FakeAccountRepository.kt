package ai.tthoron.core.data

import ai.tthoron.core.domain.AccountRepository
import ai.tthoron.core.model.Account
import ai.tthoron.core.model.WalletTransaction
import java.util.UUID
import java.util.concurrent.TimeUnit
import javax.inject.Inject
import javax.inject.Singleton
import kotlinx.coroutines.flow.MutableStateFlow
import kotlinx.coroutines.flow.StateFlow
import kotlinx.coroutines.flow.update

/** In-memory account and wallet ledger until the backend client exists. */
@Singleton
class FakeAccountRepository @Inject constructor() : AccountRepository {
    private val state = MutableStateFlow(Account(name = "Guest", plan = "Free", credits = 1_240))
    override val account: StateFlow<Account> = state

    private val now = System.currentTimeMillis()
    private val day = TimeUnit.DAYS.toMillis(1)
    internal val ledger = MutableStateFlow(
        listOf(
            WalletTransaction("t5", "Image generation", now - day / 3, -40),
            WalletTransaction("t4", "Chat messages", now - day, -36),
            WalletTransaction("t3", "Docs summary", now - 2 * day, -24, refunded = true),
            WalletTransaction("t2", "Top up · bKash", now - 6 * day, 1_000),
            WalletTransaction("t1", "Welcome bonus", now - 9 * day, 340),
        ),
    )

    fun spend(credits: Int, title: String = "Chat message") {
        state.update { it.copy(credits = (it.credits - credits).coerceAtLeast(0)) }
        record(title, -credits.toLong())
    }

    internal fun add(credits: Int, title: String) {
        state.update { it.copy(credits = it.credits + credits) }
        record(title, credits.toLong())
    }

    internal fun setPlan(plan: String) = state.update { it.copy(plan = plan) }
    internal fun setName(name: String) = state.update { it.copy(name = name) }

    private fun record(title: String, credits: Long) = ledger.update {
        // Merge consecutive chat spends so the history doesn't fill with one row per message.
        val head = it.firstOrNull()
        if (head != null && credits < 0 && head.title == title && head.credits < 0 && System.currentTimeMillis() - head.epochMs < TimeUnit.HOURS.toMillis(1)) {
            listOf(head.copy(credits = head.credits + credits, epochMs = System.currentTimeMillis())) + it.drop(1)
        } else {
            listOf(WalletTransaction(UUID.randomUUID().toString(), title, System.currentTimeMillis(), credits)) + it
        }
    }
}
