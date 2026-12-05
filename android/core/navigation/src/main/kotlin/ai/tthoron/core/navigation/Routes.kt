package ai.tthoron.core.navigation

import kotlinx.serialization.Serializable

/** Chat thread. `conversationId == null` is a new, empty chat. */
@Serializable
data class ThreadRoute(val conversationId: String? = null)

@Serializable
data object AccountRoute

@Serializable
data object AppearanceRoute
