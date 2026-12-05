package ai.tthoron.feature.desk

import ai.tthoron.core.domain.AccountRepository
import ai.tthoron.core.domain.ChatRepository
import ai.tthoron.core.model.Account
import ai.tthoron.core.model.Conversation
import androidx.lifecycle.ViewModel
import androidx.lifecycle.viewModelScope
import dagger.hilt.android.lifecycle.HiltViewModel
import java.time.Instant
import java.time.LocalDate
import java.time.ZoneId
import java.time.temporal.ChronoUnit
import javax.inject.Inject
import kotlinx.coroutines.flow.MutableStateFlow
import kotlinx.coroutines.flow.SharingStarted
import kotlinx.coroutines.flow.StateFlow
import kotlinx.coroutines.flow.combine
import kotlinx.coroutines.flow.stateIn
import kotlinx.coroutines.launch

enum class ChatGroup { Pinned, Today, Yesterday, Previous7Days, Older }

data class DeskUiState(
    val query: String = "",
    val groups: List<Pair<ChatGroup, List<Conversation>>> = emptyList(),
    val account: Account? = null,
) {
    val isEmpty: Boolean get() = groups.isEmpty()
}

@HiltViewModel
class DeskViewModel @Inject constructor(
    private val chat: ChatRepository,
    accounts: AccountRepository,
) : ViewModel() {

    private val query = MutableStateFlow("")

    val uiState: StateFlow<DeskUiState> = combine(chat.conversations, query, accounts.account) { list, q, account ->
        val filtered = if (q.isBlank()) list else list.filter { it.title.contains(q.trim(), ignoreCase = true) }
        DeskUiState(q, group(filtered), account)
    }.stateIn(viewModelScope, SharingStarted.WhileSubscribed(5_000), DeskUiState())

    fun onQueryChange(value: String) {
        query.value = value
    }

    fun rename(id: String, title: String) {
        if (title.isBlank()) return
        viewModelScope.launch { chat.rename(id, title.trim()) }
    }

    fun delete(id: String) {
        viewModelScope.launch { chat.delete(id) }
    }

    private fun group(list: List<Conversation>): List<Pair<ChatGroup, List<Conversation>>> {
        val zone = ZoneId.systemDefault()
        val today = LocalDate.now(zone)
        return list.groupBy { c ->
            if (c.pinned) return@groupBy ChatGroup.Pinned
            val day = Instant.ofEpochMilli(c.updatedAtEpochMs).atZone(zone).toLocalDate()
            when (ChronoUnit.DAYS.between(day, today)) {
                0L -> ChatGroup.Today
                1L -> ChatGroup.Yesterday
                in 2L..7L -> ChatGroup.Previous7Days
                else -> ChatGroup.Older
            }
        }.toSortedMap().toList()
    }
}
