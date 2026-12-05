package ai.tthoron.feature.thread

import ai.tthoron.core.domain.ChatRepository
import ai.tthoron.core.domain.ConnectivityMonitor
import ai.tthoron.core.model.ChatMessage
import ai.tthoron.core.model.ChatModel
import ai.tthoron.core.model.MessageStatus
import ai.tthoron.core.model.Role
import ai.tthoron.core.navigation.ThreadRoute
import androidx.lifecycle.SavedStateHandle
import androidx.lifecycle.ViewModel
import androidx.lifecycle.viewModelScope
import androidx.navigation.toRoute
import dagger.hilt.android.lifecycle.HiltViewModel
import javax.inject.Inject
import kotlinx.coroutines.ExperimentalCoroutinesApi
import kotlinx.coroutines.flow.MutableStateFlow
import kotlinx.coroutines.flow.SharingStarted
import kotlinx.coroutines.flow.StateFlow
import kotlinx.coroutines.flow.combine
import kotlinx.coroutines.flow.flatMapLatest
import kotlinx.coroutines.flow.flowOf
import kotlinx.coroutines.flow.stateIn
import kotlinx.coroutines.flow.update
import kotlinx.coroutines.launch

data class ThreadUiState(
    val conversationId: String? = null,
    val messages: List<ChatMessage> = emptyList(),
    val draft: String = "",
    val model: ChatModel? = null,
    val models: List<ChatModel> = emptyList(),
    val feedback: Map<String, Boolean> = emptyMap(),
    val offline: Boolean = false,
) {
    val isGenerating: Boolean get() = messages.lastOrNull()?.status == MessageStatus.Streaming
    val isEmpty: Boolean get() = messages.isEmpty()
}

@OptIn(ExperimentalCoroutinesApi::class)
@HiltViewModel
class ThreadViewModel @Inject constructor(
    savedStateHandle: SavedStateHandle,
    private val chat: ChatRepository,
    connectivity: ConnectivityMonitor,
) : ViewModel() {

    private val conversationId = MutableStateFlow(savedStateHandle.toRoute<ThreadRoute>().conversationId)
    private val draft = MutableStateFlow("")
    private val feedback = MutableStateFlow<Map<String, Boolean>>(emptyMap())

    private val messages = conversationId.flatMapLatest { id -> if (id == null) flowOf(emptyList()) else chat.messages(id) }

    val uiState: StateFlow<ThreadUiState> = combine(
        conversationId, messages, draft, combine(chat.selectedModel, chat.models, ::Pair), combine(feedback, connectivity.isOnline, ::Pair),
    ) { id, msgs, text, (model, models), (votes, online) ->
        ThreadUiState(id, msgs, text, model, models, votes, offline = !online)
    }.stateIn(viewModelScope, SharingStarted.WhileSubscribed(5_000), ThreadUiState(conversationId = conversationId.value))

    fun onDraftChange(text: String) {
        draft.value = text
    }

    fun send(text: String = draft.value) {
        val message = text.trim()
        if (message.isEmpty() || uiState.value.isGenerating || uiState.value.offline) return
        draft.value = ""
        viewModelScope.launch {
            val id = conversationId.value ?: chat.createConversation(message).also { conversationId.value = it }
            chat.send(id, message)
        }
    }

    fun stop() {
        conversationId.value?.let(chat::stop)
    }

    fun regenerate() {
        val id = conversationId.value ?: return
        viewModelScope.launch { chat.regenerate(id) }
    }

    /** v1: editing copies the message back into the composer. Branching (02 §6 knots) comes later. */
    fun edit(message: ChatMessage) {
        if (message.role == Role.User) draft.value = message.text
    }

    fun setFeedback(messageId: String, positive: Boolean) {
        feedback.update { current ->
            if (current[messageId] == positive) current - messageId else current + (messageId to positive)
        }
    }

    fun selectModel(modelId: String) {
        viewModelScope.launch { chat.selectModel(modelId) }
    }

    fun deleteConversation(onDeleted: () -> Unit) {
        val id = conversationId.value ?: return
        viewModelScope.launch {
            chat.delete(id)
            onDeleted()
        }
    }
}
