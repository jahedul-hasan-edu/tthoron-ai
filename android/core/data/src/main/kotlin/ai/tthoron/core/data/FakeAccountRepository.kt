package ai.tthoron.core.data

import ai.tthoron.core.domain.AccountRepository
import ai.tthoron.core.model.Account
import javax.inject.Inject
import javax.inject.Singleton
import kotlinx.coroutines.flow.MutableStateFlow
import kotlinx.coroutines.flow.StateFlow
import kotlinx.coroutines.flow.update

/** In-memory account until the backend client exists. */
@Singleton
class FakeAccountRepository @Inject constructor() : AccountRepository {
    private val state = MutableStateFlow(Account(name = "Guest", plan = "Free", credits = 1_240))
    override val account: StateFlow<Account> = state

    fun spend(credits: Int) = state.update { it.copy(credits = (it.credits - credits).coerceAtLeast(0)) }
}
