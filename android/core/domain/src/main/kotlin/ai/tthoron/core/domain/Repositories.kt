package ai.tthoron.core.domain

import ai.tthoron.core.model.Account
import ai.tthoron.core.model.Agent
import ai.tthoron.core.model.AppStatus
import ai.tthoron.core.model.AspectRatio
import ai.tthoron.core.model.GeneratedImage
import ai.tthoron.core.model.ImageStyle
import ai.tthoron.core.model.LibraryFile
import ai.tthoron.core.model.Workspace
import ai.tthoron.core.model.AuthError
import ai.tthoron.core.model.OtpChannel
import ai.tthoron.core.model.PaymentMethod
import ai.tthoron.core.model.Plan
import ai.tthoron.core.model.TopUpPack
import ai.tthoron.core.model.UsageReport
import ai.tthoron.core.model.WalletTransaction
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

interface SessionRepository {
    /** True once the user has finished or skipped onboarding. */
    val onboardingDone: Flow<Boolean>
    val signedIn: Flow<Boolean>
    suspend fun setOnboardingDone()
    suspend fun setSignedIn(signedIn: Boolean)
}

/** Sign-in flows. Each call returns null on success, or the reason it failed. */
interface AuthRepository {
    suspend fun signInWithGoogle(): AuthError?
    /** Phone channels the server can deliver right now; empty hides phone sign-in. */
    suspend fun phoneChannels(): List<OtpChannel>
    suspend fun requestOtp(phone: String, channel: OtpChannel): AuthError?
    suspend fun verifyOtp(phone: String, code: String): AuthError?
    suspend fun signOut()
}

interface BillingRepository {
    val plans: Flow<List<Plan>>
    val topUpPacks: Flow<List<TopUpPack>>
    val transactions: Flow<List<WalletTransaction>>
    fun usage(days: Int): Flow<UsageReport>

    /** Returns true when the provider confirmed the payment. */
    suspend fun topUp(packId: String, method: PaymentMethod): Boolean
    suspend fun subscribe(planId: String, yearly: Boolean): Boolean
}

interface ImageRepository {
    val images: Flow<List<GeneratedImage>>
    val creditsPerImage: Int

    /** Starts [count] generations; they appear immediately as not-ready and complete over time. */
    suspend fun generate(prompt: String, style: ImageStyle, aspect: AspectRatio, count: Int = 2)
}

interface LibraryRepository {
    val files: Flow<List<LibraryFile>>
    suspend fun addFile(name: String, sizeBytes: Long)
}

interface AgentRepository {
    val agents: Flow<List<Agent>>
}

interface WorkspaceRepository {
    val workspaces: Flow<List<Workspace>>
    fun workspace(id: String): Flow<Workspace?>
}

interface ConnectivityMonitor {
    val isOnline: Flow<Boolean>
}

interface AppStatusRepository {
    val status: Flow<AppStatus>
    suspend fun refresh()

    /** Debug builds only: force a status to preview the blocker screens. */
    fun debugOverride(status: AppStatus)
}
