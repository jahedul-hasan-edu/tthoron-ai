package ai.tthoron.core.data

import ai.tthoron.core.domain.ChatRepository
import ai.tthoron.core.model.ChatMessage
import ai.tthoron.core.model.ChatModel
import ai.tthoron.core.model.Conversation
import ai.tthoron.core.model.MessageStatus
import ai.tthoron.core.model.Role
import java.util.UUID
import java.util.concurrent.ConcurrentHashMap
import javax.inject.Inject
import javax.inject.Singleton
import kotlinx.coroutines.CancellationException
import kotlinx.coroutines.CoroutineScope
import kotlinx.coroutines.Dispatchers
import kotlinx.coroutines.Job
import kotlinx.coroutines.SupervisorJob
import kotlinx.coroutines.delay
import kotlinx.coroutines.flow.Flow
import kotlinx.coroutines.flow.MutableStateFlow
import kotlinx.coroutines.flow.distinctUntilChanged
import kotlinx.coroutines.flow.map
import kotlinx.coroutines.flow.update
import kotlinx.coroutines.launch

/**
 * In-memory chat with simulated token streaming, so the UI can be built and demoed
 * before the SSE client (core/network) exists. Replace with the real repository later.
 */
@Singleton
class FakeChatRepository @Inject constructor(
    private val account: FakeAccountRepository,
) : ChatRepository {

    private val scope = CoroutineScope(SupervisorJob() + Dispatchers.Default)
    private val jobs = ConcurrentHashMap<String, Job>()

    private val allModels = listOf(
        ChatModel("tthoron-lite", "Tthoron Lite", "Fast answers for everyday tasks", creditsPerMessage = 1),
        ChatModel("tthoron-pro", "Tthoron Pro", "Smarter reasoning for harder questions", creditsPerMessage = 4),
        ChatModel("tthoron-max", "Tthoron Max", "Our most capable model", creditsPerMessage = 10, locked = true),
    )
    private val selected = MutableStateFlow(allModels[1])

    private val convs = MutableStateFlow(seedConversations())
    private val msgs = MutableStateFlow(seedMessages())

    override val conversations: Flow<List<Conversation>> =
        convs.map { list -> list.sortedWith(compareByDescending<Conversation> { it.pinned }.thenByDescending { it.updatedAtEpochMs }) }
    override val models: Flow<List<ChatModel>> = MutableStateFlow(allModels)
    override val selectedModel: Flow<ChatModel> = selected

    override fun conversation(id: String): Flow<Conversation?> =
        convs.map { list -> list.firstOrNull { it.id == id } }.distinctUntilChanged()

    override fun messages(conversationId: String): Flow<List<ChatMessage>> =
        msgs.map { it[conversationId].orEmpty() }.distinctUntilChanged()

    override suspend fun createConversation(firstMessage: String): String {
        val id = UUID.randomUUID().toString()
        val firstLine = firstMessage.lineSequence().first().trim()
        val title = when {
            firstLine.isEmpty() -> "New chat"
            firstLine.length <= 40 -> firstLine
            else -> firstLine.take(40).substringBeforeLast(' ').trimEnd(',', '.') + "…"
        }
        convs.update { listOf(Conversation(id, title, System.currentTimeMillis())) + it }
        return id
    }

    override suspend fun send(conversationId: String, text: String) {
        append(conversationId, ChatMessage(newId(), Role.User, text))
        touch(conversationId)
        startReply(conversationId, text)
    }

    override fun stop(conversationId: String) {
        jobs.remove(conversationId)?.cancel()
    }

    override suspend fun regenerate(conversationId: String) {
        stop(conversationId)
        val list = msgs.value[conversationId].orEmpty()
        val lastUser = list.lastOrNull { it.role == Role.User } ?: return
        msgs.update { map ->
            map + (conversationId to list.dropLastWhile { it.role == Role.Assistant })
        }
        startReply(conversationId, lastUser.text)
    }

    override suspend fun rename(conversationId: String, title: String) {
        convs.update { list -> list.map { if (it.id == conversationId) it.copy(title = title) else it } }
    }

    override suspend fun delete(conversationId: String) {
        stop(conversationId)
        convs.update { list -> list.filterNot { it.id == conversationId } }
        msgs.update { it - conversationId }
    }

    override suspend fun selectModel(modelId: String) {
        allModels.firstOrNull { it.id == modelId && !it.locked }?.let { selected.value = it }
    }

    private fun startReply(conversationId: String, prompt: String) {
        val replyId = newId()
        append(conversationId, ChatMessage(replyId, Role.Assistant, "", MessageStatus.Streaming))
        jobs[conversationId] = scope.launch {
            try {
                delay(450) // "thinking"
                for (token in tokenize(cannedReply(prompt))) {
                    delay(22)
                    edit(conversationId, replyId) { it.copy(text = it.text + token) }
                }
                edit(conversationId, replyId) { it.copy(status = MessageStatus.Complete) }
                account.spend(selected.value.creditsPerMessage)
            } catch (e: CancellationException) {
                edit(conversationId, replyId) { it.copy(status = MessageStatus.Stopped) }
                throw e
            } finally {
                jobs.remove(conversationId)
            }
        }
    }

    private fun append(conversationId: String, message: ChatMessage) =
        msgs.update { map -> map + (conversationId to map[conversationId].orEmpty() + message) }

    private fun edit(conversationId: String, messageId: String, transform: (ChatMessage) -> ChatMessage) =
        msgs.update { map ->
            map + (conversationId to map[conversationId].orEmpty().map { if (it.id == messageId) transform(it) else it })
        }

    private fun touch(conversationId: String) =
        convs.update { list -> list.map { if (it.id == conversationId) it.copy(updatedAtEpochMs = System.currentTimeMillis()) else it } }

    private fun newId() = UUID.randomUUID().toString()

    private fun tokenize(text: String): List<String> = Regex("""\S+\s*|\s+""").findAll(text).map { it.value }.toList()

    private fun cannedReply(prompt: String): String {
        val p = prompt.lowercase()
        return when {
            "code" in p || "kotlin" in p || "function" in p -> """
                Here's a small Kotlin example:

                ```kotlin
                fun greet(name: String): String {
                    return "Hello, ${'$'}name!"
                }
                ```

                Call it with **greet("Dhaka")** and it returns `Hello, Dhaka!`.
            """.trimIndent()
            "summar" in p -> """
                ## Summary

                - **Main idea:** keep the interface calm so the conversation stands out.
                - **Why it matters:** less chrome means faster reading.
                - **Next step:** attach a document and I'll summarize it section by section.
            """.trimIndent()
            "image" in p -> "Image generation is coming soon. For now, describe the picture you want and I'll help you refine the prompt."
            else -> """
                Good question. Here's a quick take:

                1. Start with the simplest version that works.
                2. Test it with real users early.
                3. Improve the parts people actually use.

                Want me to go deeper on any step?
            """.trimIndent()
        }
    }

    private fun seedConversations(): List<Conversation> {
        val now = System.currentTimeMillis()
        val hour = 3_600_000L
        val day = 24 * hour
        return listOf(
            Conversation("seed-1", "Plan a trip to Cox's Bazar", now - 2 * hour),
            Conversation("seed-2", "Kotlin coroutines explained", now - 5 * hour),
            Conversation("seed-3", "Email to landlord", now - day - hour),
            Conversation("seed-4", "Summarize research paper", now - 3 * day),
            Conversation("seed-5", "Birthday gift ideas", now - 5 * day),
            Conversation("seed-6", "Bangla poem translation", now - 20 * day),
        )
    }

    private fun seedMessages(): Map<String, List<ChatMessage>> = mapOf(
        "seed-1" to listOf(
            ChatMessage("s1-u", Role.User, "Plan a 3 day trip to Cox's Bazar on a budget"),
            ChatMessage(
                "s1-a", Role.Assistant,
                """
                ## 3 days in Cox's Bazar

                - **Day 1:** Arrive, check in near Kolatoli, sunset at Laboni beach.
                - **Day 2:** Day trip along Marine Drive to Himchari and Inani.
                - **Day 3:** Early beach walk, Burmese market, head home.

                Budget roughly ৳8,000–12,000 per person including bus and a guesthouse.
                """.trimIndent(),
            ),
        ),
        "seed-2" to listOf(
            ChatMessage("s2-u", Role.User, "Explain Kotlin coroutines with code"),
            ChatMessage(
                "s2-a", Role.Assistant,
                """
                Coroutines let you write async code that reads like normal code.

                ```kotlin
                suspend fun loadUser(): User = withContext(Dispatchers.IO) {
                    api.fetchUser()
                }
                ```

                `suspend` marks a function that can pause without blocking a thread.
                """.trimIndent(),
            ),
        ),
    )
}
