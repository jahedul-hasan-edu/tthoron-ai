package ai.tthoron.core.domain

import ai.tthoron.core.model.Account
import ai.tthoron.core.model.ChatMessage
import ai.tthoron.core.model.ChatModel
import ai.tthoron.core.model.Conversation
import ai.tthoron.core.model.ThemeMode
import kotlinx.coroutines.flow.Flow

interface ChatRepository {
    val conversations: Flow<List<Conversation>>
    val models: Flow<List<ChatModel>>
    val selectedModel: Flow<ChatModel>

    fun conversation(id: String): Flow<Conversation?>
    fun messages(conversationId: String): Flow<List<ChatMessage>>

    /** Creates a conversation titled from [firstMessage] and returns its id. */
    suspend fun createConversation(firstMessage: String): String

    /** Appends the user's message and starts streaming the reply. */
    suspend fun send(conversationId: String, text: String)
    fun stop(conversationId: String)
    suspend fun regenerate(conversationId: String)

    suspend fun rename(conversationId: String, title: String)
    suspend fun delete(conversationId: String)
    suspend fun selectModel(modelId: String)
}

interface AccountRepository {
    val account: Flow<Account>
}

interface AppSettingsRepository {
    val themeMode: Flow<ThemeMode>
    suspend fun setThemeMode(mode: ThemeMode)
}
