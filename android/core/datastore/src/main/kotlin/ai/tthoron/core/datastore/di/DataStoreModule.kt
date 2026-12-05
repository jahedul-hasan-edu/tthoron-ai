package ai.tthoron.core.datastore.di

import ai.tthoron.core.datastore.DataStoreAppSettingsRepository
import ai.tthoron.core.domain.AppSettingsRepository
import dagger.Binds
import dagger.Module
import dagger.hilt.InstallIn
import dagger.hilt.components.SingletonComponent

@Module
@InstallIn(SingletonComponent::class)
internal interface DataStoreModule {
    @Binds fun appSettings(impl: DataStoreAppSettingsRepository): AppSettingsRepository
}
