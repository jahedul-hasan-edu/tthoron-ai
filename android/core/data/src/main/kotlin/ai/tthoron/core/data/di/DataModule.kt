package ai.tthoron.core.data.di

import ai.tthoron.core.data.FakeAccountRepository
import ai.tthoron.core.data.FakeAgentRepository
import ai.tthoron.core.data.FakeAppStatusRepository
import ai.tthoron.core.data.NetworkConnectivityMonitor
import ai.tthoron.core.data.FakeAuthRepository
import ai.tthoron.core.data.FakeImageRepository
import ai.tthoron.core.data.FakeLibraryRepository
import ai.tthoron.core.data.FakeWorkspaceRepository
import ai.tthoron.core.data.FakeBillingRepository
import ai.tthoron.core.data.FakeChatRepository
import ai.tthoron.core.domain.AccountRepository
import ai.tthoron.core.domain.AgentRepository
import ai.tthoron.core.domain.AppStatusRepository
import ai.tthoron.core.domain.ConnectivityMonitor
import ai.tthoron.core.domain.ImageRepository
import ai.tthoron.core.domain.LibraryRepository
import ai.tthoron.core.domain.WorkspaceRepository
import ai.tthoron.core.domain.AuthRepository
import ai.tthoron.core.domain.BillingRepository
import ai.tthoron.core.domain.ChatRepository
import dagger.Binds
import dagger.Module
import dagger.hilt.InstallIn
import dagger.hilt.components.SingletonComponent

@Module
@InstallIn(SingletonComponent::class)
internal interface DataModule {
    @Binds fun chatRepository(impl: FakeChatRepository): ChatRepository
    @Binds fun accountRepository(impl: FakeAccountRepository): AccountRepository
    @Binds fun authRepository(impl: FakeAuthRepository): AuthRepository
    @Binds fun billingRepository(impl: FakeBillingRepository): BillingRepository
    @Binds fun imageRepository(impl: FakeImageRepository): ImageRepository
    @Binds fun libraryRepository(impl: FakeLibraryRepository): LibraryRepository
    @Binds fun agentRepository(impl: FakeAgentRepository): AgentRepository
    @Binds fun workspaceRepository(impl: FakeWorkspaceRepository): WorkspaceRepository
    @Binds fun connectivity(impl: NetworkConnectivityMonitor): ConnectivityMonitor
    @Binds fun appStatus(impl: FakeAppStatusRepository): AppStatusRepository
}
