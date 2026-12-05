package ai.tthoron.core.model

// Minimal chat types for the first UI slice. core/model/SPEC.md stays authoritative:
// rename and extend these to match it when the real network layer lands.

data class Conversation(
    val id: String,
    val title: String,
    val updatedAtEpochMs: Long,
    val pinned: Boolean = false,
)

enum class Role { User, Assistant }

enum class MessageStatus { Streaming, Complete, Stopped, Failed }

data class ChatMessage(
    val id: String,
    val role: Role,
    val text: String,
    val status: MessageStatus = MessageStatus.Complete,
)

data class ChatModel(
    val id: String,
    val name: String,
    val description: String,
    val creditsPerMessage: Int,
    val locked: Boolean = false,
)

data class Account(
    val name: String,
    val plan: String,
    val credits: Long,
)

enum class ThemeMode { System, Light, Dark }
