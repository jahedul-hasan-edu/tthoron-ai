package ai.tthoron.core.data.di

import ai.tthoron.core.data.FakeAccountRepository
import ai.tthoron.core.data.FakeChatRepository
import ai.tthoron.core.domain.AccountRepository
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
}
