package ai.tthoron.core.datastore

import ai.tthoron.core.domain.SessionRepository
import android.content.Context
import androidx.datastore.core.DataStore
import androidx.datastore.preferences.core.Preferences
import androidx.datastore.preferences.core.booleanPreferencesKey
import androidx.datastore.preferences.core.edit
import androidx.datastore.preferences.core.emptyPreferences
import androidx.datastore.preferences.preferencesDataStore
import dagger.hilt.android.qualifiers.ApplicationContext
import java.io.IOException
import javax.inject.Inject
import javax.inject.Singleton
import kotlinx.coroutines.flow.Flow
import kotlinx.coroutines.flow.catch
import kotlinx.coroutines.flow.map

private val Context.sessionStore: DataStore<Preferences> by preferencesDataStore(name = "session")

// Only flags live here. Real tokens go to EncryptedSharedPreferences / Keystore with the backend client.
@Singleton
class DataStoreSessionRepository @Inject constructor(
    @ApplicationContext context: Context,
) : SessionRepository {

    private val store = context.sessionStore
    private val onboardingKey = booleanPreferencesKey("onboarding_done")
    private val signedInKey = booleanPreferencesKey("signed_in")
    private val data = store.data.catch { if (it is IOException) emit(emptyPreferences()) else throw it }

    override val onboardingDone: Flow<Boolean> = data.map { it[onboardingKey] ?: false }
    override val signedIn: Flow<Boolean> = data.map { it[signedInKey] ?: false }

    override suspend fun setOnboardingDone() {
        store.edit { it[onboardingKey] = true }
    }

    override suspend fun setSignedIn(signedIn: Boolean) {
        store.edit { it[signedInKey] = signedIn }
    }
}
